package web

// Las herramientas (Fase 5): lo que la persona ve y decide del portero.
//
// Todo esto es del dueño (rutasDeAdministracion): qué servicios se conectan,
// qué herramientas se aprueban, con qué clase, y qué APIs se convierten. Las
// llaves no pasan por acá: viven en el entorno del servidor
// (COGO_PORTERO_<SERVICIO>_KEY) y el visor solo dice si están.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/portero"
	"github.com/diegoparras/cogo/internal/secretscan"
)

// UsarPortero engancha el catálogo de herramientas (el mismo que usa el
// servidor del portero) y dice si el portero está encendido.
func (s *Server) UsarPortero(cat *portero.Catalogo, encendido bool, o portero.OpcionesConfig) {
	s.herramientas, s.porteroEncendido, s.porteroOpciones = cat, encendido, o
}

// UsarHerramientasParaApps dice la dirección pública de las herramientas para
// las apps de chat (https://tu-dominio/herramientas/mcp).
func (s *Server) UsarHerramientasParaApps(url string) { s.porteroApps = url }

func (s *Server) catalogo() *portero.Catalogo {
	if s.herramientas == nil {
		s.herramientas = portero.Abrir(s.dir) // tests y procesos sin portero
	}
	return s.herramientas
}

type servicioVista struct {
	portero.Servicio
	Variable string `json:"variable"` // la variable de entorno de su llave
	Llave    bool   `json:"llave"`    // si está puesta (nunca su valor)
}

func (s *Server) handlePortero(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	cat := s.catalogo()
	var svs []servicioVista
	for _, sv := range cat.Servicios() {
		_, v := sv.Llave(os.Getenv)
		svs = append(svs, servicioVista{Servicio: sv, Variable: portero.VariableDeLlave(sv.Nombre), Llave: v != ""})
	}
	uso := map[string]int{}
	for _, l := range portero.Llamadas(s.dir, time.Now().UTC().AddDate(0, 0, -7)) {
		uso[l.Decision]++
	}
	writeJSON(w, map[string]any{
		"ok": true, "encendido": s.porteroEncendido, "direccion": s.porteroOpciones.DireccionCOGO,
		"servicios": svs, "herramientas": cat.Herramientas(), "pendientes": cat.Pendientes(), "uso": uso,
		"modelo": s.provider != nil && s.provider.Available(), "url_apps": s.porteroApps,
	})
}

