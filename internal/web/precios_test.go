package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/gateway"
)

func TestPreciosYSugerenciasDesdeElVisor(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	muestra, err := os.ReadFile("../gateway/testdata/tokedex-catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	antes := bajarCatalogo
	bajarCatalogo = func(context.Context) ([]byte, error) { return muestra, nil }
	defer func() { bajarCatalogo = antes }()

	// Sin catálogo todavía, las sugerencias lo dicen.
	if rec := httpGet(mux, "/api/gasto/sugerencias"); !strings.Contains(rec.Body.String(), `"sin_catalogo":true`) {
		t.Fatalf("sin catálogo: %s", rec.Body)
	}
	rec := postJSON(mux, "/api/gasto/precios", "")
	var imp struct {
		Ok          bool                `json:"ok"`
		Importacion gateway.Importacion `json:"importacion"`
	}
	json.Unmarshal(rec.Body.Bytes(), &imp)
	if !imp.Ok || imp.Importacion.Agregados != 7 {
		t.Fatalf("trae los precios: %s", rec.Body)
	}
	if rec := httpGet(mux, "/api/gasto/precios"); !strings.Contains(rec.Body.String(), `"fuente":"tokedex"`) {
		t.Fatalf("los precios dicen su fuente: %s", rec.Body)
	}

	// Pedidos medidos con gpt-6-sol: la sugerencia aparece.
	alm := gateway.AbrirAlmacen(s.dir)
	for i := 0; i < 3; i++ {
		alm.Anotar(gateway.Registro{Hora: time.Now().UTC(), Upstream: "openai", Modelo: "gpt-6-sol", Status: 200})
	}
	rec = httpGet(mux, "/api/gasto/sugerencias")
	var sug struct {
		Sugerencias []gateway.Sugerencia `json:"sugerencias"`
	}
	json.Unmarshal(rec.Body.Bytes(), &sug)
	if len(sug.Sugerencias) != 1 || sug.Sugerencias[0].Candidatos[0].Modelo != "gpt-6.1-sol" {
		t.Fatalf("sugiere gpt-6.1-sol para gpt-6-sol: %s", rec.Body)
	}
	if rec := postJSON(mux, "/api/gasto/ruteo", `{"modelo":"gpt-6-sol","destino":"gpt-6.1-sol"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"modo":"apagado"`) {
		t.Fatalf("agrega la regla y dice en qué modo está el ruteo: %d %s", rec.Code, rec.Body)
	}
	if gateway.LeerRuteo(s.dir)()["gpt-6-sol"] != "gpt-6.1-sol" {
		t.Fatal("la regla queda en ruteo.json")
	}
}
