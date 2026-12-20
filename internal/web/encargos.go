package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/encargo"
)

// La API de encargos para las personas de la oficina (spec 5, 7.7 y 7.10). Sólo existe detrás de la portería:
// serve.go le pasa el Libro compartido (el mismo de la herramienta MCP, con las reglas de la oficina) con
// UsarEncargos. Sin eso, las rutas no se registran y contestan 404.
//
// Quién es lo dice el contexto que estampó la portería, nunca el cuerpo: `user:` es una persona; la raíz y
// cualquier otra cosa reciben 403 en todas las rutas.

const topeCuerpoEncargos = 128 << 10

// UsarEncargos prende la API de encargos con el Libro que devuelve `libro`. Se llama antes de Mount.
func (s *Server) UsarEncargos(libro func() *encargo.Libro) { s.libroEncargos = libro }

// quienEncargos saca a la persona del contexto. Si no es una persona con sesión, ya contestó 403.
func quienEncargos(w http.ResponseWriter, r *http.Request) (encargo.Actor, bool) {
	c := auth.CallerCtx(r.Context())
	if !strings.HasPrefix(c, "user:") {
		errorEncargos(w, http.StatusForbidden, "Los encargos son de las personas de la oficina: entrá con tu sesión.")
		return encargo.Actor{}, false
	}
	return encargo.Actor{ID: c, Persona: true, Titular: auth.TitularCtx(r.Context())}, true
}

func errorEncargos(w http.ResponseWriter, codigo int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(codigo)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// errorDeEncargoWeb traduce un error del Libro a (código, mensaje para la persona). Lo que no se reconoce no
// muestra su texto: puede traer contenido.
func errorDeEncargoWeb(err error) (int, string) {
	var tiene encargo.ErrYaTieneDueno
	var inval encargo.ErrInvalido
	switch {
	case errors.As(err, &tiene):
		return http.StatusConflict, fmt.Sprintf("Ya lo tiene %s desde el %s.", tiene.Dueno, tiene.Desde.Format("02/01/2006 15:04"))
	case errors.Is(err, encargo.ErrNoExiste):
		return http.StatusNotFound, "Ese encargo no existe."
	case errors.Is(err, encargo.ErrNoPuede):
		return http.StatusForbidden, "No podés hacer eso con este encargo."
	case errors.Is(err, encargo.ErrFinal):
		return http.StatusConflict, "Ese encargo ya terminó y no se reabre. Si hace falta más trabajo, creá uno nuevo."
	case errors.As(err, &inval):
		return http.StatusBadRequest, inval.Motivo
	}
	return http.StatusInternalServerError, "No se pudo completar. Probá de nuevo."
}

// mismoOrigenEncargos es la defensa contra pedidos de otro sitio con la sesión de la persona (CSRF), igual que la
// del hall: si el navegador dice que viene de otro sitio, o el Origin no es esta dirección, no pasa.
func mismoOrigenEncargos(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || u.Host != r.Host {
			return false
		}
	}
	return true
}

// accionIn son los campos que acepta una acción. Lo que sobre se rechaza.
type accionIn struct {
	Texto  string `json:"texto"`
	Motivo string `json:"motivo"`
	Para   string `json:"para"`
}

type crearIn struct {
	Titulo     string `json:"titulo"`
	Pedido     string `json:"pedido"`
	Para       string `json:"para"`
	Proyecto   string `json:"proyecto"`
	Padre      int    `json:"padre"`
	NecesitaOK bool   `json:"necesita_ok"`
}

// leerEncargos decodifica el cuerpo estricto y con tope. Un cuerpo vacío es un objeto vacío.
func leerEncargos(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, topeCuerpoEncargos)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		errorEncargos(w, http.StatusBadRequest, "El pedido no se entiende.")
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		errorEncargos(w, http.StatusBadRequest, "El pedido no se entiende.")
		return false
	}
	return true
}

type mensajeJSON struct {
	Autor  string    `json:"autor"`
	Texto  string    `json:"texto"`
	Cuando time.Time `json:"cuando"`
}

type eventoJSON struct {
	Tipo   string    `json:"tipo"`
	Quien  string    `json:"quien"`
	Texto  string    `json:"texto,omitempty"`
	Cuando time.Time `json:"cuando"`
}

