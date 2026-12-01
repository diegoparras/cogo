// Package oauth es el login estándar de MCP (especificación 2026-07-28) dentro
// de COGO: el servidor de autorización y los metadatos del recurso protegido.
//
// # POR QUÉ
//
// Las apps de chat (ChatGPT, Claude, Grok en la web) no mandan una cabecera
// con una llave: se conectan con OAuth 2.1. Sin esto, COGO solo atendía a las
// herramientas de código. Y el login no es solo una puerta: es el momento en
// que la persona decide qué IA entra y qué ve. Por eso el consentimiento es de
// COGO: "¿Dejás que ChatGPT use COGO? Va a ver 5 herramientas". Lo aprobado es
// un Token más del almacén, con su perfil, revocable y auditado.
//
// # QUÉ PARTE DEL ESTÁNDAR, Y POR QUÉ ESA
//
// La mínima y más segura:
//   - Código de autorización con PKCE S256 y nada más: sin implícito, sin
//     contraseñas, sin clientes con secreto (token_endpoint_auth_method none).
//   - Clientes por CIMD: el client_id es una URL https que describe al cliente;
//     COGO la lee (con protección contra SSRF) y exige que el redirect_uri
//     esté en ese documento. El registro dinámico (RFC 7591) quedó obsoleto en
//     2026-07-28 y no se ofrece.
//   - Audiencia atada (RFC 8707): la llave sirve solo para este /mcp.
//   - `iss` en la respuesta de autorización (RFC 9207).
//   - Llave de acceso de una hora y de renovación rotada (ver internal/tokens).
//   - Consentimiento solo de una persona: la raíz o una sesión, nunca un token
//     emitido, que es la credencial de un agente.
package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/tokens"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// Scope es el único alcance que COGO ofrece: qué herramientas ve la conexión
// lo decide el perfil que la persona elige al aprobar, no el cliente.
const Scope = "cogo"

// ScopeHerramientas es el alcance de la puerta a las herramientas. Viaja en el
// 401 de /herramientas/mcp: si una app no manda el resource (RFC 8707), el
// alcance que pide alcanza para saber para qué es la llave.
const ScopeHerramientas = "cogo.herramientas"

const (
	vidaPedido = 10 * time.Minute // cuánto espera un consentimiento
	vidaCodigo = time.Minute      // cuánto vale un código de autorización
)

// Config dice dónde vive COGO y con qué decide.
type Config struct {
	// Issuer es la dirección pública de COGO, sin barra final
	// (p. ej. https://cogo.ejemplo.com). Https salvo en loopback.
	Issuer string
	Store  *tokens.Store
	Hoy    func() string
	// EsPersona dice si quien llama puede aprobar: la raíz o una sesión de
	// persona. Ver auth.EsAdmin.
	EsPersona func(*http.Request) bool
	// Perfiles válidos y el que se propone por defecto.
	Perfiles      []string
	PerfilPropone string
	// LectorCIMD lee el documento de un cliente. nil = el de producción, con
	// protección contra SSRF.
	LectorCIMD func(clientID string) (*Cliente, error)
	Now        func() time.Time
	// Herramientas enciende el segundo recurso: /herramientas/mcp, la puerta
	// al portero de herramientas (Fase 5). Una llave es para UNO de los dos
	// recursos: la de la memoria no abre las herramientas, ni al revés.
	Herramientas bool
}

// Server es el servidor de autorización.
type Server struct {
	c       Config
	mu      sync.Mutex
	pedidos map[string]*pedido // id → consentimiento pendiente
	codigos map[string]*codigo // hash(código) → código emitido
}

type pedido struct {
	recurso     string
	cliente     *Cliente
	redirectURI string
	challenge   string
	state       string
	vence       time.Time
}

type codigo struct {
	recurso     string
	clientID    string
	redirectURI string
	challenge   string
	perfil      string
	etiqueta    string
	vence       time.Time
}

// New arma el servidor.
func New(c Config) *Server {
	c.Issuer = strings.TrimRight(c.Issuer, "/")
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.LectorCIMD == nil {
		c.LectorCIMD = LectorCIMD(false)
	}
	return &Server{c: c, pedidos: map[string]*pedido{}, codigos: map[string]*codigo{}}
}

// Resource es la URI canónica del /mcp: la audiencia de cada llave.
func (s *Server) Resource() string { return s.c.Issuer + "/mcp" }

// MetadatosRecurso es la URL de los metadatos del recurso protegido, la que va
// en el WWW-Authenticate de un 401.
func (s *Server) MetadatosRecurso() string {
	return s.c.Issuer + "/.well-known/oauth-protected-resource/mcp"
}