func (s *Server) handlePorteroServicio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		portero.Servicio
		Quitar bool `json:"quitar"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	cat := s.catalogo()
	if in.Quitar {
		if err := cat.QuitarServicio(in.Nombre); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	// Desde acá solo se agregan servidores MCP; una API entra convertida.
	in.Tipo = portero.TipoMCP
	in.Esquema = ""
	if err := validarDireccion(in.Direccion); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := cat.PonerServicio(in.Servicio); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "variable": portero.VariableDeLlave(in.Nombre)})
}

// validarDireccion: http(s) y nada más. Una dirección con usuario y clave
// adentro dejaría una llave escrita en el catálogo.
func validarDireccion(d string) error {
	d = strings.TrimSpace(d)
	if !strings.HasPrefix(d, "https://") && !strings.HasPrefix(d, "http://") {
		return errDireccion("la dirección empieza con https:// (o http:// dentro de tu red)")
	}
	if strings.Contains(strings.SplitN(strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://"), "/", 2)[0], "@") {
		return errDireccion("la dirección no puede llevar usuario ni clave: la llave va en el entorno del servidor")
	}
	return nil
}

type errDireccion string

func (e errDireccion) Error() string { return string(e) }

func (s *Server) handlePorteroHerramienta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Servicio string `json:"servicio"`
		Nombre   string `json:"nombre"`
		Estado   string `json:"estado,omitempty"`
		Clase    string `json:"clase,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	cat := s.catalogo()
	quien := auth.Caller(r)
	if in.Clase != "" {
		if err := cat.PonerClase(in.Servicio, in.Nombre, in.Clase, quien); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if in.Estado != "" {
		if err := cat.Decidir(in.Servicio, in.Nombre, portero.Estado(in.Estado), quien, time.Now().UTC()); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	h, _ := cat.Herramienta(in.Servicio, in.Nombre)
	writeJSON(w, map[string]any{"ok": true, "herramienta": h})
}

// handlePorteroBorrador le pide al modelo de COGO una descripción OpenAPI a
// partir de la documentación pegada. Es un borrador: la persona lo revisa.
func (s *Server) handlePorteroBorrador(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Nombre        string `json:"nombre"`
		Direccion     string `json:"direccion"`
		Documentacion string `json:"documentacion"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil {
		http.Error(w, "pedido inválido (hasta 256 KB de documentación)", http.StatusBadRequest)
		return
	}
	if err := portero.ValidarNombre(in.Nombre); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validarDireccion(in.Direccion); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(in.Documentacion) == "" {
		http.Error(w, "pegá la documentación de la API", http.StatusBadRequest)
		return
	}
	// La documentación va a un modelo: si trae una llave, no sale.
	if hallados := secretscan.Scan([]byte(in.Documentacion)); len(hallados) > 0 {
		http.Error(w, "la documentación tiene algo que parece una llave ("+secretscan.Summary(hallados)+"): sacala antes de convertir", http.StatusBadRequest)
		return
	}
	s.mu.RLock()
	p := s.provider
	s.mu.RUnlock()
	if p == nil || !p.Available() {
		http.Error(w, "para convertir desde la documentación hace falta un modelo (Ajustes · Modelo IA). Si la API tiene OpenAPI, pegala directo.", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	out, err := p.Complete(ctx, portero.PromptConvertir(in.Nombre, in.Direccion, in.Documentacion))
	if err != nil {
		http.Error(w, "el modelo no contestó: "+err.Error(), http.StatusBadGateway)
		return
	}
	esquema := portero.LimpiarJSON(out)
	var bonito json.RawMessage = []byte(esquema)
	if b, err := json.MarshalIndent(bonito, "", "  "); err == nil {
		esquema = string(b)
	}
	n, verr := portero.ValidarOpenAPI([]byte(esquema))
	res := map[string]any{"ok": true, "esquema": esquema, "operaciones": portero.Operaciones([]byte(esquema)), "cantidad": n}
	if verr != nil {
		res["problema"] = verr.Error()
	}
	writeJSON(w, res)
}

// handlePorteroAPI guarda una API convertida (revisada por la persona).
func (s *Server) handlePorteroAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Nombre    string   `json:"nombre"`
		Direccion string   `json:"direccion"`
		Esquema   string   `json:"esquema"`
		Quienes   []string `json:"quienes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20+8<<10)).Decode(&in); err != nil {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	if err := portero.ValidarNombre(in.Nombre); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validarDireccion(in.Direccion); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b := []byte(strings.TrimSpace(in.Esquema))
	if _, err := portero.ValidarOpenAPI(b); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if hallados := secretscan.Scan(b); len(hallados) > 0 {
		http.Error(w, "la descripción tiene algo que parece una llave: las llaves van en el entorno del servidor", http.StatusBadRequest)
		return
	}
	d := portero.DirAPIs(s.dir)
	if err := os.MkdirAll(d, 0o700); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	archivo := in.Nombre + ".json"
	if err := os.WriteFile(filepath.Join(d, archivo), b, 0o600); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sv := portero.Servicio{Nombre: in.Nombre, Tipo: portero.TipoOpenAPI, Direccion: in.Direccion, Esquema: archivo, Quienes: in.Quienes}
	if err := s.catalogo().PonerServicio(sv); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "operaciones": portero.Operaciones(b), "variable": portero.VariableDeLlave(in.Nombre)})
}

func (s *Server) handlePorteroConfig(w http.ResponseWriter, r *http.Request) {
	y, err := portero.Config(s.catalogo(), s.porteroOpciones, os.Getenv)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "yaml": string(y)})
}
