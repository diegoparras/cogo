package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/core"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func sesionDeNotas(t *testing.T, dir string) (context.Context, *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	clientT, serverT := mcp.NewInMemoryTransports()
	go func() { _ = newMCPServer(dir).Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return ctx, cs
}

func objetoDe(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	m, ok := res.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structuredContent tendría que ser un objeto: %#v", res.StructuredContent)
	}
	return m
}

func TestCaptureDatosOrdenados(t *testing.T) {
	ctx, cs := sesionDeNotas(t, t.TempDir())
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "capture", Arguments: map[string]any{
		"type": "bug", "project": "casa", "id": "gotera", "body": "## Claim\nHay una gotera en el baño",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(toolText(res), `captured "gotera" as `) {
		t.Fatalf("el texto cambió: %q", toolText(res))
	}
	m := objetoDe(t, res)
	if m["guardada"] != true || m["id"] != "gotera" {
		t.Fatalf("datos: %#v", m)
	}
}

func TestCaptureSecretoDatosOrdenados(t *testing.T) {
	ctx, cs := sesionDeNotas(t, t.TempDir())
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "capture", Arguments: map[string]any{
		"type": "runbook", "project": "p", "id": "clave", "body": "## Claim\nla clave es AKIAIOSFODNN7EXAMPLE",
	}})
	if err != nil {
		t.Fatal(err)
	}
	txt := toolText(res)
	if !strings.HasPrefix(txt, "⛔ Not stored — possible secret(s) detected: ") ||
		!strings.HasSuffix(txt, ". A note is memory that other agents will read: clean the content first.") {
		t.Fatalf("el texto cambió: %q", txt)
	}
	m := objetoDe(t, res)
	if m["guardada"] != false || m["motivo"] != "secreto" {
		t.Fatalf("datos: %#v", m)
	}
	if _, ok := m["id"]; ok {
		t.Fatalf("no debería traer id: %#v", m)
	}
}

func TestSearchDatosOrdenados(t *testing.T) {
	dir := t.TempDir()
	largo := "## Claim\n" + strings.Repeat("la gotera del baño sigue goteando por la pared. ", 6)
	for _, n := range []*core.Note{
		{ID: "gotera", Type: "bug", Project: "casa", Body: largo, Author: "token:ana", LastVerified: today(), Check: core.Check{Status: "not_run"}},
		{ID: "gotera-otra", Type: "bug", Project: "otro", Body: "## Claim\ngotera en otro lugar", LastVerified: today(), Check: core.Check{Status: "not_run"}},
	} {
		if err := core.WriteNoteFile(filepath.Join(dir, n.ID+".md"), n); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cs := sesionDeNotas(t, dir)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "gotera", "project": "casa"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(toolText(res), "- ") || strings.Contains(toolText(res), "gotera-otra") {
		t.Fatalf("el texto cambió: %q", toolText(res))
	}
	rs, _ := objetoDe(t, res)["resultados"].([]any)
	if len(rs) != 1 {
		t.Fatalf("resultados: %#v", rs)
	}
	r := rs[0].(map[string]any)
	texto, _ := r["texto"].(string)
	if r["id"] != "gotera" || r["proyecto"] != "casa" || r["tipo"] != "bug" || r["autor"] != "token:ana" ||
		r["verificada"] != today().String() || r["color"] == "" || len([]rune(texto)) <= 100 || !strings.Contains(texto, "sigue goteando") {
		t.Fatalf("resultado: %#v", r)
	}
	if !strings.HasSuffix(strings.TrimSpace(texto), "pared.") {
		t.Fatalf("el texto no es el cuerpo entero: %q", texto)
	}
}

func TestSearchSinResultadosEsListaVacia(t *testing.T) {
	ctx, cs := sesionDeNotas(t, t.TempDir())
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "nada"}})
	if err != nil {
		t.Fatal(err)
	}
	if toolText(res) != "no matching notes" {
		t.Fatalf("el texto cambió: %q", toolText(res))
	}
	rs, ok := objetoDe(t, res)["resultados"].([]any)
	if !ok || len(rs) != 0 {
		t.Fatalf("tendría que ser [] y no null: %#v", objetoDe(t, res))
	}
}
