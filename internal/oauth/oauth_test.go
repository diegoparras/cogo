package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/tokens"
)

const verifier = "una-clave-pkce-de-prueba-bien-larga-0123456789abcdef"

func challenge(v string) string {
	s := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(s[:])
}

// armar levanta un COGO con el servidor de autorización y un cliente CIMD de
// mentira que dice volver a https://app.ejemplo/vuelta.
func armar(t *testing.T) (*httptest.Server, *tokens.Store, string) {
	t.Helper()
	return armarCon(t, false)
}

func armarCon(t *testing.T, herramientas bool) (*httptest.Server, *tokens.Store, string) {
	t.Helper()
	var docURL string
	doc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"client_id": docURL, "client_name": "ChatGPT de prueba",
			"redirect_uris": []string{"https://app.ejemplo/vuelta"}, "token_endpoint_auth_method": "none",
		})
	}))
	t.Cleanup(doc.Close)
	docURL = doc.URL + "/cliente.json"

	store := tokens.Open(t.TempDir())
	mux := http.NewServeMux()
	var issuer string
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	issuer = ts.URL
	s := New(Config{
		Issuer: issuer, Store: store, Hoy: func() string { return "2026-11-30" },
		EsPersona:    func(r *http.Request) bool { return r.Header.Get("X-Persona") == "si" },
		Perfiles:     []string{"simple", "completo", "todo"},
		LectorCIMD:   LectorCIMD(true),
		Herramientas: herramientas,
	})
	s.Mount(mux)
	return ts, store, docURL
}

func sinRedirigir() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// pedirAutorizacion hace el GET de /oauth/authorize y devuelve el id del
// pedido que la pantalla de consentimiento lleva adentro.
func pedirAutorizacion(t *testing.T, ts *httptest.Server, cliente string, extra url.Values) (*http.Response, string) {
	t.Helper()
	v := url.Values{"response_type": {"code"}, "client_id": {cliente}, "redirect_uri": {"https://app.ejemplo/vuelta"},
		"code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"}, "state": {"xyz"},
		"resource": {ts.URL + "/mcp"}, "scope": {Scope}}
	for k, vs := range extra {
		v[k] = vs
	}
	resp, err := sinRedirigir().Get(ts.URL + "/oauth/authorize?" + v.Encode())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m := regexp.MustCompile(`const pedido = "([^"]+)"`).FindSubmatch(b)
	if m == nil {
		return resp, ""
	}
	return resp, string(m[1])
}

