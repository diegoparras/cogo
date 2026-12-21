package main

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/edificio"
	"github.com/diegoparras/cogo/internal/edificio/hall"
	"github.com/diegoparras/cogo/internal/web"
)

// opcionesPorteria es lo que necesita la portería para armarse. Todo lo que toca el mundo (el login, el
// arranque de procesos) entra por acá, para probarla sin Lockatus y sin lanzar `cogo serve` de verdad.
type opcionesPorteria struct {
	Edificio  *edificio.Edificio
	Encargado *edificio.Encargado
	// Persona dice quién es la persona del pedido (la sesión de Lockatus), o false si no hay una vigente.
	Persona func(r *http.Request) (correo string, ok bool)
	// Raiz es COGO_MCP_TOKEN: la credencial de máquina de la oficina personal de Diego ("" = no hay).
	Raiz string
	// Auth atiende /auth/* (login, vuelta de Lockatus, salida). Puede ser nil.
	Auth http.Handler
}

// porteria autentica, rutea y le pasa cada pedido al proceso de la oficina que corresponde (diseño 7.6).
// Las oficinas no autentican nada: se fían del secreto que sólo ella conoce.
type porteria struct {
	opcionesPorteria
	porLlave  *ipLimiter
	porIP     *ipLimiter
	conocidas map[string]bool // las herramientas que existen: sólo esas nombres van a la auditoría
	hall      *hallAPI        // /edificio/api
	estaticos http.Handler    // el hall: /edificio/…
}

// topeCuerpoMCP es lo más grande que la portería acepta leer de un pedido MCP para ver qué herramienta llama.
const topeCuerpoMCP = 2 << 20

func nuevaPorteria(o opcionesPorteria) *porteria {
	conocidas := map[string]bool{}
	for _, n := range herramientasMCP() {
		conocidas[n] = true
	}
	p := &porteria{opcionesPorteria: o, porLlave: newIPLimiter(10, 40), porIP: newIPLimiter(20, 60), conocidas: conocidas,
		estaticos: hall.Servir(web.Compartidos())}
	p.hall = nuevoHallAPI(p)
	return p
}

// quien es la identidad con la que la portería presenta al que llama dentro de la oficina.
type quien struct {
	nombre      string // "root", "token:<nombre>" o "user:<correo>"
	soloLectura bool
	titular     bool
	rol         string // el rol de la llave; personas y raíz, vacío
	afuera      bool   // la llave es de un agente de afuera
}