// Desafio es el WWW-Authenticate que un 401 del /mcp tiene que llevar.
func (s *Server) Desafio() string {
	return fmt.Sprintf(`Bearer resource_metadata="%s", scope="%s"`, s.MetadatosRecurso(), Scope)
}

// RecursoHerramientas es la URI canónica de la puerta a las herramientas, o ""
// si está apagada.
func (s *Server) RecursoHerramientas() string {
	if !s.c.Herramientas {
		return ""
	}
	return s.c.Issuer + "/herramientas/mcp"
}

// DesafioHerramientas es el WWW-Authenticate de un 401 de /herramientas/mcp.
func (s *Server) DesafioHerramientas() string {
	if !s.c.Herramientas {
		return ""
	}
	return fmt.Sprintf(`Bearer resource_metadata="%s", scope="%s"`, s.c.Issuer+"/.well-known/oauth-protected-resource/herramientas/mcp", ScopeHerramientas)
}

func (s *Server) alcances() []string {
	if s.c.Herramientas {
		return []string{Scope, ScopeHerramientas}
	}
	return []string{Scope}
}

// recursoYAlcance resuelve para qué es la llave con lo que mandó la app. Manda
// el resource (RFC 8707); si no vino, decide el alcance. Un alcance que no
// existe es un error, y sin resource no se puede pedir las dos cosas a la vez.
func (s *Server) recursoYAlcance(resource, scope string) (string, string) {
	herr, memoria := false, false
	for _, x := range strings.Fields(scope) {
		switch {
		case x == ScopeHerramientas && s.c.Herramientas:
			herr = true
		case x == Scope:
			memoria = true
		case x == "offline_access":
		default:
			return "", "invalid_scope"
		}
	}
	if resource == "" {
		switch {
		case herr && memoria:
			return "", "invalid_scope" // una llave es para una sola cosa
		case herr:
			return s.RecursoHerramientas(), ""
		}
	}
	rec, ok := s.recurso(resource)
	if !ok {
		return "", "invalid_target"
	}
	return rec, ""
}

// recurso resuelve el resource que pidió el cliente. Sin resource, es la
// memoria (lo que había antes de las herramientas).
func (s *Server) recurso(pedido string) (string, bool) {
	switch {
	case pedido == "", canonica(pedido) == canonica(s.Resource()):
		return s.Resource(), true
	case s.c.Herramientas && canonica(pedido) == canonica(s.RecursoHerramientas()):
		return s.RecursoHerramientas(), true
	}
	return "", false
}

// Mount registra los metadatos, la autorización y el token. La aprobación va
// en /api/oauth/aprobar, detrás del gate de auth (necesita saber quién llama).
func (s *Server) Mount(mux *http.ServeMux) {
	prm := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               s.Resource(),
		AuthorizationServers:   []string{s.c.Issuer},
		ScopesSupported:        []string{Scope},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "COGO",
	})
	mux.Handle("/.well-known/oauth-protected-resource", prm)
	mux.Handle("/.well-known/oauth-protected-resource/mcp", prm)
	if s.c.Herramientas {
		mux.Handle("/.well-known/oauth-protected-resource/herramientas/mcp", auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			Resource:               s.RecursoHerramientas(),
			AuthorizationServers:   []string{s.c.Issuer},
			ScopesSupported:        []string{ScopeHerramientas},
			BearerMethodsSupported: []string{"header"},
			ResourceName:           "COGO · herramientas",
		}))
	}
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.metadatosServidor)
	mux.HandleFunc("/oauth/authorize", s.autorizar)
	mux.HandleFunc("/oauth/token", s.token)
	mux.HandleFunc("/api/oauth/aprobar", s.aprobar)
}

