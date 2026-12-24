package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/edificio"
)

// hallAPI es /edificio/api: lo que el hall le pide a la portería. Autentica a quien llama (persona con sesión o raíz;
// una llave nunca), decide qué puede ver y hacer y recién entonces le habla al paquete edificio. Una persona no ve
// nada de una oficina donde no tiene papel: ahí contesta 404, como si no existiera.
type hallAPI struct {
	p        *porteria
	semaforo *semaforos
	tamanos  *tamanos
}

func nuevoHallAPI(p *porteria) *hallAPI {
	return &hallAPI{p: p, semaforo: nuevosSemaforos(), tamanos: &tamanos{vistos: map[string]tamanoVisto{}}}
}

// actor es quien llama: una persona (con su correo) o la raíz (COGO_MCP_TOKEN, sin correo).
type actor struct {
	correo string
	raiz   bool
	admin  bool
}

const (
	topeCuerpoHall   = 64 << 10
	topeAuditoria    = 1000
	maxAuditoriaHall = 5000
)

// --- respuestas ---

func hallJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func hallError(w http.ResponseWriter, code int, msg string) {
	hallJSON(w, code, map[string]string{"error": msg})
}

// erroresConocidos son los errores del paquete edificio que se le explican a la persona con su propio texto
// (castellano, sin rutas ni detalles). Cualquier otro es un error interno: va al log y la persona recibe un
// mensaje general.
var erroresConocidos = []struct {
	err  error
	code int
}{
	{edificio.ErrSinPermiso, http.StatusForbidden},
	{edificio.ErrNoExiste, http.StatusNotFound},
	{edificio.ErrLlaveNoExiste, http.StatusNotFound},
	{edificio.ErrVinculoNoExiste, http.StatusNotFound},
	{edificio.ErrNoEsMiembro, http.StatusNotFound},
	{edificio.ErrNoEsPersona, http.StatusNotFound},
	{edificio.ErrUltimaTitular, http.StatusConflict},
	{edificio.ErrAdminPorEntorno, http.StatusConflict},
	{edificio.ErrYaEsPersona, http.StatusConflict},
	{edificio.ErrYaEsMiembro, http.StatusConflict},
	{edificio.ErrYaInvitada, http.StatusConflict},
	{edificio.ErrPersonalNoSeCierra, http.StatusConflict},
	{edificio.ErrNombreEnUso, http.StatusConflict},
	{edificio.ErrVinculoYaExiste, http.StatusConflict},
	{edificio.ErrVinculoEstado, http.StatusConflict},
	{edificio.ErrCorreoInvalido, http.StatusBadRequest},
	{edificio.ErrPapelInvalido, http.StatusBadRequest},
	{edificio.ErrNombreVacio, http.StatusBadRequest},
	{edificio.ErrNombreLargo, http.StatusBadRequest},
	{edificio.ErrVenceInvalido, http.StatusBadRequest},
	{edificio.ErrAlcanceInvalido, http.StatusBadRequest},
	{edificio.ErrRolInvalido, http.StatusBadRequest},
	{edificio.ErrVinculoConsigoMisma, http.StatusBadRequest},
}

func hallFallo(w http.ResponseWriter, err error) {
	for _, c := range erroresConocidos {
		if errors.Is(err, c.err) {
			hallError(w, c.code, c.err.Error())
			return
		}
	}
	log.Printf("edificio: hall: %v", err)
	hallError(w, http.StatusInternalServerError, "No se pudo hacer eso. Probá de nuevo en un rato.")
}

func noEncontrado(w http.ResponseWriter) { hallError(w, http.StatusNotFound, "No existe.") }

func soloAdmin(w http.ResponseWriter, a actor) bool {
	if a.admin {
		return true
	}
	hallError(w, http.StatusForbidden, "Eso es sólo para quien administra el edificio.")
	return false
}

func noRaiz(w http.ResponseWriter, a actor) bool {
	if !a.raiz {
		return true
	}
	hallError(w, http.StatusForbidden, "La llave raíz no entra a las oficinas ni crea llaves.")
	return false
}

// --- entrada ---

// mismoOrigen es la defensa contra pedidos de otro sitio con la sesión de la persona (CSRF): si el navegador dice
// que el pedido viene de otro sitio, o el Origin no es esta misma dirección, no pasa. Sin ninguno de los dos
// (curl, un script con la raíz) no hay navegador de por medio y pasa.
func mismoOrigen(r *http.Request) bool {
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

func esJSON(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}

// leer decodifica el cuerpo JSON (con tope). Un cuerpo vacío es un objeto vacío.
func leer(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, topeCuerpoHall)
	err := json.NewDecoder(r.Body).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		hallError(w, http.StatusBadRequest, "El pedido no se entiende.")
		return false
	}
	return true
}