func (p *porteria) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 1. Todo X-Cogo-* que manda el cliente se borra antes de agregar los de la portería: una oficina cree esos
	// encabezados, así que un cliente no puede traerlos hechos. Se compara sin mayúsculas porque un mapa armado a
	// mano puede traer claves sin forma canónica.
	for k := range r.Header {
		if len(k) >= 7 && strings.EqualFold(k[:7], "x-cogo-") {
			delete(r.Header, k)
		}
	}
	if !caminoSano(r) {
		http.NotFound(w, r)
		return
	}
	path := r.URL.Path

	// 2. /healthz
	if path == "/healthz" {
		_, _ = w.Write([]byte("ok"))
		return
	}
	// 3. /auth/*
	if strings.HasPrefix(path, "/auth/") {
		if p.Auth == nil {
			http.NotFound(w, r)
			return
		}
		p.Auth.ServeHTTP(w, r)
		return
	}

	id, resto, tieneO := dividirOficina(path)
	if strings.HasPrefix(path, "/o/") && !tieneO {
		http.NotFound(w, r) // un id con trampa: ni se mira el disco
		return
	}
	esMCP := resto == "/mcp"
	esAPI := strings.HasPrefix(resto, "/api/")
	esHall := path == "/edificio/api" || strings.HasPrefix(path, "/edificio/api/")

	if (esMCP || esAPI || esHall) && !p.porIP.allow(clientIP(r), time.Now()) {
		if esHall {
			hallError(w, http.StatusTooManyRequests, "Hiciste muchos pedidos seguidos. Esperá un minuto y probá de nuevo.")
			return
		}
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	bearer := bearerDe(r)
	raiz := bearer != "" && p.Raiz != "" && subtle.ConstantTimeCompare([]byte(bearer), []byte(p.Raiz)) == 1
	var llave edificio.Llave
	esLlave := false
	if bearer != "" && !raiz {
		llave, esLlave = p.Edificio.VerificarLlave(bearer)
	}

	switch {
	// 4. /mcp y /o/<id>/mcp con Bearer.
	case esMCP && bearer != "":
		switch {
		case raiz:
			p.aLaRaiz(w, r, id, tieneO, resto)
		case esLlave:
			p.deUnaLlave(w, r, llave, id, tieneO, resto)
		default:
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}

	case esMCP && !tieneO:
		http.Error(w, "unauthorized", http.StatusUnauthorized)

	// 5. /api/* sin /o/: sólo la raíz, a la oficina de la raíz, como titular.
	case !tieneO && strings.HasPrefix(path, "/api/"):
		switch {
		case raiz:
			p.aLaRaiz(w, r, "", false, path)
		case esLlave:
			http.Error(w, "las llaves sólo entran por /mcp", http.StatusForbidden)
		default:
			if _, ok := p.personaVigente(r); ok {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}

	// 6. /o/<id>/... con sesión de persona.
	case tieneO:
		switch {
		case esLlave:
			http.Error(w, "las llaves sólo entran por /mcp", http.StatusForbidden)
		case raiz:
			p.aLaRaiz(w, r, id, true, resto)
		default:
			correo, ok := p.personaVigente(r)
			if !ok {
				if p.esNavegacionSinSesion(r, resto, bearer) {
					paginaDeEntrada(w, r)
					return
				}
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			papel, tiene := p.Edificio.PapelEn(correo, id)
			if !tiene {
				http.NotFound(w, r) // no tiene papel ahí: la oficina ni existe para esta persona
				return
			}
			if resto == "" { // /o/<id> sin la barra final: el <base> de la página la necesita
				destino := "/o/" + id + "/"
				if r.URL.RawQuery != "" {
					destino += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, destino, http.StatusPermanentRedirect)
				return
			}
			o, ok := p.Edificio.Oficina(id)
			if !ok {
				http.NotFound(w, r)
				return
			}
			// La oficina no puede comparar el Origin con su Host (la portería lo reescribe al proxear), así que la
			// defensa contra pedidos de otro sitio (CSRF) de lo que cambia algo va acá, igual que en el hall.
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && !mismoOrigen(r) {
				hallError(w, http.StatusForbidden, "El pedido no viene de esta página.")
				return
			}
			p.pasar(w, r, o, "/o/"+id, resto, quien{nombre: "user:" + correo, titular: papel == edificio.PapelTitular}, nil)
		}

	// 7. /edificio/api/...: la API del hall (persona con sesión, o la raíz para lo de quien administra).
	case esHall:
		p.hall.ServeHTTP(w, r)

	// 8. El hall: la pantalla y sus archivos. Son públicos (no dicen nada); lo que muestran lo pide a la API.
	case path == "/edificio":
		http.Redirect(w, r, "/edificio/", http.StatusMovedPermanently)
	case strings.HasPrefix(path, "/edificio/"):
		p.estaticos.ServeHTTP(w, r)

	// 9. La entrada: al volver de Lockatus se cae en «/», que es el hall.
	case path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		http.Redirect(w, r, "/edificio/", http.StatusFound)

	default:
		http.NotFound(w, r)
	}
}

// personaVigente identifica a la persona del pedido y comprueba que siga en la lista del edificio: quien se
// saca de la lista deja de entrar en el pedido siguiente, aunque su sesión no haya vencido.
func (p *porteria) personaVigente(r *http.Request) (string, bool) {
	if p.Persona == nil {
		return "", false
	}
	correo, ok := p.Persona(r)
	if !ok {
		return "", false
	}
	correo = edificio.Normalizar(correo)
	if !p.Edificio.EsPersona(correo) {
		return "", false
	}
	return correo, true
}

// aLaRaiz pasa un pedido de la raíz (COGO_MCP_TOKEN) a la oficina de la raíz, como titular. Si el camino trae un
// /o/<id>, tiene que ser el de esa oficina.
func (p *porteria) aLaRaiz(w http.ResponseWriter, r *http.Request, id string, tieneO bool, resto string) {
	var o edificio.Oficina
	hallada := false
	for _, x := range p.Edificio.Oficinas() {
		if x.DeLaRaiz && x.CerradaEl == "" {
			o, hallada = x, true
		}
	}
	if !hallada {
		http.Error(w, "El edificio todavía no tiene la oficina de la raíz.", http.StatusNotFound)
		return
	}
	if tieneO && id != o.ID {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var cuerpo []byte
	if resto == "/mcp" && r.Method == http.MethodPost {
		var ok bool
		if cuerpo, ok = leerCuerpoMCP(w, r); !ok {
			return
		}
	}
	p.pasar(w, r, o, "/o/"+o.ID, resto, quien{nombre: "root", titular: true}, cuerpo)
}

// deUnaLlave pasa un pedido MCP de una llave a su oficina, después de mirar el límite y el alcance.
func (p *porteria) deUnaLlave(w http.ResponseWriter, r *http.Request, l edificio.Llave, id string, tieneO bool, resto string) {
	if tieneO && id != l.Oficina {
		http.Error(w, "esta llave es de otra oficina", http.StatusForbidden)
		return
	}
	if !p.porLlave.allow(l.ID, time.Now()) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	var cuerpo []byte
	var metodo, tool, cliente string
	if r.Method == http.MethodPost {
		var ok bool
		if cuerpo, ok = leerCuerpoMCP(w, r); !ok {
			return
		}
		// Se lee como lo lee la oficina; lo que no se entiende igual no pasa (falla cerrado).
		var err error
		metodo, tool, err = mcpMensaje(cuerpo)
		if err != nil {
			http.Error(w, "pedido MCP no válido", http.StatusBadRequest)
			return
		}
		if metodo == "tools/call" && !l.Permite(tool) {
			if !p.conocidas[tool] {
				tool = "desconocida" // lo que escribe el cliente no va a la auditoría
			}
			p.Edificio.Registrar("token:"+l.Nombre, "llave.herramienta-rechazada", l.Oficina, tool)
			http.Error(w, "esta llave no puede usar esa herramienta", http.StatusForbidden)
			return
		}
		cliente = mcpCliente(cuerpo)
	}
	p.anotarUso(r, l, metodo, tool, cliente)
	o, ok := p.Edificio.Oficina(l.Oficina)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// titular nunca: una llave no administra, ni siquiera en su oficina.
	p.pasar(w, r, o, "/o/"+o.ID, resto, quien{nombre: "token:" + l.Nombre, soloLectura: l.SoloLectura, rol: l.Rol, afuera: l.Afuera}, cuerpo)
}

// anotarUso deja en memoria la hora del pedido de la llave y, si hace falta, el programa y la herramienta. Un
// pedido de un cliente propio de COGO (el hook, el puente de Claude Desktop) sólo marca la hora. El programa sale
// del clientInfo del initialize; si no vino, del User-Agent, y éste sólo cuando todavía no se conoce uno.
func (p *porteria) anotarUso(r *http.Request, l edificio.Llave, metodo, tool, cliente string) {
	ua := r.Header.Get("User-Agent")
	if edificio.EsClienteDeCogo(cliente) || edificio.EsClienteDeCogo(ua) {
		p.Edificio.AnotarUso(l.ID, "", "")
		return
	}
	programa := cliente
	if programa == "" && p.Edificio.ActividadDe(l).Programa == "" {
		programa = ua
	}
	herramienta := ""
	if metodo == "tools/call" && p.conocidas[tool] {
		herramienta = tool
	}
	p.Edificio.AnotarUso(l.ID, programa, herramienta)
}

// pasar prende la oficina si hace falta y le pasa el pedido con la identidad que la portería decidió. El
// pedido cuenta como trabajo en curso hasta que termina, también si el proxy falla.
func (p *porteria) pasar(w http.ResponseWriter, r *http.Request, o edificio.Oficina, base, resto string, q quien, cuerpo []byte) {
	direccion, secreto, soltar, err := p.Encargado.Usar(r.Context(), o)
	if err != nil {
		switch {
		case errors.Is(err, edificio.ErrLleno):
			w.Header().Set("Retry-After", "5")
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case errors.Is(err, edificio.ErrConProblemas), errors.Is(err, edificio.ErrEdificioCerrado):
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case r.Context().Err() != nil:
			// el que llamó se fue: no hay a quién contestarle
		default:
			// El detalle (rutas, errores de exec) va al log, no al cliente.
			log.Printf("edificio: no se pudo prender la oficina %s: %v", o.ID, err)
			http.Error(w, "La oficina no pudo prender. Probá de nuevo en un rato.", http.StatusServiceUnavailable)
		}
		return
	}
	defer soltar()
	p.Edificio.TocarUso(o.ID)

	if cuerpo != nil {
		r.Body = io.NopCloser(bytes.NewReader(cuerpo))
		r.ContentLength = int64(len(cuerpo))
	}
	if resto == "" {
		resto = "/"
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "http", Host: direccion, Path: resto, RawQuery: pr.Out.URL.RawQuery}
			pr.Out.Host = direccion
			pr.Out.Trailer = nil // un trailer X-Cogo-* llegaría a la oficina como si fuera de la portería
			h := pr.Out.Header
			h.Del("Authorization")
			h.Del("Cookie")
			h.Set(auth.HdrSecreto, secreto)
			h.Set(auth.HdrQuien, q.nombre)
			h.Set(auth.HdrSoloLectura, boolTexto(q.soloLectura))
			h.Set(auth.HdrTitular, boolTexto(q.titular))
			h.Set(auth.HdrBase, base)
			h.Set(auth.HdrRol, q.rol)
			h.Set(auth.HdrAfuera, boolTexto(q.afuera))
			// La IP del cliente, la misma que usa la portería para sus límites. Rewrite ya sacó el X-Forwarded-For
			// que mandó el cliente; la oficina confía en éste porque la portería es su proxy declarado.
			h.Set("X-Forwarded-For", clientIP(r))
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie") // una oficina no puede pisar la cookie del edificio
			return nil
		},
		FlushInterval: -1, // el streaming de MCP no puede quedar retenido
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "La oficina no contestó.", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

func boolTexto(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// leerCuerpoMCP lee el cuerpo de un pedido MCP con tope, para ver qué herramienta llama; la oficina lo recibe
// entero después. Un cuerpo que pasa el tope se rechaza: pasarlo cortado dejaría ver una cosa y ejecutar otra.
func leerCuerpoMCP(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	b, err := io.ReadAll(io.LimitReader(r.Body, topeCuerpoMCP+1))
	_ = r.Body.Close()
	if err != nil {
		http.Error(w, "no se pudo leer el pedido", http.StatusBadRequest)
		return nil, false
	}
	if len(b) > topeCuerpoMCP {
		http.Error(w, "el pedido es demasiado grande", http.StatusRequestEntityTooLarge)
		return nil, false
	}
	if b == nil {
		b = []byte{}
	}
	return b, true
}

func bearerDe(r *http.Request) string {
	const pref = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, pref) {
		return ""
	}
	return strings.TrimSpace(h[len(pref):])
}

// dividirOficina separa /o/<id>/<resto>. Devuelve tieneO falso si el camino no empieza con /o/ o si el id no es
// un id de oficina válido (mayúsculas, puntos, vacío: todo eso se rechaza antes de tocar nada).
func dividirOficina(path string) (id, resto string, tieneO bool) {
	if !strings.HasPrefix(path, "/o/") {
		return "", path, false
	}
	tras := path[len("/o/"):]
	id = tras
	if i := strings.IndexByte(tras, '/'); i >= 0 {
		id, resto = tras[:i], tras[i:]
	}
	if !edificio.IDValido(id) {
		return "", "", false
	}
	return id, resto, true
}

// caminoSano rechaza los caminos con trampa: segmentos . o .., barras o contrabarras escondidas en un
// %2f / %5c, y bytes de control. Ninguno de esos tiene un uso legítimo acá.
func caminoSano(r *http.Request) bool {
	raw := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(raw, "%2f") || strings.Contains(raw, "%5c") || strings.Contains(r.URL.Path, "\\") {
		return false
	}
	for _, c := range r.URL.Path {
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	for _, seg := range strings.Split(r.URL.Path, "/") {
		if seg == ".." || seg == "." {
			return false
		}
	}
	return true
}

// esNavegacionSinSesion dice si el pedido es una persona abriendo la pantalla de una oficina (un enlace de un aviso)
// en un navegador sin sesión: un GET que pide HTML, a la raíz de la oficina, sin credencial de máquina y habiendo
// por dónde entrar. A eso se le da la página de entrada; todo lo demás (la API, el MCP, curl) sigue con su 401 pelado.
func (p *porteria) esNavegacionSinSesion(r *http.Request, resto, bearer string) bool {
	return p.Auth != nil && r.Method == http.MethodGet && bearer == "" && (resto == "" || resto == "/") &&
		strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
}

// paginaDeEntrada recuerda a dónde iba la persona y la manda a entrar. El fragmento (#encargos?id=7) no viaja al
// servidor, así que lo guarda el navegador (sessionStorage, que sobrevive a la ida y vuelta por Lockatus en la misma
// pestaña) y el visor lo repone al volver; la ruta sí la lleva el login, que la valida antes de usarla.
func paginaDeEntrada(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`<!doctype html><html lang="es"><head><meta charset="utf-8"><title>Entrá para seguir</title></head><body>
<p>Tenés que entrar para ver esto. <a id="e" href="/auth/login">Entrar</a></p>
<script>
try { sessionStorage.setItem("cogo.volver", location.pathname + location.hash); } catch (e) {}
location.replace("/auth/login?volver=" + encodeURIComponent(location.pathname + location.search));
</script></body></html>`))
}
