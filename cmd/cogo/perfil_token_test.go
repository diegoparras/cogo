package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/tokens"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Un mismo COGO atiende a un chat y a un agente de código: cada token ve solo
// las tools de su perfil, y una tool ajena no se puede ni listar ni llamar.
func TestCadaTokenVeLasToolsDeSuPerfil(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COGO_MCP_TOKEN", "raiz-de-prueba")
	t.Setenv("AUTH_MODE", "")

	store := tokens.Open(dir)
	chat, _, err := store.CreateConPerfil("ChatGPT", "", false, PerfilSimple, "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	codigo, _, _ := store.Create("Claude Code", "", false, "2026-11-30")
	radio, _, _ := store.CreateConPerfil("Laboratorio", "", false, PerfilTodo, "2026-11-30")

	d := nuevasDeps(dir)
	opciones := opcionesMCP{}
	srv := newMCPServerDeps(d, opciones)
	authn, err := auth.FromEnv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	authn.SetVerifierConPerfil(func(secret string) (string, bool, string, bool) {
		tk, ok := store.Verify(secret, "2026-11-30")
		return tk.Label, tk.ReadOnly, tk.Profile, ok
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", handlerMCPPorPerfil(servidoresPorPerfil(d, opciones, srv)))
	ts := httptest.NewServer(authn.Gate(mux))
	defer ts.Close()

	conectar := func(secreto string) (*mcp.ClientSession, context.CancelFunc) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		hc := &http.Client{Transport: conBearer{token: secreto, base: http.DefaultTransport}}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx,
			&mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true}, nil)
		if err != nil {
			cancel()
			t.Fatalf("no conecta: %v", err)
		}
		return cs, cancel
	}
	cuantas := func(secreto string) (int, *mcp.ClientSession, context.CancelFunc) {
		cs, cancel := conectar(secreto)
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Tools), cs, cancel
	}

	n, cs, cancel := cuantas(chat)
	if n != 5 {
		t.Errorf("el token de chat ve las cinco puertas: %d", n)
	}
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "verify", Arguments: map[string]any{"id": "x"}}); err == nil && !res.IsError {
		t.Error("el token de chat no puede llamar una tool que no está en su perfil")
	}
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "pack", Arguments: map[string]any{"query": ""}}); err != nil || res.IsError {
		t.Errorf("el token de chat sí puede consultar: %v", err)
	}
	cs.Close()
	cancel()

	if n, cs, cancel := cuantas(codigo); n != 14 {
		t.Errorf("un token sin perfil ve el del servidor (completo, 14): %d", n)
		cs.Close()
		cancel()
	} else {
		cs.Close()
		cancel()
	}
	if n, cs, cancel := cuantas(radio); n != 16 {
		t.Errorf("el token con perfil todo ve las radiografías: %d", n)
		cs.Close()
		cancel()
	} else {
		cs.Close()
		cancel()
	}
	if n, cs, cancel := cuantas("raiz-de-prueba"); n != 14 {
		t.Errorf("la raíz ve el perfil del servidor: %d", n)
		cs.Close()
		cancel()
	} else {
		cs.Close()
		cancel()
	}
}