func aprobar(t *testing.T, ts *httptest.Server, pedido, perfil string, persona bool) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"pedido": pedido, "permite": true, "perfil": perfil})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/oauth/aprobar", strings.NewReader(string(body)))
	if persona {
		req.Header.Set("X-Persona", "si")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func canjear(t *testing.T, ts *httptest.Server, form url.Values) (int, map[string]any) {
	t.Helper()
	resp, err := http.PostForm(ts.URL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestMetadatos(t *testing.T) {
	ts, _, _ := armar(t)
	var as map[string]any
	resp, _ := http.Get(ts.URL + "/.well-known/oauth-authorization-server")
	json.NewDecoder(resp.Body).Decode(&as)
	resp.Body.Close()
	if as["issuer"] != ts.URL || as["client_id_metadata_document_supported"] != true ||
		as["authorization_response_iss_parameter_supported"] != true || as["registration_endpoint"] != nil {
		t.Fatalf("metadatos del servidor: %v", as)
	}
	if m := as["code_challenge_methods_supported"].([]any); len(m) != 1 || m[0] != "S256" {
		t.Fatalf("solo S256: %v", m)
	}
	var prm map[string]any
	resp, _ = http.Get(ts.URL + "/.well-known/oauth-protected-resource/mcp")
	json.NewDecoder(resp.Body).Decode(&prm)
	resp.Body.Close()
	if prm["resource"] != ts.URL+"/mcp" || prm["authorization_servers"].([]any)[0] != ts.URL {
		t.Fatalf("metadatos del recurso: %v", prm)
	}
}

// El camino feliz de punta a punta: autorizar, aprobar con perfil, canjear con
// PKCE, usar, renovar. Y el permiso es un token más, con su perfil.
func TestFlujoCompleto(t *testing.T) {
	ts, store, cliente := armar(t)
	_, pedido := pedirAutorizacion(t, ts, cliente, nil)
	if pedido == "" {
		t.Fatal("la pantalla de consentimiento tiene que traer el pedido")
	}
	code, out := aprobar(t, ts, pedido, "simple", true)
	if code != 200 || out["ok"] != true {
		t.Fatalf("aprobar: %d %v", code, out)
	}
	vuelta, _ := url.Parse(out["redirect"].(string))
	if vuelta.Host != "app.ejemplo" || vuelta.Query().Get("state") != "xyz" || vuelta.Query().Get("iss") != ts.URL {
		t.Fatalf("la vuelta lleva state e iss: %v", vuelta)
	}
	cod := vuelta.Query().Get("code")
	base := url.Values{"grant_type": {"authorization_code"}, "code": {cod}, "redirect_uri": {"https://app.ejemplo/vuelta"},
		"client_id": {cliente}, "resource": {ts.URL + "/mcp"}}

	conVerifier := url.Values{}
	for k, v := range base {
		conVerifier[k] = v
	}
	conVerifier.Set("code_verifier", verifier)
	st, tok := canjear(t, ts, conVerifier)
	if st != 200 || tok["token_type"] != "Bearer" || tok["refresh_token"] == nil {
		t.Fatalf("canje: %d %v", st, tok)
	}
	got, ok := store.Verify(tok["access_token"].(string), "2026-11-30")
	if !ok || got.Profile != "simple" || got.Resource != ts.URL+"/mcp" || got.Kind != tokens.KindOAuth || got.Label != "ChatGPT de prueba (login)" {
		t.Fatalf("el permiso queda como token con su perfil y audiencia: %v %+v", ok, got)
	}

	if st, _ := canjear(t, ts, conVerifier); st != 400 {
		t.Fatal("un código se canjea una sola vez")
	}
	st, nuevo := canjear(t, ts, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok["refresh_token"].(string)}, "client_id": {cliente}})
	if st != 200 || nuevo["access_token"] == tok["access_token"] {
		t.Fatalf("renovar: %d %v", st, nuevo)
	}
}

func TestPKCEObligatorioYCorrecto(t *testing.T) {
	ts, _, cliente := armar(t)
	resp, _ := pedirAutorizacion(t, ts, cliente, url.Values{"code_challenge_method": {"plain"}})
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || loc.Query().Get("error") != "invalid_request" || loc.Query().Get("iss") != ts.URL {
		t.Fatalf("sin S256 vuelve con error e iss: %d %v", resp.StatusCode, loc)
	}

	_, pedido := pedirAutorizacion(t, ts, cliente, nil)
	_, out := aprobar(t, ts, pedido, "simple", true)
	vuelta, _ := url.Parse(out["redirect"].(string))
	st, _ := canjear(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {vuelta.Query().Get("code")},
		"redirect_uri": {"https://app.ejemplo/vuelta"}, "client_id": {cliente}, "code_verifier": {strings.Repeat("x", 50)}})
	if st != 400 {
		t.Fatal("un verifier que no corresponde no canjea")
	}
}

// Lo que nunca se redirige: un cliente desconocido o una vuelta que no figura.
func TestNoHayRedirectAbierto(t *testing.T) {
	ts, _, cliente := armar(t)
	resp, _ := pedirAutorizacion(t, ts, cliente, url.Values{"redirect_uri": {"https://malo.ejemplo/robar"}})
	if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
		t.Fatalf("una vuelta que no está en el documento no se sigue: %d", resp.StatusCode)
	}
	resp, _ = pedirAutorizacion(t, ts, "ftp://raro/cliente.json", nil)
	if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
		t.Fatalf("un client_id inválido no se sigue: %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Error("las páginas del login no se pueden embeber")
	}
}

