package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/oauth"
	"github.com/diegoparras/cogo/internal/tokens"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// De punta a punta, con el gate de verdad: una app de chat llega sin llave, el
// 401 le dice dónde están los metadatos, la persona aprueba con su llave raíz
// eligiendo el perfil de chat, la app canjea con PKCE y entra viendo solo sus
// cinco herramientas. Y una llave del login emitida para otro servidor no pasa.
func TestUnaAppDeChatEntraPorElLogin(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	publica := "http://" + ln.Addr().String()
	t.Setenv("COGO_PUBLIC_URL", publica)
	t.Setenv("COGO_MCP_TOKEN", "raiz-de-prueba")
	t.Setenv("AUTH_MODE", "")

	// El documento CIMD de la app, servido aparte.
	var docURL string
	doc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"client_id": docURL, "client_name": "ChatGPT",
			"redirect_uris": []string{"https://chat.ejemplo/vuelta"}})
	}))
	defer doc.Close()
	docURL = doc.URL + "/cliente.json"
	lectorCIMDPruebas = oauth.LectorCIMD(true)
	defer func() { lectorCIMDPruebas = nil }()

	store := tokens.Open(dir)
	authn, err := auth.FromEnv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o, err := configurarOAuth(authn, store, false)
	if err != nil || o == nil {
		t.Fatalf("el login se enciende: %v", err)
	}
	authn.SetVerifierPorRuta(verificadorConAudiencia(store, o))
	d := nuevasDeps(dir)
	srv := newMCPServerDeps(d, opcionesMCP{})
	mux := http.NewServeMux()
	mux.Handle("/mcp", handlerMCPPorPerfil(servidoresPorPerfil(d, opcionesMCP{}, srv)))
	montarOAuth(mux, o)
	ts := &httptest.Server{Listener: ln, Config: &http.Server{Handler: authn.Gate(enforceAdmin(mux))}}
	ts.Start()
	defer ts.Close()

	// 1. Sin llave: 401 con el camino a los metadatos.
	resp, _ := http.Post(publica+"/mcp", "application/json", strings.NewReader(`{}`))
	resp.Body.Close()
	if resp.StatusCode != 401 || !strings.Contains(resp.Header.Get("WWW-Authenticate"), `resource_metadata="`+publica+`/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("el 401 dice dónde están los metadatos: %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	// 2. Autorizar, aprobar y canjear.
	const verifier = "verificador-pkce-de-la-prueba-0123456789-abcdefghijk"
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {docURL}, "redirect_uri": {"https://chat.ejemplo/vuelta"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"state": {"s1"}, "resource": {publica + "/mcp"}}
	resp, err = http.Get(publica + "/oauth/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	pagina, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m := regexp.MustCompile(`const pedido = "([^"]+)"`).FindSubmatch(pagina)
	if m == nil || !strings.Contains(string(pagina), "ChatGPT") {
		t.Fatalf("la pantalla de consentimiento: %d", resp.StatusCode)
	}
	aprobarCon := func(llave string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]any{"pedido": string(m[1]), "permite": true, "perfil": "simple"})
		req, _ := http.NewRequest(http.MethodPost, publica+"/api/oauth/aprobar", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+llave)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var out map[string]any
		json.NewDecoder(r.Body).Decode(&out)
		return r.StatusCode, out
	}
	agente, _, _ := store.Create("un agente", "", false, "2026-11-30")
	if code, _ := aprobarCon(agente); code != http.StatusForbidden {
		t.Fatalf("una llave emitida (la de un agente) no aprueba: %d", code)
	}
	code, out := aprobarCon("raiz-de-prueba")
	if code != 200 || out["ok"] != true {
		t.Fatalf("la persona aprueba: %d %v", code, out)
	}
	vuelta, _ := url.Parse(out["redirect"].(string))
	resp, _ = http.PostForm(publica+"/oauth/token", url.Values{"grant_type": {"authorization_code"},
		"code": {vuelta.Query().Get("code")}, "redirect_uri": {"https://chat.ejemplo/vuelta"},
		"client_id": {docURL}, "code_verifier": {verifier}, "resource": {publica + "/mcp"}})
	var tok map[string]any
	json.NewDecoder(resp.Body).Decode(&tok)
	resp.Body.Close()
	acceso, _ := tok["access_token"].(string)
	if acceso == "" {
		t.Fatalf("canje: %v", tok)
	}

	// 3. Entra con su llave y ve solo las cinco puertas.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	hc := &http.Client{Transport: conBearer{token: acceso, base: http.DefaultTransport}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "chat", Version: "0"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: publica + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatalf("la app entra con la llave del login: %v", err)
	}
	lista, err := cs.ListTools(ctx, nil)
	cs.Close()
	if err != nil || len(lista.Tools) != 5 {
		t.Fatalf("ve las cinco puertas del perfil aprobado: %v %d", err, len(lista.Tools))
	}

	// 4. Una llave del login emitida para otro servidor no pasa.
	ajena, err := store.OtorgarOAuth("otra", docURL, "https://otro.ejemplo/mcp", "simple", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, publica+"/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+ajena.Acceso)
	r, _ := http.DefaultClient.Do(req)
	r.Body.Close()
	if r.StatusCode != 401 {
		t.Fatalf("una llave de otra audiencia no entra: %d", r.StatusCode)
	}
}

func TestLoginSinAuthNoArranca(t *testing.T) {
	t.Setenv("COGO_PUBLIC_URL", "https://cogo.ejemplo.com")
	t.Setenv("COGO_MCP_TOKEN", "")
	t.Setenv("AUTH_MODE", "")
	authn, _ := auth.FromEnv(context.Background())
	if _, err := configurarOAuth(authn, tokens.Open(t.TempDir()), false); err == nil {
		t.Fatal("sin auth no hay persona que apruebe: el login no se enciende")
	}
	for _, u := range []string{"http://cogo.ejemplo.com", "https://cogo.ejemplo.com/algo", "ftp://x"} {
		if validarURLPublica(u) == nil {
			t.Errorf("%s no es una dirección pública válida", u)
		}
	}
}