func metodoEs(w http.ResponseWriter, r *http.Request, permitidos ...string) bool {
	for _, m := range permitidos {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(permitidos, ", "))
	hallError(w, http.StatusMethodNotAllowed, "Ese pedido no se admite acá.")
	return false
}

// quien identifica a quien llama. Las llaves no entran nunca; sin sesión, 401.
func (h *hallAPI) quien(w http.ResponseWriter, r *http.Request) (actor, bool) {
	p := h.p
	if bearer := bearerDe(r); bearer != "" {
		if p.Raiz != "" && subtle.ConstantTimeCompare([]byte(bearer), []byte(p.Raiz)) == 1 {
			return actor{raiz: true, admin: true}, true
		}
		if _, esLlave := p.Edificio.VerificarLlave(bearer); esLlave {
			hallError(w, http.StatusForbidden, "Las llaves sólo entran por /mcp.")
			return actor{}, false
		}
		hallError(w, http.StatusUnauthorized, "Tenés que entrar.")
		return actor{}, false
	}
	correo, ok := p.personaVigente(r)
	if !ok {
		hallError(w, http.StatusUnauthorized, "Tenés que entrar.")
		return actor{}, false
	}
	return actor{correo: correo, admin: p.Edificio.EsAdmin(correo)}, true
}

// --- ruteo ---

func (h *hallAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	resto := strings.TrimPrefix(r.URL.Path, "/edificio/api")
	resto = strings.Trim(resto, "/")
	partes := []string{}
	if resto != "" {
		partes = strings.Split(resto, "/")
	}

	a, ok := h.quien(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if !mismoOrigen(r) {
			hallError(w, http.StatusForbidden, "El pedido no viene de esta página.")
			return
		}
		if !esJSON(r) {
			hallError(w, http.StatusUnsupportedMediaType, "El pedido tiene que ser JSON.")
			return
		}
	}

	switch {
	case len(partes) == 1 && partes[0] == "yo":
		if metodoEs(w, r, http.MethodGet) {
			h.yo(w, r, a)
		}
	case len(partes) == 1 && partes[0] == "herramientas":
		if metodoEs(w, r, http.MethodGet) {
			h.herramientas(w)
		}
	case len(partes) >= 1 && partes[0] == "oficinas":
		h.oficinas(w, r, a, partes[1:])
	case len(partes) == 3 && partes[0] == "llaves" && partes[2] == "revocar":
		if metodoEs(w, r, http.MethodPost) {
			h.revocar(w, a, partes[1])
		}
	case len(partes) == 3 && partes[0] == "vinculos" && (partes[2] == "responder" || partes[2] == "cortar"):
		if metodoEs(w, r, http.MethodPost) {
			h.vinculoDe(w, r, a, partes[1], partes[2])
		}
	case len(partes) >= 1 && partes[0] == "personas":
		h.personas(w, r, a, partes[1:])
	case len(partes) == 2 && partes[0] == "admin":
		if metodoEs(w, r, http.MethodGet) {
			h.admin(w, r, a, partes[1])
		}
	default:
		noEncontrado(w)
	}
}

// --- vistas ---

type personaVista struct {
	Correo string `json:"correo"`
	Nombre string `json:"nombre"`
}

type ofVista struct {
	ID              string         `json:"id"`
	Nombre          string         `json:"nombre"`
	Tipo            string         `json:"tipo"`
	Papel           string         `json:"papel,omitempty"`
	Titulares       []personaVista `json:"titulares"`
	NMiembros       int            `json:"n_miembros"`
	Prendida        bool           `json:"prendida"`
	ConProblemas    bool           `json:"con_problemas"`
	SiemprePrendida bool           `json:"siempre_prendida"`
	Creada          string         `json:"creada,omitempty"`
	UltimoUso       string         `json:"ultimo_uso,omitempty"`
	Semaforo        *semaforo      `json:"semaforo"`
}

type oficinaRef struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"`
}

// nombres arma correo -> nombre con las personas del edificio.
func (h *hallAPI) nombres() func(string) personaVista {
	m := map[string]string{}
	for _, p := range h.p.Edificio.Personas() {
		m[p.Correo] = p.Nombre
	}
	return func(c string) personaVista {
		n := m[c]
		if n == "" {
			n = c
			if i := strings.IndexByte(c, '@'); i > 0 {
				n = c[:i]
			}
		}
		return personaVista{Correo: c, Nombre: n}
	}
}

func (h *hallAPI) vista(o edificio.Oficina, papel edificio.Papel, quien func(string) personaVista, conSemaforo bool) ofVista {
	tit := []personaVista{}
	for _, m := range o.Miembros {
		if m.Papel == edificio.PapelTitular {
			tit = append(tit, quien(m.Correo))
		}
	}
	prendida, problemas := h.p.Encargado.Estado(o.ID)
	v := ofVista{ID: o.ID, Nombre: o.Nombre, Tipo: o.Tipo, Papel: string(papel), Titulares: tit, NMiembros: len(o.Miembros),
		Prendida: prendida, ConProblemas: problemas, SiemprePrendida: o.SiemprePrendida, Creada: o.Creada, UltimoUso: o.UltimoUso}
	if conSemaforo {
		v.Semaforo = h.semaforo.ultimo(o.ID)
	}
	return v
}