func TestSoloUnaPersonaAprueba(t *testing.T) {
	ts, _, cliente := armar(t)
	_, pedido := pedirAutorizacion(t, ts, cliente, nil)
	if code, _ := aprobar(t, ts, pedido, "simple", false); code != http.StatusForbidden {
		t.Fatalf("sin persona no se aprueba: %d", code)
	}
	if code, out := aprobar(t, ts, pedido, "inventado", true); code != http.StatusBadRequest {
		t.Fatalf("un perfil desconocido no se aprueba: %d %v", code, out)
	}
	if code, _ := aprobar(t, ts, pedido, "simple", true); code != http.StatusBadRequest {
		t.Fatal("un pedido se responde una sola vez")
	}
}

func TestLaLlaveEsParaEsteServidor(t *testing.T) {
	ts, _, cliente := armar(t)
	resp, _ := pedirAutorizacion(t, ts, cliente, url.Values{"resource": {"https://otro.ejemplo/mcp"}})
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if loc.Query().Get("error") != "invalid_target" {
		t.Fatalf("una audiencia ajena se rechaza: %v", loc)
	}
	st, out := canjear(t, ts, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"x"}, "client_id": {cliente}, "resource": {"https://otro.ejemplo/mcp"}})
	if st != 400 || out["error"] != "invalid_target" {
		t.Fatalf("tampoco en el token: %d %v", st, out)
	}
}

// En producción el lector no baja de direcciones internas ni sin https.
func TestElLectorCIMDNoTocaLaRedInterna(t *testing.T) {
	leer := LectorCIMD(false)
	for _, id := range []string{"http://ejemplo.com/c.json", "https://127.0.0.1/c.json", "https://localhost/c.json", "https://10.0.0.5/c.json", "https://ejemplo.com"} {
		if _, err := leer(id); err == nil {
			t.Errorf("%s no se tiene que poder leer", id)
		}
	}
}

// Con el portero encendido hay dos recursos. Una llave se pide para uno, se
// emite para ese, se renueva para ese, y el consentimiento dice cuál es.
func TestRecursoDeHerramientas(t *testing.T) {
	ts, store, cliente := armar(t)
	if resp, _ := pedirAutorizacion(t, ts, cliente, url.Values{"resource": {ts.URL + "/herramientas/mcp"}}); resp.StatusCode != http.StatusFound {
		t.Fatalf("apagado, /herramientas/mcp es otro servidor: %d", resp.StatusCode)
	}

	ts, store, cliente = armarCon(t, true)
	var prm map[string]any
	resp, _ := http.Get(ts.URL + "/.well-known/oauth-protected-resource/herramientas/mcp")
	json.NewDecoder(resp.Body).Decode(&prm)
	resp.Body.Close()
	if prm["resource"] != ts.URL+"/herramientas/mcp" {
		t.Fatalf("metadatos del recurso de herramientas: %v", prm)
	}
	v := url.Values{"resource": {ts.URL + "/herramientas/mcp"}}
	vUrl := ts.URL + "/oauth/authorize?" + url.Values{"response_type": {"code"}, "client_id": {cliente}, "redirect_uri": {"https://app.ejemplo/vuelta"},
		"code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"}, "state": {"xyz"}, "resource": v["resource"]}.Encode()
	r2, _ := sinRedirigir().Get(vUrl)
	pagina, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if !strings.Contains(string(pagina), "use tus herramientas") || strings.Contains(string(pagina), `name="perfil"`) {
		t.Fatal("el consentimiento dice que son las herramientas, sin perfiles de memoria")
	}
	_, pedido := pedirAutorizacion(t, ts, cliente, v)
	code, out := aprobar(t, ts, pedido, "", true)
	if code != 200 {
		t.Fatalf("aprobar: %d %v", code, out)
	}
	ru, _ := url.Parse(out["redirect"].(string))
	form := url.Values{"grant_type": {"authorization_code"}, "code": {ru.Query().Get("code")}, "client_id": {cliente},
		"redirect_uri": {"https://app.ejemplo/vuelta"}, "code_verifier": {verifier}, "resource": {ts.URL + "/mcp"}}
	if c, _ := canjear(t, ts, form); c != http.StatusBadRequest {
		t.Fatal("un código de herramientas no se canjea por una llave de la memoria")
	}
	_, pedido = pedirAutorizacion(t, ts, cliente, v)
	_, out = aprobar(t, ts, pedido, "", true)
	ru, _ = url.Parse(out["redirect"].(string))
	form.Set("code", ru.Query().Get("code"))
	form.Set("resource", ts.URL+"/herramientas/mcp")
	c, tok := canjear(t, ts, form)
	if c != 200 {
		t.Fatalf("canje: %d %v", c, tok)
	}
	tk, ok := store.Verify(tok["access_token"].(string), "2026-11-30")
	if !ok || tk.Resource != ts.URL+"/herramientas/mcp" {
		t.Fatalf("la llave queda atada al recurso de herramientas: %+v", tk)
	}
	ren := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok["refresh_token"].(string)}, "client_id": {cliente}, "resource": {ts.URL + "/mcp"}}
	if c, _ := canjear(t, ts, ren); c != http.StatusBadRequest {
		t.Fatal("renovar no cambia de recurso")
	}
	ren.Del("resource")
	if c, nueva := canjear(t, ts, ren); c != 200 {
		t.Fatalf("renovar sin resource conserva el suyo: %d %v", c, nueva)
	} else if tk, _ := store.Verify(nueva["access_token"].(string), "2026-11-30"); tk.Resource != ts.URL+"/herramientas/mcp" {
		t.Fatal("y sigue siendo de herramientas")
	}
	_ = store
}

