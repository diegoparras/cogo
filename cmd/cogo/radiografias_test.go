package main

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func nombresDeTools(t *testing.T, srv *mcp.Server) map[string]string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientT, serverT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool.Description
	}
	return out
}

// Las radiografías se quedan en el binario y se presentan como lo que son:
// dos tools que no tocan el vault. Vienen apagadas: solo el perfil "todo" las
// expone, y -sin-radiografias las apaga incluso ahí.
func TestPerfilesDeTools(t *testing.T) {
	todo := nombresDeTools(t, newMCPServerCon(t.TempDir(), opcionesMCP{Perfil: PerfilTodo}))
	if len(todo) != 16 || todo["guard"] == "" || todo["xray"] == "" {
		t.Fatalf("el perfil todo son 16 tools con guard y xray: %d", len(todo))
	}
	for _, n := range []string{"guard", "xray"} {
		if !strings.HasPrefix(todo[n], "This does not read or write the vault") {
			t.Errorf("%s tiene que decir primero que no toca el vault: %q", n, todo[n])
		}
	}

	completo := nombresDeTools(t, newMCPServer(t.TempDir()))
	if len(completo) != 14 || completo["guard"] != "" || completo["xray"] != "" {
		t.Fatalf("por defecto (completo) son 14, sin guard ni xray: %d", len(completo))
	}
	for n := range todo {
		if n != "guard" && n != "xray" && completo[n] == "" {
			t.Errorf("el perfil por defecto no puede sacar %q", n)
		}
	}

	forzado := nombresDeTools(t, newMCPServerCon(t.TempDir(), opcionesMCP{Perfil: PerfilTodo, SinRadiografias: true}))
	if len(forzado) != 14 || forzado["guard"] != "" {
		t.Fatalf("-sin-radiografias las apaga aun con el perfil todo: %d", len(forzado))
	}

	simple := nombresDeTools(t, newMCPServerCon(t.TempDir(), opcionesMCP{Perfil: PerfilSimple}))
	if len(simple) != 5 {
		t.Fatalf("el perfil simple son las cinco puertas: %d", len(simple))
	}
	for _, n := range []string{"pack", "capture", "gap", "authorize", "recall"} {
		if simple[n] == "" {
			t.Errorf("al perfil simple le falta %q", n)
		}
	}
}

func TestPerfilDesconocidoSeRechaza(t *testing.T) {
	for _, p := range []string{"", PerfilSimple, PerfilCompleto, PerfilTodo} {
		if err := validarPerfil(p); err != nil {
			t.Errorf("%q tiene que valer: %v", p, err)
		}
	}
	if err := validarPerfil("full"); err == nil {
		t.Error("un perfil desconocido no puede caer en silencio a otro")
	}
}