// refrescarSemaforos pide el semáforo de las oficinas prendidas que lo tienen viejo, todas a la vez y con un tope
// de tiempo corto. Lo que no contesta a tiempo se queda con el último que se vio.
func (h *hallAPI) refrescarSemaforos(ctx context.Context, ids []string) {
	ctx, cancel := context.WithTimeout(ctx, topeSemaforo)
	defer cancel()
	var wg sync.WaitGroup
	for _, id := range ids {
		if prendida, _ := h.p.Encargado.Estado(id); !prendida || !h.semaforo.debePedir(id) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.semaforo.pedir(ctx, h.p.Encargado, id)
		}()
	}
	wg.Wait()
}

func (h *hallAPI) yo(w http.ResponseWriter, r *http.Request, a actor) {
	ed := h.p.Edificio
	if a.raiz {
		hallJSON(w, http.StatusOK, map[string]any{"raiz": true, "admin": true, "correo": "", "nombre": "Llave raíz",
			"oficinas": []ofVista{}, "invitaciones": []any{}, "vinculos": []any{}, "cerradas": []any{}})
		return
	}
	quien := h.nombres()
	ofs := ed.OficinasDe(a.correo)
	ids := make([]string, 0, len(ofs))
	for _, o := range ofs {
		ids = append(ids, o.ID)
	}
	h.refrescarSemaforos(r.Context(), ids)

	oficinas := []ofVista{}
	pendientes := []map[string]any{}
	deRaiz := false
	for _, o := range ofs {
		papel, _ := ed.PapelEn(a.correo, o.ID)
		oficinas = append(oficinas, h.vista(o, papel, quien, true))
		if papel == edificio.PapelTitular {
			deRaiz = deRaiz || o.DeLaRaiz
			for _, v := range ed.VinculosDe(o.ID) {
				if v.Estado == edificio.VinculoPropuesto && v.B == o.ID {
					de, _ := ed.Oficina(v.A)
					pendientes = append(pendientes, map[string]any{"id": v.ID, "de": oficinaRef{ID: de.ID, Nombre: de.Nombre},
						"hacia": oficinaRef{ID: o.ID, Nombre: o.Nombre}, "propuesto_por": quien(v.PropuestoPor), "el": v.El})
				}
			}
		}
	}
	invitaciones := []map[string]any{}
	for _, o := range ed.Oficinas() {
		if o.CerradaEl != "" {
			continue
		}
		for _, inv := range o.Invitaciones {
			if inv.Correo == a.correo {
				invitaciones = append(invitaciones, map[string]any{"oficina": o.ID, "nombre": o.Nombre, "por": quien(inv.Por), "el": inv.El})
			}
		}
	}
	cerradas := []map[string]any{}
	for _, o := range ed.CerradasDe(a.correo) {
		cerradas = append(cerradas, map[string]any{"id": o.ID, "nombre": o.Nombre, "cerrada_el": o.CerradaEl, "se_borra_el": o.SeBorraEl()})
	}
	hallJSON(w, http.StatusOK, map[string]any{
		"correo": a.correo, "nombre": quien(a.correo).Nombre, "admin": a.admin, "raiz": false,
		"oficinas": oficinas, "invitaciones": invitaciones, "vinculos": pendientes, "cerradas": cerradas,
		// Diego sigue con la llave raíz entrando a su oficina: el hall se lo avisa (diseño 7.5).
		"aviso_raiz": deRaiz && h.p.Raiz != "",
	})
}

type herramientaVista struct {
	Nombre  string `json:"nombre"`
	Escribe bool   `json:"escribe"`
}

func (h *hallAPI) herramientas(w http.ResponseWriter) {
	out := []herramientaVista{}
	for _, n := range herramientasMCP() {
		out = append(out, herramientaVista{Nombre: n, Escribe: toolsDeEscritura[n] || toolsMixtas[n] != nil})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nombre < out[j].Nombre })
	hallJSON(w, http.StatusOK, map[string]any{"herramientas": out})
}

// --- oficinas ---

// deLaPersona busca la oficina abierta donde la persona tiene papel. Sin papel, 404 y false.
func (h *hallAPI) deLaPersona(w http.ResponseWriter, a actor, id string) (edificio.Oficina, edificio.Papel, bool) {
	if a.raiz {
		hallError(w, http.StatusForbidden, "La llave raíz no entra a las oficinas ni crea llaves.")
		return edificio.Oficina{}, "", false
	}
	papel, ok := h.p.Edificio.PapelEn(a.correo, id)
	if !ok {
		noEncontrado(w)
		return edificio.Oficina{}, "", false
	}
	o, ok := h.p.Edificio.Oficina(id)
	if !ok {
		noEncontrado(w)
		return edificio.Oficina{}, "", false
	}
	return o, papel, true
}