// Una app que no manda el resource: el alcance del 401 de /herramientas/mcp
// alcanza para que la llave sea de herramientas. Y no se mezclan.
func TestAlcanceDeHerramientasSinResource(t *testing.T) {
	ts, store, cliente := armarCon(t, true)
	sinResource := url.Values{"resource": {""}, "scope": {ScopeHerramientas + " offline_access"}}
	_, pedido := pedirAutorizacion(t, ts, cliente, sinResource)
	if pedido == "" {
		t.Fatal("con el alcance de herramientas y sin resource, se puede pedir")
	}
	_, out := aprobar(t, ts, pedido, "", true)
	ru, _ := url.Parse(out["redirect"].(string))
	c, tok := canjear(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {ru.Query().Get("code")}, "client_id": {cliente},
		"redirect_uri": {"https://app.ejemplo/vuelta"}, "code_verifier": {verifier}})
	if c != 200 || tok["scope"] != ScopeHerramientas {
		t.Fatalf("canje: %d %v", c, tok)
	}
	if tk, _ := store.Verify(tok["access_token"].(string), "2026-11-30"); tk.Resource != ts.URL+"/herramientas/mcp" {
		t.Fatalf("la llave es de herramientas: %+v", tk)
	}
	if _, p := pedirAutorizacion(t, ts, cliente, url.Values{"resource": {ts.URL + "/mcp"}, "scope": {ScopeHerramientas}}); p == "" {
		t.Fatal("si viene el resource, manda el resource")
	}
	if resp, _ := pedirAutorizacion(t, ts, cliente, url.Values{"scope": {"admin"}}); !strings.Contains(resp.Header.Get("Location"), "invalid_scope") {
		t.Fatal("un alcance que no existe es un error")
	}
	ambos := url.Values{"resource": {""}, "scope": {Scope + " " + ScopeHerramientas}}
	if resp, _ := pedirAutorizacion(t, ts, cliente, ambos); !strings.Contains(resp.Header.Get("Location"), "invalid_scope") {
		t.Fatal("una llave es para una sola cosa")
	}
	// Con las herramientas apagadas, ese alcance no existe.
	ts2, _, cliente2 := armar(t)
	if resp, _ := pedirAutorizacion(t, ts2, cliente2, sinResource); !strings.Contains(resp.Header.Get("Location"), "invalid_scope") {
		t.Fatal("sin herramientas, el alcance no existe")
	}
}