// metadatosServidor: RFC 8414, con lo que la especificación 2026-07-28 exige o
// recomienda anunciar.
func (s *Server) metadatosServidor(w http.ResponseWriter, r *http.Request) {
	cors(w)
	if r.Method == http.MethodOptions {
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         s.c.Issuer,
		"authorization_endpoint":                         s.c.Issuer + "/oauth/authorize",
		"token_endpoint":                                 s.c.Issuer + "/oauth/token",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"scopes_supported":                               s.alcances(),
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// autorizar recibe al cliente, lo valida y muestra el consentimiento. Mientras
// el client_id y el redirect_uri no estén validados, un error se muestra acá y
// no se redirige: redirigir a una dirección no validada es un redirect abierto.
func (s *Server) autorizar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	clientID, redirectURI := q.Get("client_id"), q.Get("redirect_uri")
	cli, err := s.c.LectorCIMD(clientID)
	if err != nil {
		paginaError(w, "No reconozco esta aplicación", err.Error())
		return
	}
	if !cli.PermiteRedirect(redirectURI) {
		paginaError(w, "Dirección de vuelta no permitida", "La aplicación pidió volver a una dirección que no figura en su descripción.")
		return
	}
	// Desde acá, los errores vuelven al cliente.
	state := q.Get("state")
	volver := func(code, desc string) {
		s.redirigir(w, r, redirectURI, url.Values{"error": {code}, "error_description": {desc}, "state": {state}})
	}
	if q.Get("response_type") != "code" {
		volver("unsupported_response_type", "solo response_type=code")
		return
	}
	if q.Get("code_challenge_method") != "S256" || !pkceValido(q.Get("code_challenge")) {
		volver("invalid_request", "PKCE con S256 es obligatorio")
		return
	}
	recurso, problema := s.recursoYAlcance(q.Get("resource"), q.Get("scope"))
	switch problema {
	case "invalid_target":
		volver("invalid_target", "esta llave sería para otro servidor")
		return
	case "invalid_scope":
		volver("invalid_scope", "los alcances son "+strings.Join(s.alcances(), " o "))
		return
	}
	id := aleatorio()
	s.mu.Lock()
	s.limpiar()
	s.pedidos[id] = &pedido{recurso: recurso, cliente: cli, redirectURI: redirectURI, challenge: q.Get("code_challenge"), state: state, vence: s.c.Now().Add(vidaPedido)}
	s.mu.Unlock()
	paginaConsentimiento(w, datosConsentimiento{
		Pedido: id, Cliente: cli.Nombre, ClienteHost: host(cli.ID), VueltaHost: host(redirectURI),
		Perfiles: s.c.Perfiles, Propone: s.c.PerfilPropone,
		Herramientas: recurso == s.RecursoHerramientas() && recurso != "",
	})
}

// aprobar: la persona decide. Solo la raíz o una sesión de persona.
func (s *Server) aprobar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if s.c.EsPersona == nil || !s.c.EsPersona(r) {
		escribirJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "aprobar es de una persona: entrá con la llave raíz o con tu sesión"})
		return
	}
	var in struct {
		Pedido  string `json:"pedido"`
		Permite bool   `json:"permite"`
		Perfil  string `json:"perfil"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pedido ilegible"})
		return
	}
	s.mu.Lock()
	p, ok := s.pedidos[in.Pedido]
	delete(s.pedidos, in.Pedido) // un consentimiento se responde una vez
	s.mu.Unlock()
	if !ok || s.c.Now().After(p.vence) {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "el pedido venció: volvé a conectar desde la aplicación"})
		return
	}
	if !in.Permite {
		escribirJSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": s.urlVuelta(p.redirectURI, url.Values{"error": {"access_denied"}, "error_description": {"la persona no lo permitió"}, "state": {p.state}})})
		return
	}
	// Una llave de herramientas no abre la memoria: el perfil de tools no
	// aplica y se fija el más chico, por si acaso.
	if p.recurso != s.Resource() {
		in.Perfil = "simple"
	} else if !s.perfilValido(in.Perfil) {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "perfil desconocido"})
		return
	}
	code := aleatorio()
	s.mu.Lock()
	s.codigos[hash(code)] = &codigo{recurso: p.recurso, clientID: p.cliente.ID, redirectURI: p.redirectURI, challenge: p.challenge,
		perfil: in.Perfil, etiqueta: p.cliente.Nombre + " (login)", vence: s.c.Now().Add(vidaCodigo)}
	s.mu.Unlock()
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": s.urlVuelta(p.redirectURI, url.Values{"code": {code}, "state": {p.state}})})
}

// token canjea un código o renueva. Cliente público: sin secreto, con PKCE.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	cors(w)
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		return
	}
	if r.Method != http.MethodPost {
		errorToken(w, http.StatusMethodNotAllowed, "invalid_request", "POST only")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		errorToken(w, http.StatusBadRequest, "invalid_request", "formulario ilegible")
		return
	}
	f := r.PostForm
	// El resource, si viene, tiene que ser uno de los nuestros. Si no viene,
	// la llave conserva el recurso para el que se emitió.
	pedido := ""
	if res := f.Get("resource"); res != "" {
		rec, ok := s.recurso(res)
		if !ok {
			errorToken(w, http.StatusBadRequest, "invalid_target", "esta llave sería para otro servidor")
			return
		}
		pedido = rec
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		s.canjear(w, f, pedido)
	case "refresh_token":
		p, err := s.c.Store.Renovar(f.Get("refresh_token"), f.Get("client_id"), pedido)
		if err != nil {
			errorToken(w, http.StatusBadRequest, "invalid_grant", err.Error())
			return
		}
		s.respuestaToken(w, p)
	default:
		errorToken(w, http.StatusBadRequest, "unsupported_grant_type", "solo authorization_code y refresh_token")
	}
}

func (s *Server) canjear(w http.ResponseWriter, f url.Values, pedido string) {
	h := hash(f.Get("code"))
	s.mu.Lock()
	c, ok := s.codigos[h]
	delete(s.codigos, h) // un código se canjea una sola vez
	s.mu.Unlock()
	switch {
	case !ok || s.c.Now().After(c.vence):
		errorToken(w, http.StatusBadRequest, "invalid_grant", "código inválido o vencido")
	case c.clientID != f.Get("client_id"):
		errorToken(w, http.StatusBadRequest, "invalid_grant", "el código es de otra aplicación")
	case c.redirectURI != f.Get("redirect_uri"):
		errorToken(w, http.StatusBadRequest, "invalid_grant", "redirect_uri distinto al de la autorización")
	case !verificaPKCE(f.Get("code_verifier"), c.challenge):
		errorToken(w, http.StatusBadRequest, "invalid_grant", "PKCE no coincide")
	case pedido != "" && pedido != c.recurso:
		errorToken(w, http.StatusBadRequest, "invalid_target", "el código es para otro recurso")
	default:
		p, err := s.c.Store.OtorgarOAuth(c.etiqueta, c.clientID, c.recurso, c.perfil, s.c.Hoy())
		if err != nil {
			errorToken(w, http.StatusInternalServerError, "server_error", "no se pudo guardar el permiso")
			return
		}
		s.respuestaToken(w, p)
	}
}

func (s *Server) respuestaToken(w http.ResponseWriter, p tokens.Permiso) {
	escribirJSON(w, http.StatusOK, map[string]any{
		"access_token": p.Acceso, "token_type": "Bearer",
		"expires_in":    int(p.VenceAcceso.Sub(s.c.Now()).Seconds()),
		"refresh_token": p.Renovacion, "scope": s.alcanceDe(p.Token.Resource),
	})
}

// urlVuelta arma la vuelta al cliente, siempre con iss (RFC 9207).
func (s *Server) urlVuelta(redirectURI string, v url.Values) string {
	v.Set("iss", s.c.Issuer)
	if v.Get("state") == "" {
		v.Del("state")
	}
	sep := "?"
	if strings.Contains(redirectURI, "?") {
		sep = "&"
	}
	return redirectURI + sep + v.Encode()
}

func (s *Server) redirigir(w http.ResponseWriter, r *http.Request, redirectURI string, v url.Values) {
	http.Redirect(w, r, s.urlVuelta(redirectURI, v), http.StatusFound)
}

func (s *Server) perfilValido(p string) bool {
	for _, x := range s.c.Perfiles {
		if x == p {
			return true
		}
	}
	return false
}

// limpiar borra pedidos y códigos vencidos. Con el mutex tomado.
func (s *Server) limpiar() {
	ahora := s.c.Now()
	for k, p := range s.pedidos {
		if ahora.After(p.vence) {
			delete(s.pedidos, k)
		}
	}
	for k, c := range s.codigos {
		if ahora.After(c.vence) {
			delete(s.codigos, k)
		}
	}
}

// --- utilidades ---

func aleatorio() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// pkceValido: un code_challenge S256 son 43 caracteres base64url.
func pkceValido(challenge string) bool {
	if len(challenge) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(challenge)
	return err == nil
}

// verificaPKCE: base64url(sha256(verifier)) == challenge, con un verifier de
// 43 a 128 caracteres del alfabeto que permite RFC 7636.
func verificaPKCE(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, c := range verifier {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", c)) {
			return false
		}
	}
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:]) == challenge
}

// canonica: esquema y host en minúscula, sin fragmento ni barra final.
func canonica(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return u
	}
	p.Scheme, p.Host, p.Fragment = strings.ToLower(p.Scheme), strings.ToLower(p.Host), ""
	return strings.TrimRight(p.String(), "/")
}

func (s *Server) alcanceDe(recurso string) string {
	if recurso != "" && recurso == s.RecursoHerramientas() {
		return ScopeHerramientas
	}
	return Scope
}

func host(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return u
}

func cors(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
}

func escribirJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func errorToken(w http.ResponseWriter, code int, err, desc string) {
	escribirJSON(w, code, map[string]string{"error": err, "error_description": desc})
}