type encargoJSON struct {
	ID         int              `json:"id"`
	Titulo     string           `json:"titulo"`
	Pedido     string           `json:"pedido,omitempty"`
	Proyecto   string           `json:"proyecto"`
	De         string           `json:"de"`
	Para       string           `json:"para"`
	Dueno      string           `json:"dueno"`
	DuenoDesde *time.Time       `json:"dueno_desde,omitempty"`
	Padre      int              `json:"padre"`
	Vueltas    int              `json:"vueltas"`
	Estado     string           `json:"estado"`
	Creado     time.Time        `json:"creado"`
	Novedad    time.Time        `json:"novedad"`
	Hilo       []mensajeJSON    `json:"hilo,omitempty"`
	Entrega    *encargo.Entrega `json:"entrega,omitempty"`
	Historia   []eventoJSON     `json:"historia,omitempty"`
}

// aJSON arma lo que ve la persona. En la lista (`entero` false) van sólo los datos de la fila.
func aJSON(e encargo.Encargo, entero bool) encargoJSON {
	o := encargoJSON{ID: e.ID, Titulo: e.Titulo, Proyecto: e.Proyecto, De: e.De, Para: e.Para, Dueno: e.Dueno,
		Padre: e.Padre, Vueltas: e.Vueltas, Estado: e.Estado, Creado: e.Creado, Novedad: e.Novedad}
	if !e.DuenoDesde.IsZero() {
		t := e.DuenoDesde
		o.DuenoDesde = &t
	}
	if entero {
		o.Pedido = e.Pedido
		o.Entrega = e.Entrega
		o.Hilo = make([]mensajeJSON, 0, len(e.Hilo))
		for _, m := range e.Hilo {
			o.Hilo = append(o.Hilo, mensajeJSON{Autor: m.Autor, Texto: m.Texto, Cuando: m.Cuando})
		}
		o.Historia = make([]eventoJSON, 0, len(e.Historia))
		for _, ev := range e.Historia {
			o.Historia = append(o.Historia, eventoJSON{Tipo: ev.Tipo, Quien: ev.Quien, Texto: ev.Texto, Cuando: ev.Cuando})
		}
	}
	return o
}

// handleEncargos atiende /api/encargos y /api/encargos/<id>[/<acción>].
func (s *Server) handleEncargos(w http.ResponseWriter, r *http.Request) {
	yo, ok := quienEncargos(w, r)
	if !ok {
		return
	}
	libro := s.libroEncargos()
	resto := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/encargos"), "/")

	if resto == "" {
		switch r.Method {
		case http.MethodGet:
			s.listarEncargos(w, r, libro, yo)
		case http.MethodPost:
			s.crearEncargo(w, r, libro, yo)
		default:
			w.Header().Set("Allow", "GET, POST")
			errorEncargos(w, http.StatusMethodNotAllowed, "Ese pedido no se admite acá.")
		}
		return
	}

	partes := strings.Split(resto, "/")
	id, err := strconv.Atoi(partes[0])
	if err != nil || id <= 0 || len(partes) > 2 {
		errorEncargos(w, http.StatusNotFound, "Ese encargo no existe.")
		return
	}
	if len(partes) == 1 {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			errorEncargos(w, http.StatusMethodNotAllowed, "Ese pedido no se admite acá.")
			return
		}
		e, err := libro.Ver(id)
		if err != nil {
			cod, msg := errorDeEncargoWeb(err)
			errorEncargos(w, cod, msg)
			return
		}
		writeJSON(w, aJSON(e, true))
		return
	}
	s.accionEncargo(w, r, libro, yo, id, partes[1])
}

var accionesDeEncargo = map[string]bool{
	"comentar": true, "aceptar": true, "devolver": true, "cancelar": true,
	"aprobar": true, "rechazar": true, "liberar": true, "reasignar": true,
}

// escrituraPermitida corre las defensas de todo pedido que cambia algo: método, mismo origen y JSON.
func escrituraPermitida(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		errorEncargos(w, http.StatusMethodNotAllowed, "Ese pedido no se admite acá.")
		return false
	}
	if !mismoOrigenEncargos(r) {
		errorEncargos(w, http.StatusForbidden, "El pedido viene de otro sitio.")
		return false
	}
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		errorEncargos(w, http.StatusUnsupportedMediaType, "El pedido tiene que ser JSON.")
		return false
	}
	return true
}

