package main

import (
	"bytes"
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

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/decision"
	"github.com/diegoparras/cogo/internal/oauth"
	"github.com/diegoparras/cogo/internal/portero"
	"github.com/diegoparras/cogo/internal/portero/extmcp"
	"github.com/diegoparras/cogo/internal/tokens"
)

// agentgatewayDePrueba hace lo que hace el de verdad con cada pedido MCP: le
// pregunta a COGO por gRPC (con los encabezados del pedido) y, si pasa, "llama"
// a la herramienta aplicando los cambios de encabezados que COGO pidió. Contesta
// con el Authorization que habría recibido GitHub.
func agentgatewayDePrueba(t *testing.T, cli extmcp.ExtMcpClient, secreto string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&rpc)
		var hs []*extmcp.McpHeader
		for k, vs := range r.Header {
			for _, v := range vs {
				hs = append(hs, &extmcp.McpHeader{Key: strings.ToLower(k), Value: []byte(v)})
			}
		}
		ctx := metadata.AppendToOutgoingContext(r.Context(), "authorization", "Bearer "+secreto)
		res, err := cli.CheckRequest(ctx, &extmcp.McpRequest{ServiceNames: []string{"github"}, Method: rpc.Method, McpRequest: rpc.Params, Headers: hs})
		w.Header().Set("Content-Type", "application/json")
		if err != nil || res.GetError() != nil {
			motivo := "falla cerrada"
			if res != nil {
				motivo = res.GetError().GetReason()
			}
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "error": map[string]any{"code": -32001, "message": motivo}})
			return
		}
		salida := r.Header.Clone()
		for _, k := range res.GetHeaderMutation().GetRemove() {
			salida.Del(k)
		}
		for _, h := range res.GetHeaderMutation().GetSet() {
			salida.Set(h.GetKey(), string(h.GetValue()))
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": map[string]any{"a_github_le_llega": salida.Get("Authorization")}})
	}))
}