func (h *hallAPI) oficinas(w http.ResponseWriter, r *http.Request, a actor, partes []string) {
	switch len(partes) {
	case 0:
		if metodoEs(w, r, http.MethodPost) && noRaiz(w, a) {
			var b struct{ Nombre string }
			if !leer(w, r, &b) {
				return
			}
			o, err := h.p.Edificio.AbrirCompartida(a.correo, b.Nombre)
			if err != nil {
				hallFallo(w, err)
				return
			}
			hallJSON(w, http.StatusCreated, h.vista(o, edificio.PapelTitular, h.nombres(), true))
		}
	case 1:
		if !metodoEs(w, r, http.MethodGet, http.MethodPatch) {
			return
		}
		if r.Method == http.MethodGet {
			h.detalle(w, r, a, partes[0])
			return
		}
		if _, _, ok := h.deLaPersona(w, a, partes[0]); !ok {
			return
		}
		var b struct{ Nombre string }
		if !leer(w, r, &b) {
			return
		}
		if err := h.p.Edificio.Renombrar(a.correo, partes[0], b.Nombre); err != nil {
			hallFallo(w, err)
			return
		}
		o, _ := h.p.Edificio.Oficina(partes[0])
		hallJSON(w, http.StatusOK, h.vista(o, edificio.PapelTitular, h.nombres(), true))
	default:
		if len(partes) > 3 {
			noEncontrado(w)
			return
		}
		if len(partes) == 3 && partes[1] == "llaves" {
			h.cambiarLlave(w, r, a, partes[0], partes[2])
			return
		}
		h.accion(w, r, a, partes[0], partes[1], len(partes) == 3)
	}
}

func (h *hallAPI) detalle(w http.ResponseWriter, r *http.Request, a actor, id string) {
	o, papel, ok := h.deLaPersona(w, a, id)
	if !ok {
		return
	}
	h.refrescarSemaforos(r.Context(), []string{id})
	quien := h.nombres()
	v := h.vista(o, papel, quien, true)
	miembros := []map[string]any{}
	for _, m := range o.Miembros {
		p := quien(m.Correo)
		miembros = append(miembros, map[string]any{"correo": m.Correo, "nombre": p.Nombre, "papel": m.Papel, "desde": m.Desde})
	}
	titular := papel == edificio.PapelTitular
	invitaciones := []map[string]any{}
	if titular {
		for _, inv := range o.Invitaciones {
			invitaciones = append(invitaciones, map[string]any{"correo": inv.Correo, "nombre": quien(inv.Correo).Nombre, "por": quien(inv.Por), "el": inv.El})
		}
	}
	var cierre any
	if o.Cierre != nil {
		c := o.Cierre
		yoConfirme := false
		for _, x := range c.Confirmaron {
			yoConfirme = yoConfirme || x == a.correo
		}
		vence := ""
		if t, err := time.Parse(time.RFC3339, c.El); err == nil {
			vence = t.Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339)
		}
		cierre = map[string]any{"por": quien(c.Por), "confirmaron": c.Confirmaron, "el": c.El, "vence": vence, "yo_confirme": yoConfirme}
	}
	hallJSON(w, http.StatusOK, map[string]any{"oficina": v, "titular": titular, "miembros": miembros,
		"invitaciones": invitaciones, "cierre": cierre, "es_compartida": o.Tipo == edificio.TipoCompartida})
}