func (s *Server) accionEncargo(w http.ResponseWriter, r *http.Request, l *encargo.Libro, yo encargo.Actor, id int, accion string) {
	if !accionesDeEncargo[accion] {
		errorEncargos(w, http.StatusNotFound, "Esa acción no existe.")
		return
	}
	if !escrituraPermitida(w, r) {
		return
	}
	var in accionIn
	if !leerEncargos(w, r, &in) {
		return
	}
	var e encargo.Encargo
	var err error
	switch accion {
	case "comentar":
		e, err = l.Comentar(yo, id, in.Texto)
	case "aceptar":
		e, err = l.Aceptar(yo, id)
	case "devolver":
		e, err = l.Devolver(yo, id, in.Motivo)
	case "cancelar":
		e, err = l.Cancelar(yo, id, in.Motivo)
	case "aprobar":
		e, err = l.Aprobar(yo, id)
	case "rechazar":
		e, err = l.Rechazar(yo, id, in.Motivo)
	case "liberar":
		e, err = l.Liberar(yo, id)
	case "reasignar":
		e, err = l.Reasignar(yo, id, strings.TrimSpace(in.Para))
	}
	if err != nil {
		cod, msg := errorDeEncargoWeb(err)
		errorEncargos(w, cod, msg)
		return
	}
	writeJSON(w, aJSON(e, true))
}

func (s *Server) crearEncargo(w http.ResponseWriter, r *http.Request, l *encargo.Libro, yo encargo.Actor) {
	if !escrituraPermitida(w, r) {
		return
	}
	var in crearIn
	if !leerEncargos(w, r, &in) {
		return
	}
	para := strings.TrimSpace(in.Para)
	if para == "" {
		errorEncargos(w, http.StatusBadRequest, "Decí para quién es el encargo.")
		return
	}
	e, err := l.Crear(yo, encargo.NuevoEncargo{Titulo: in.Titulo, Pedido: in.Pedido, Para: para,
		Proyecto: in.Proyecto, Padre: in.Padre, NecesitaOK: in.NecesitaOK})
	if err != nil {
		cod, msg := errorDeEncargoWeb(err)
		errorEncargos(w, cod, msg)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(aJSON(e, true))
}

var estadosDeEncargo = []string{encargo.EsperaOK, encargo.Pedido, encargo.EnCurso, encargo.Entregado, encargo.Hecho, encargo.Cancelado}

func (s *Server) listarEncargos(w http.ResponseWriter, r *http.Request, l *encargo.Libro, yo encargo.Actor) {
	q := r.URL.Query()
	que := strings.TrimSpace(q.Get("que"))
	if que == "" {
		que = "todos"
	}
	switch que {
	case "todos", "mios", "abiertos", "para_mi":
	default:
		errorEncargos(w, http.StatusBadRequest, "El filtro «que» no se entiende.")
		return
	}
	estado := strings.TrimSpace(q.Get("estado"))
	if estado != "" {
		valido := false
		for _, e := range estadosDeEncargo {
			valido = valido || e == estado
		}
		if !valido {
			errorEncargos(w, http.StatusBadRequest, "Ese estado no existe.")
			return
		}
	}
	// Las cuentas salen del conjunto sin filtrar por estado, para que las fichas muestren totales.
	todos, err := l.Listar(encargo.Filtro{Para: yo, Que: que, Agente: strings.TrimSpace(q.Get("agente")), Texto: q.Get("texto")})
	if err != nil {
		errorEncargos(w, http.StatusInternalServerError, "No se pudo leer los encargos. Probá de nuevo.")
		return
	}
	cuentas := map[string]int{}
	for _, est := range estadosDeEncargo {
		cuentas[est] = 0
	}
	out := make([]encargoJSON, 0, len(todos))
	for _, e := range todos {
		cuentas[e.Estado]++
		if estado == "" || e.Estado == estado {
			out = append(out, aJSON(e, false))
		}
	}
	writeJSON(w, map[string]any{"encargos": out, "cuentas": cuentas})
}