func TestUnaAppDeChatUsaLasHerramientasPorElLogin(t *testing.T) {
	soltarRegistro()
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	publica := "http://" + ln.Addr().String()
	t.Setenv("COGO_PUBLIC_URL", publica)
	t.Setenv("COGO_MCP_TOKEN", "raiz-de-prueba")
	t.Setenv("AUTH_MODE", "")
	t.Setenv("COGO_PORTERO_GITHUB_KEY", "ghp_llave_real")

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
	authn, _ := auth.FromEnv(context.Background())
	o, err := configurarOAuth(authn, store, true)
	if err != nil || o == nil {
		t.Fatalf("login con herramientas: %v", err)
	}
	authn.SetVerifierPorRuta(verificadorConAudiencia(store, o))

	// El portero de COGO por gRPC, con GitHub conectado y dos herramientas aprobadas.
	cat := portero.Abrir(dir)
	cat.PonerServicio(portero.Servicio{Nombre: "github", Tipo: portero.TipoMCP, Direccion: "https://api.githubcopilot.com/mcp/", Quienes: []string{"ChatGPT"}})
	cat.Registrar("github", []portero.Info{{Nombre: "get_file_contents"}, {Nombre: "create_issue"}}, time.Now())
	cat.Decidir("github", "get_file_contents", portero.Aprobada, "root", time.Now())
	cat.Decidir("github", "create_issue", portero.Aprobada, "root", time.Now())
	const secreto = "secreto-del-portero-de-prueba-0123456789"
	g := grpc.NewServer(grpc.UnaryInterceptor(portero.ConSecreto(secreto)))
	d := nuevasDeps(dir)
	extmcp.RegisterExtMcpServer(g, servidorDelPortero(d, authn, cat))
	lg, _ := net.Listen("tcp", "127.0.0.1:0")
	go g.Serve(lg)
	defer g.Stop()
	conn, _ := grpc.NewClient(lg.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	defer conn.Close()
	agw := agentgatewayDePrueba(t, extmcp.NewExtMcpClient(conn), secreto)
	defer agw.Close()
	destino, _ := url.Parse(agw.URL)

	mux := http.NewServeMux()
	montarOAuth(mux, o)
	mux.Handle("/herramientas/", puertaHerramientas(destino))
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "memoria") })
	ts := &httptest.Server{Listener: ln, Config: &http.Server{Handler: authn.Gate(enforceReadOnly(enforceAdmin(mux)))}}
	ts.Start()
	defer ts.Close()

	llamar := func(token, ruta, cuerpo string) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodPost, publica+ruta, strings.NewReader(cuerpo))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(b)
	}
	call := func(nombre string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + nombre + `","arguments":{"repo":"cogo"}}}`
	}

	// 1. Sin llave: 401 que dice dónde loguearse para las herramientas.
	resp, _ := llamar("", "/herramientas/mcp", call("get_file_contents"))
	if resp.StatusCode != 401 || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "/.well-known/oauth-protected-resource/herramientas/mcp") {
		t.Fatalf("el 401 lleva a los metadatos de las herramientas: %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	// 2. Una llave por recurso.
	llave := func(recurso string) string {
		const verifier = "verificador-pkce-de-la-prueba-0123456789-abcdefghijk"
		sum := sha256.Sum256([]byte(verifier))
		q := url.Values{"response_type": {"code"}, "client_id": {docURL}, "redirect_uri": {"https://chat.ejemplo/vuelta"},
			"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
			"state": {"s"}, "resource": {publica + recurso}}
		r, _ := http.Get(publica + "/oauth/authorize?" + q.Encode())
		pagina, _ := io.ReadAll(r.Body)
		r.Body.Close()
		m := regexp.MustCompile(`const pedido = "([^"]+)"`).FindSubmatch(pagina)
		if m == nil {
			t.Fatalf("consentimiento para %s: %d", recurso, r.StatusCode)
		}
		body, _ := json.Marshal(map[string]any{"pedido": string(m[1]), "permite": true, "perfil": "simple"})
		req, _ := http.NewRequest(http.MethodPost, publica+"/api/oauth/aprobar", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer raiz-de-prueba")
		r, _ = http.DefaultClient.Do(req)
		var out map[string]any
		json.NewDecoder(r.Body).Decode(&out)
		r.Body.Close()
		vuelta, _ := url.Parse(out["redirect"].(string))
		r, _ = http.PostForm(publica+"/oauth/token", url.Values{"grant_type": {"authorization_code"},
			"code": {vuelta.Query().Get("code")}, "redirect_uri": {"https://chat.ejemplo/vuelta"},
			"client_id": {docURL}, "code_verifier": {verifier}, "resource": {publica + recurso}})
		var tok map[string]any
		json.NewDecoder(r.Body).Decode(&tok)
		r.Body.Close()
		return tok["access_token"].(string)
	}
	deMemoria, deHerramientas := llave("/mcp"), llave("/herramientas/mcp")
	if resp, _ := llamar(deMemoria, "/herramientas/mcp", call("get_file_contents")); resp.StatusCode != 401 {
		t.Fatalf("la llave de la memoria no abre las herramientas: %d", resp.StatusCode)
	}
	if resp, _ := llamar(deHerramientas, "/mcp", `{}`); resp.StatusCode != 401 {
		t.Fatalf("la de herramientas no abre la memoria: %d", resp.StatusCode)
	}

	// 3. Leer pasa: a GitHub le llega su llave, no la de la app.
	resp, cuerpo := llamar(deHerramientas, "/herramientas/mcp", call("get_file_contents"))
	if resp.StatusCode != 200 || !strings.Contains(cuerpo, `"a_github_le_llega":"Bearer ghp_llave_real"`) {
		t.Fatalf("leer pasa con la llave de GitHub: %d %s", resp.StatusCode, cuerpo)
	}

	// 4. Escribir sin respaldo: frena y queda en la bandeja.
	_, cuerpo = llamar(deHerramientas, "/herramientas/mcp", call("create_issue"))
	if !strings.Contains(cuerpo, "NOT AUTHORIZED") || !strings.Contains(cuerpo, "COGO inbox") || strings.Contains(cuerpo, "ghp_llave_real") {
		t.Fatalf("escribir sin respaldo frena, sin entregar la llave: %s", cuerpo)
	}
	texto := portero.TextoDeAccion("github", "create_issue", json.RawMessage(`{"repo":"cogo"}`))
	if _, ok := decision.Abrir(dir).PendienteEnBandeja(texto, time.Now().UTC()); !ok {
		t.Fatal("el pedido espera en la bandeja")
	}

	// 5. Un servicio que no es para esta app, no.
	cat.PonerServicio(portero.Servicio{Nombre: "github", Tipo: portero.TipoMCP, Direccion: "https://api.githubcopilot.com/mcp/", Quienes: []string{"Claude Code"}})
	if _, cuerpo := llamar(deHerramientas, "/herramientas/mcp", call("get_file_contents")); !strings.Contains(cuerpo, "not allowed") {
		t.Fatalf("GitHub es solo para Claude Code: %s", cuerpo)
	}
}
