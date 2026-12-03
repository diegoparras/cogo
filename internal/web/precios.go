package web

// Precios y sugerencias de ruteo desde el catálogo de Tokedex (Artificial
// Analysis). Ver internal/gateway/tokedex.go. Todo bajo /api/gasto: es del
// dueño (rutasDeAdministracion).

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/diegoparras/cogo/internal/gateway"
	"github.com/diegoparras/cogo/internal/parametros"
)

// bajarCatalogo se puede cambiar en las pruebas.
var bajarCatalogo = func(ctx context.Context) ([]byte, error) {
	return gateway.BajarCatalogoTokedex(ctx, os.Getenv("COGO_TOKEDEX_URL"))
}

type precioVista struct {
	Modelo string `json:"modelo"`
	gateway.Precio
}

// handlePrecios: GET lista los precios con su fuente; POST trae los de Tokedex.
func (s *Server) handlePrecios(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		var out []precioVista
		for m, p := range gateway.LeerPrecios(s.dir) {
			out = append(out, precioVista{Modelo: m, Precio: p})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Modelo < out[j].Modelo })
		writeJSON(w, map[string]any{"ok": true, "precios": out})
	case http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		b, err := bajarCatalogo(ctx)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		imp, err := gateway.ImportarPrecios(s.dir, b)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "importacion": imp})
	default:
		http.Error(w, "GET o POST", http.StatusMethodNotAllowed)
	}
}

// handleSugerencias: para los modelos usados en los últimos 30 días, qué
// modelo más barato del mismo proveedor se podría probar.
func (s *Server) handleSugerencias(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	cat := gateway.CatalogoGuardado(s.dir)
	if cat == nil {
		writeJSON(w, map[string]any{"ok": true, "sin_catalogo": true, "sugerencias": []any{}})
		return
	}
	cuenta := map[string]int{}
	for _, reg := range gateway.AbrirAlmacen(s.dir).Leer(time.Now().UTC().AddDate(0, 0, -30)) {
		m := reg.Modelo
		if reg.ModeloOriginal != "" {
			m = reg.ModeloOriginal // lo que pidió la herramienta, no a dónde se ruteó
		}
		if m != "" {
			cuenta[m]++
		}
	}
	usados := make([]string, 0, len(cuenta))
	for m := range cuenta {
		usados = append(usados, m)
	}
	sort.Slice(usados, func(i, j int) bool { return cuenta[usados[i]] > cuenta[usados[j]] })
	sug := gateway.Sugerir(cat, usados, gateway.LeerRuteo(s.dir)())
	if sug == nil {
		sug = []gateway.Sugerencia{}
	}
	writeJSON(w, map[string]any{"ok": true, "sugerencias": sug, "usados": len(usados)})
}

// handleRuteo agrega o quita una regla de ruteo (destino vacío = quitar).
func (s *Server) handleRuteo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Modelo  string `json:"modelo"`
		Destino string `json:"destino"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	if err := gateway.PonerRuteo(s.dir, in.Modelo, in.Destino); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	pars := s.pars
	if pars == nil {
		pars = parametros.Defaults()
	}
	modo := pars.Texto("puerta.ruteo")
	writeJSON(w, map[string]any{"ok": true, "ruteo": gateway.LeerRuteo(s.dir)(), "modo": modo})
}
