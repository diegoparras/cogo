package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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

// La búsqueda por significado (con un modelo de embeddings configurado) también devuelve `resultados`, en el mismo
// orden que el texto y con la nota entera.
func TestSearchSemanticaDatosOrdenados(t *testing.T) {
	dir := t.TempDir()
	notas := map[string]string{"alfa": "alfa vive en el norte", "beta": "beta vive en el centro", "gamma": "gamma vive en el sur"}
	for id, claim := range notas {
		n := &core.Note{ID: id, Type: "bug", Project: "casa", Body: "## Claim\n" + claim + "\n\nCuerpo largo de " + id + ".",
			LastVerified: today(), Check: core.Check{Status: "not_run"}}
		if err := core.WriteNoteFile(filepath.Join(dir, id+".md"), n); err != nil {
			t.Fatal(err)
		}
	}
	vectores := func(texto string) []float64 {
		switch {
		case strings.Contains(texto, "alfa"):
			return []float64{1, 0}
		case strings.Contains(texto, "beta"):
			return []float64{0.6, 0.8}
		case strings.Contains(texto, "gamma"):
			return []float64{0, 1}
		}
		return []float64{1, 0.2} // la pregunta: lo más parecido es alfa, después beta, después gamma
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		type dato struct {
			Embedding []float64 `json:"embedding"`
		}
		var out struct {
			Data []dato `json:"data"`
		}
		for _, x := range in.Input {
			out.Data = append(out.Data, dato{Embedding: vectores(x)})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	t.Setenv("COGO_LLM_BASE_URL", srv.URL)
	t.Setenv("COGO_EMBED_MODEL", "modelo-de-prueba")

	ctx, cs := sesionDeNotas(t, dir)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "pregunta"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(toolText(res), "🔎 semántico") {
		t.Fatalf("no fue la búsqueda por significado: %q", toolText(res))
	}
	var deltexto []string
	for _, m := range regexp.MustCompile("`([a-z]+)`").FindAllStringSubmatch(toolText(res), -1) {
		deltexto = append(deltexto, m[1])
	}
	rs, _ := objetoDe(t, res)["resultados"].([]any)
	if len(rs) != 3 || len(deltexto) != 3 {
		t.Fatalf("resultados %#v, texto %q", rs, toolText(res))
	}
	for i, x := range rs {
		r := x.(map[string]any)
		if r["id"] != deltexto[i] {
			t.Errorf("el orden de los datos no es el del texto en %d: %v vs %v", i, r["id"], deltexto)
		}
		if texto, _ := r["texto"].(string); !strings.Contains(texto, "Cuerpo largo de "+deltexto[i]) {
			t.Errorf("%s: falta la nota entera: %q", deltexto[i], texto)
		}
	}
	if strings.Join(deltexto, ",") != "alfa,beta,gamma" {
		t.Errorf("orden por significado inesperado: %v", deltexto)
	}
}

// `estado` repite lo que el texto muestra entre corchetes: archived, retracted, superseded o dormant; la activa no lo trae.
func TestSearchEstadoEnLosResultados(t *testing.T) {
	dir := t.TempDir()
	vieja := today().AddDays(-4000) // la nota expirada
	for _, n := range []*core.Note{
		{ID: "viva", Type: "bug", Body: "## Claim\nmanzana activa", LastVerified: today(), Check: core.Check{Status: "not_run"}},
		{ID: "guardada", Type: "bug", Status: "archived", Body: "## Claim\nmanzana guardada", LastVerified: today(), Check: core.Check{Status: "not_run"}},
		{ID: "dormida", Type: "bug", Body: "## Claim\nmanzana dormida", LastVerified: vieja, Check: core.Check{Status: "not_run"}},
	} {
		if err := core.WriteNoteFile(filepath.Join(dir, n.ID+".md"), n); err != nil {
			t.Fatal(err)
		}
	}
	core.SetUso(func(id string, ahora time.Time) time.Duration { return 1000 * 24 * time.Hour })
	core.SetDiasSinConsultar(func() int { return 30 })
	t.Cleanup(func() { core.SetUso(nil); core.SetDiasSinConsultar(nil) })

	ctx, cs := sesionDeNotas(t, dir)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "manzana", "include_archived": true}})
	if err != nil {
		t.Fatal(err)
	}
	rs, _ := objetoDe(t, res)["resultados"].([]any)
	estados := map[string]any{}
	for _, x := range rs {
		r := x.(map[string]any)
		if e, hay := r["estado"]; hay {
			estados[r["id"].(string)] = e
		}
	}
	if len(rs) != 3 || len(estados) != 2 || estados["guardada"] != "archived" || estados["dormida"] != "dormant" {
		t.Errorf("estados: %v (%v)", estados, toolText(res))
	}
	if v, hay := estados["viva"]; hay {
		t.Errorf("la nota activa no trae estado: %v", v)
	}
}

// Las descripciones dicen la verdad: search lista una línea por acierto en el texto y trae las notas enteras aparte.
func TestSearchDescripcionDiceQueHayCuerpos(t *testing.T) {
	ctx, cs := sesionDeNotas(t, t.TempDir())
	lista, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range lista.Tools {
		if tl.Name == "search" {
			if strings.Contains(tl.Description, "no bodies") || !strings.Contains(tl.Description, "structuredContent") {
				t.Errorf("la descripción de search miente o no avisa de los datos: %q", tl.Description)
			}
			return
		}
	}
	t.Fatal("no está search")
}