// accion es todo lo que cuelga de oficinas/<id>/<algo>.
func (h *hallAPI) accion(w http.ResponseWriter, r *http.Request, a actor, id, que string, sub bool) {
	ed := h.p.Edificio
	if sub { // oficinas/<id>/<algo>/<algo más>: no hay nada así
		noEncontrado(w)
		return
	}
	switch que {
	case "llaves":
		if !metodoEs(w, r, http.MethodGet, http.MethodPost) {
			return
		}
		h.llaves(w, r, a, id)
		return
	case "vinculos":
		if !metodoEs(w, r, http.MethodGet, http.MethodPost) {
			return
		}
		h.vinculos(w, r, a, id)
		return
	case "reabrir":
		if !metodoEs(w, r, http.MethodPost) || !noRaiz(w, a) {
			return
		}
		if err := ed.Reabrir(a.correo, id); err != nil {
			// Quien no era titular no se entera de que existe una cerrada.
			if errors.Is(err, edificio.ErrSinPermiso) {
				err = edificio.ErrNoExiste
			}
			hallFallo(w, err)
			return
		}
		hallJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "responder": // la invitada todavía no tiene papel: contesta quien tiene la invitación
		if !metodoEs(w, r, http.MethodPost) || !noRaiz(w, a) {
			return
		}
		var b struct {
			Acepta bool `json:"acepta"`
		}
		if !leer(w, r, &b) {
			return
		}
		if err := ed.ResponderInvitacion(a.correo, id, b.Acepta); err != nil {
			hallFallo(w, err)
			return
		}
		hallJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "siempre-prendida", "reintentar":
		if !metodoEs(w, r, http.MethodPost) {
			return
		}
		h.encendido(w, r, a, id, que)
		return
	}

	if !metodoEs(w, r, http.MethodPost) {
		return
	}
	if _, _, ok := h.deLaPersona(w, a, id); !ok {
		return
	}
	var b struct {
		Correo string `json:"correo"`
		Papel  string `json:"papel"`
	}
	switch que {
	case "invitar", "papel", "sacar":
		if !leer(w, r, &b) {
			return
		}
	case "irse", "cerrar":
	default:
		noEncontrado(w)
		return
	}
	var err error
	switch que {
	case "invitar":
		err = ed.Invitar(a.correo, id, b.Correo)
	case "papel":
		err = ed.CambiarPapel(a.correo, id, b.Correo, edificio.Papel(b.Papel))
	case "sacar":
		err = ed.SacarMiembro(a.correo, id, b.Correo)
	case "irse":
		err = ed.Irse(a.correo, id)
	case "cerrar":
		cerrada, e := ed.PedirCierre(a.correo, id)
		if e == nil {
			hallJSON(w, http.StatusOK, map[string]any{"ok": true, "cerrada": cerrada})
			return
		}
		err = e
	}
	if err != nil {
		hallFallo(w, err)
		return
	}
	hallJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// actuarComo devuelve el correo con el que se hace algo que el paquete reserva a una persona: el propio, o, si
// llama la raíz, el del primer administrador. El paquete deja su renglón firmado por esa persona; que fue la raíz
// se anota aparte, con anotarRaiz, y sólo cuando la acción salió bien.
func (h *hallAPI) actuarComo(a actor) string {
	if !a.raiz {
		return a.correo
	}
	admins := h.p.Edificio.Admins()
	if len(admins) == 0 {
		return ""
	}
	return admins[0]
}

// anotarRaiz deja en la auditoría, después de una acción lograda, que la hizo la llave raíz (y como quién).
func (h *hallAPI) anotarRaiz(a actor, como, que, oficina, sobre string) {
	if a.raiz {
		quien := "raíz"
		if como != "" {
			quien += " (como " + como + ")"
		}
		h.p.Edificio.Registrar(quien, "hall.raiz."+que, oficina, sobre)
	}
}

// encendido atiende «siempre prendida» y «volver a intentar»: los puede una titular, quien administra y la raíz.
func (h *hallAPI) encendido(w http.ResponseWriter, r *http.Request, a actor, id, que string) {
	ed := h.p.Edificio
	o, ok := ed.Oficina(id)
	if !ok || o.CerradaEl != "" {
		noEncontrado(w)
		return
	}
	papel, esDeLaOficina := ed.PapelEn(a.correo, id)
	if !a.admin && !(esDeLaOficina && papel == edificio.PapelTitular) {
		if esDeLaOficina {
			hallError(w, http.StatusForbidden, edificio.ErrSinPermiso.Error())
		} else {
			noEncontrado(w)
		}
		return
	}
	if que == "reintentar" {
		h.p.Encargado.Reintentar(id)
		h.anotarRaiz(a, "", "reintentar", id, "")
		hallJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	var b struct {
		Si bool `json:"si"`
	}
	if !leer(w, r, &b) {
		return
	}
	como := h.actuarComo(a)
	if err := ed.MarcarSiemprePrendida(como, id, b.Si); err != nil {
		hallFallo(w, err)
		return
	}
	h.anotarRaiz(a, como, "siempre-prendida", id, fmt.Sprint(b.Si))
	o, _ = ed.Oficina(id)
	h.p.Encargado.Actualizar(o)
	if b.Si {
		go h.prender(o)
	}
	hallJSON(w, http.StatusOK, map[string]any{"ok": true, "siempre_prendida": o.SiemprePrendida})
}

// prender la deja andando apenas se marca «siempre prendida»; si no puede, se prende con el próximo pedido.
func (h *hallAPI) prender(o edificio.Oficina) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _, soltar, err := h.p.Encargado.Usar(ctx, o)
	if err != nil {
		return
	}
	soltar()
}

// --- llaves ---

type llaveVista struct {
	ID            string   `json:"id"`
	Nombre        string   `json:"nombre"`
	Creador       string   `json:"creador"`
	Creada        string   `json:"creada"`
	UltimoUso     string   `json:"ultimo_uso,omitempty"`
	Vence         string   `json:"vence,omitempty"`
	SoloLectura   bool     `json:"solo_lectura"`
	Alcance       []string `json:"alcance"`
	RevocadaEl    string   `json:"revocada_el,omitempty"`
	RevocadaPor   string   `json:"revocada_por,omitempty"`
	PuedeRevocar  bool     `json:"puede_revocar"`
	CreadorNombre string   `json:"creador_nombre"`
	// Lo del agente (diseño 7.5): qué programa es, qué rol tiene y en qué anda.
	Programa          string `json:"programa"`
	ProgramaLegible   string `json:"programa_legible"`
	Rol               string `json:"rol"`
	Afuera            bool   `json:"afuera"`
	UltimaHerramienta string `json:"ultima_herramienta"`
	Estado            string `json:"estado"`
	Escribiendo       bool   `json:"escribiendo"`
}

// vistaLlave copia campo por campo: nunca sale el hash ni nada que no esté acá.
func vistaLlave(ed *edificio.Edificio, l edificio.Llave, quien func(string) personaVista, yo string, titular bool) llaveVista {
	al := l.Alcance
	if al == nil {
		al = []string{}
	}
	est := ed.EstadoDe(l, time.Now())
	l = ed.ActividadDe(l) // el último uso, el programa y la herramienta de memoria van por encima de lo del disco
	legible := ""
	if l.Programa != "" {
		legible = edificio.ProgramaLegible(l.Programa)
	}
	return llaveVista{ID: l.ID, Nombre: l.Nombre, Creador: l.Creador, Creada: l.Creada, UltimoUso: l.UltimoUso, Vence: l.Vence,
		SoloLectura: l.SoloLectura, Alcance: al, RevocadaEl: l.RevocadaEl, RevocadaPor: l.RevocadaPor,
		PuedeRevocar: l.RevocadaEl == "" && (titular || l.Creador == yo), CreadorNombre: quien(l.Creador).Nombre,
		Programa: l.Programa, ProgramaLegible: legible, Rol: l.Rol, Afuera: l.Afuera, UltimaHerramienta: l.UltimaHerramienta,
		Estado: est.Estado, Escribiendo: est.Escribiendo}
}

func (h *hallAPI) llaves(w http.ResponseWriter, r *http.Request, a actor, id string) {
	_, papel, ok := h.deLaPersona(w, a, id)
	if !ok {
		return
	}
	titular := papel == edificio.PapelTitular
	if r.Method == http.MethodPost {
		var b struct {
			Nombre      string   `json:"nombre"`
			Vence       string   `json:"vence"`
			SoloLectura bool     `json:"solo_lectura"`
			Alcance     []string `json:"alcance"`
			Rol         string   `json:"rol"`
			Afuera      *bool    `json:"afuera"`
		}
		if !leer(w, r, &b) {
			return
		}
		// Sin decir nada, la llave nace de afuera (y sin rol): lo de la casa se elige a propósito.
		afuera := b.Afuera == nil || *b.Afuera
		secreto, l, err := h.p.Edificio.CrearLlave(a.correo, id, b.Nombre, edificio.OpcionesLlave{Vence: b.Vence,
			SoloLectura: b.SoloLectura, Alcance: b.Alcance, Rol: b.Rol, Afuera: afuera})
		if err != nil {
			hallFallo(w, err)
			return
		}
		// El secreto sale acá y en ningún otro lado: ni en el log ni en la auditoría ni en las listas.
		hallJSON(w, http.StatusCreated, map[string]any{"secreto": secreto, "llave": vistaLlave(h.p.Edificio, l, h.nombres(), a.correo, titular)})
		return
	}
	quien := h.nombres()
	out := []llaveVista{}
	for _, l := range h.p.Edificio.LlavesDe(id) {
		if !titular && l.Creador != a.correo { // un miembro sólo ve las que creó él
			continue
		}
		out = append(out, vistaLlave(h.p.Edificio, l, quien, a.correo, titular))
	}
	hallJSON(w, http.StatusOK, map[string]any{"llaves": out, "todas": titular})
}

// cambiarLlave es PATCH oficinas/<id>/llaves/<llave>: el rol, de la casa o de afuera y el alcance. Sólo para
// titulares (lo hace cumplir edificio.CambiarLlave) y nunca para la llave raíz.
func (h *hallAPI) cambiarLlave(w http.ResponseWriter, r *http.Request, a actor, id, llaveID string) {
	if !metodoEs(w, r, http.MethodPatch) {
		return
	}
	_, papel, ok := h.deLaPersona(w, a, id)
	if !ok {
		return
	}
	var b struct {
		Rol     *string   `json:"rol"`
		Afuera  *bool     `json:"afuera"`
		Alcance *[]string `json:"alcance"`
	}
	if !leer(w, r, &b) {
		return
	}
	ed := h.p.Edificio
	if err := ed.CambiarLlave(a.correo, id, llaveID, edificio.CambioLlave{Rol: b.Rol, Afuera: b.Afuera, Alcance: b.Alcance}); err != nil {
		hallFallo(w, err)
		return
	}
	for _, l := range ed.LlavesDe(id) {
		if l.ID == llaveID {
			hallJSON(w, http.StatusOK, map[string]any{"llave": vistaLlave(ed, l, h.nombres(), a.correo, papel == edificio.PapelTitular)})
			return
		}
	}
	noEncontrado(w)
}

func (h *hallAPI) revocar(w http.ResponseWriter, a actor, llaveID string) {
	if !noRaiz(w, a) {
		return
	}
	// Se busca la llave sólo entre las oficinas de la persona: una llave de otra oficina «no existe».
	ed := h.p.Edificio
	hallada := false
	for _, o := range ed.OficinasDe(a.correo) {
		for _, l := range ed.LlavesDe(o.ID) {
			hallada = hallada || l.ID == llaveID
		}
	}
	if !hallada {
		noEncontrado(w)
		return
	}
	if err := ed.RevocarLlave(a.correo, llaveID); err != nil {
		hallFallo(w, err)
		return
	}
	hallJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- vínculos ---

func (h *hallAPI) refOficina(id string) oficinaRef {
	if o, ok := h.p.Edificio.Oficina(id); ok {
		return oficinaRef{ID: o.ID, Nombre: o.Nombre}
	}
	return oficinaRef{ID: id, Nombre: id}
}

func (h *hallAPI) vinculos(w http.ResponseWriter, r *http.Request, a actor, id string) {
	_, papel, ok := h.deLaPersona(w, a, id)
	if !ok {
		return
	}
	titular := papel == edificio.PapelTitular
	if r.Method == http.MethodPost {
		var b struct {
			Hacia string `json:"hacia"`
		}
		if !leer(w, r, &b) {
			return
		}
		v, err := h.p.Edificio.ProponerVinculo(a.correo, id, strings.TrimSpace(b.Hacia))
		if errors.Is(err, edificio.ErrNoExiste) {
			// Una oficina que no existe, una cerrada y una que no se puede nombrar dan la misma respuesta.
			hallError(w, http.StatusNotFound, "No encontramos una oficina con esa dirección.")
			return
		}
		if err != nil {
			hallFallo(w, err)
			return
		}
		hallJSON(w, http.StatusCreated, h.vistaVinculo(v, id, titular, h.nombres()))
		return
	}
	quien := h.nombres()
	out := []map[string]any{}
	for _, v := range h.p.Edificio.VinculosDe(id) {
		out = append(out, h.vistaVinculo(v, id, titular, quien))
	}
	hallJSON(w, http.StatusOK, map[string]any{"vinculos": out})
}

// vistaVinculo muestra el vínculo desde la oficina `desde`: la otra punta, y qué puede hacer su titular. Quien
// propuso (la punta A) ve el nombre de la otra oficina sólo si el vínculo llegó a estar activo alguna vez, aunque
// después se haya cortado; si no, ve la dirección que escribió. Así proponer y cortar no sirve para averiguar cómo
// se llama una oficina ajena. La punta B sí ve el nombre de A: A se dio a conocer al proponer.
func (h *hallAPI) vistaVinculo(v edificio.Vinculo, desde string, titular bool, quien func(string) personaVista) map[string]any {
	otra := v.A
	if v.A == desde {
		otra = v.B
	}
	vivo := v.Estado == edificio.VinculoPropuesto || v.Estado == edificio.VinculoActivo
	ref := h.refOficina(otra)
	if v.A == desde && !v.LlegoAActivo() {
		ref = oficinaRef{ID: otra, Nombre: otra}
	}
	return map[string]any{"id": v.ID, "otra": ref, "estado": v.Estado, "lo_propuse_yo_aca": v.A == desde,
		"propuesto_por": quien(v.PropuestoPor), "respondido_por": v.RespondidoPor, "el": v.El,
		"puede_responder": titular && v.Estado == edificio.VinculoPropuesto && v.B == desde,
		"puede_cortar":    titular && vivo}
}

func (h *hallAPI) vinculoDe(w http.ResponseWriter, r *http.Request, a actor, id, que string) {
	if !noRaiz(w, a) {
		return
	}
	var err error
	if que == "cortar" {
		err = h.p.Edificio.CortarVinculo(a.correo, id)
	} else {
		var b struct {
			Acepta bool `json:"acepta"`
		}
		if !leer(w, r, &b) {
			return
		}
		err = h.p.Edificio.ResponderVinculo(a.correo, id, b.Acepta)
	}
	if err != nil {
		hallFallo(w, err)
		return
	}
	hallJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- personas y administración ---

func (h *hallAPI) personas(w http.ResponseWriter, r *http.Request, a actor, partes []string) {
	if !soloAdmin(w, a) {
		return
	}
	ed := h.p.Edificio
	switch {
	case len(partes) == 0 && r.Method == http.MethodGet:
		visto := map[string]bool{}
		out := []map[string]any{}
		for _, p := range ed.Personas() {
			visto[p.Correo] = true
			out = append(out, map[string]any{"correo": p.Correo, "nombre": p.Nombre, "alta": p.Alta, "oficina": p.Oficina, "admin": ed.EsAdmin(p.Correo)})
		}
		for _, c := range ed.Admins() { // quien administra por COGO_ADMINS entra aunque no esté en la lista
			if !visto[c] {
				out = append(out, map[string]any{"correo": c, "nombre": h.nombres()(c).Nombre, "alta": "", "oficina": "", "admin": true})
			}
		}
		hallJSON(w, http.StatusOK, map[string]any{"personas": out})
	case len(partes) == 0 && r.Method == http.MethodPost:
		var b struct{ Correo, Nombre string }
		if !leer(w, r, &b) {
			return
		}
		como := h.actuarComo(a)
		p, err := ed.AgregarPersona(como, b.Correo, b.Nombre)
		if err != nil {
			hallFallo(w, err)
			return
		}
		h.anotarRaiz(a, como, "persona.agregar", "", p.Correo)
		hallJSON(w, http.StatusCreated, map[string]any{"correo": p.Correo, "nombre": p.Nombre, "alta": p.Alta, "oficina": p.Oficina})
	case len(partes) == 1 && r.Method == http.MethodDelete:
		correo := edificio.Normalizar(partes[0])
		como := h.actuarComo(a)
		if err := ed.SacarPersona(como, correo); err != nil {
			hallFallo(w, err)
			return
		}
		h.anotarRaiz(a, como, "persona.sacar", "", correo)
		hallJSON(w, http.StatusOK, map[string]any{"ok": true})
	case len(partes) == 0:
		metodoEs(w, r, http.MethodGet, http.MethodPost)
	case len(partes) == 1:
		metodoEs(w, r, http.MethodDelete)
	default:
		noEncontrado(w)
	}
}

func (h *hallAPI) admin(w http.ResponseWriter, r *http.Request, a actor, que string) {
	if !soloAdmin(w, a) {
		return
	}
	ed := h.p.Edificio
	quien := h.nombres()
	switch que {
	case "oficinas", "cerradas":
		cerradas := que == "cerradas"
		out := []map[string]any{}
		for _, o := range ed.Oficinas() {
			if (o.CerradaEl != "") != cerradas {
				continue
			}
			fila := map[string]any{"id": o.ID, "nombre": o.Nombre, "tipo": o.Tipo, "n_miembros": len(o.Miembros), "titulares": []personaVista{}}
			tit := []personaVista{}
			for _, m := range o.Miembros {
				if m.Papel == edificio.PapelTitular {
					tit = append(tit, quien(m.Correo))
				}
			}
			fila["titulares"] = tit
			if cerradas {
				fila["cerrada_el"], fila["se_borra_el"] = o.CerradaEl, o.SeBorraEl()
			} else {
				prendida, problemas := h.p.Encargado.Estado(o.ID)
				fila["prendida"], fila["con_problemas"], fila["siempre_prendida"] = prendida, problemas, o.SiemprePrendida
				fila["ultimo_uso"], fila["tamano_bytes"] = o.UltimoUso, h.tamanos.de(o.Carpeta)
			}
			out = append(out, fila)
		}
		hallJSON(w, http.StatusOK, map[string]any{"oficinas": out})
	case "vinculos":
		out := []map[string]any{}
		for _, v := range ed.Vinculos() {
			out = append(out, map[string]any{"id": v.ID, "a": h.refOficina(v.A), "b": h.refOficina(v.B), "estado": v.Estado,
				"propuesto_por": quien(v.PropuestoPor), "respondido_por": v.RespondidoPor, "el": v.El})
		}
		hallJSON(w, http.StatusOK, map[string]any{"vinculos": out})
	case "auditoria":
		max := topeAuditoria
		if n, err := strconv.Atoi(r.URL.Query().Get("max")); err == nil && n > 0 {
			max = min(n, maxAuditoriaHall)
		}
		rs, err := ed.Auditoria(max)
		if err != nil {
			hallFallo(w, err)
			return
		}
		hallJSON(w, http.StatusOK, map[string]any{"renglones": rs})
	default:
		noEncontrado(w)
	}
}

// --- tamaño en disco ---

type tamanoVisto struct {
	bytes int64
	el    time.Time
}

// tamanos recuerda cuánto pesa cada carpeta unos minutos: recorrerlas todas en cada pedido sería caro.
type tamanos struct {
	mu     sync.Mutex
	vistos map[string]tamanoVisto
}

const vigenciaTamano = 5 * time.Minute

func (t *tamanos) de(carpeta string) int64 {
	t.mu.Lock()
	v, ok := t.vistos[carpeta]
	t.mu.Unlock()
	if ok && time.Since(v.el) < vigenciaTamano {
		return v.bytes
	}
	var total int64
	_ = filepath.WalkDir(carpeta, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	t.mu.Lock()
	t.vistos[carpeta] = tamanoVisto{bytes: total, el: time.Now()}
	t.mu.Unlock()
	return total
}
