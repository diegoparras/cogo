package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/edificio"
)

const (
	adminTest = "admin@x.com"
	raizTest  = "raiz-secreta"
)

// recibido es lo que una oficina falsa vio del pedido que le pasó la portería.
type recibido struct {
	Oficina      string `json:"oficina"`
	Quien        string `json:"quien"`
	Titular      string `json:"titular"`
	SoloLectura  string `json:"solo_lectura"`
	Base         string `json:"base"`
	Path         string `json:"path"`
	Query        string `json:"query"`
	Auth         string `json:"auth"`
	Cookie       string `json:"cookie"`
	Cuerpo       string `json:"cuerpo"`
	SecretoOK    bool   `json:"secreto_ok"`
	TrailerQuien string `json:"trailer_quien"`
	XFF          string `json:"xff"`
	Rol          string `json:"rol"`
	Afuera       string `json:"afuera"`
}

// procFalso es una oficina de mentira: un servidor de prueba que cuenta lo que recibió.
type procFalso struct {
	srv     *httptest.Server
	termino chan struct{}
	una     sync.Once
}

func (p *procFalso) Direccion() string           { return strings.TrimPrefix(p.srv.URL, "http://") }
func (p *procFalso) Listo(context.Context) error { return nil }
func (p *procFalso) Termino() <-chan struct{}    { return p.termino }
func (p *procFalso) Apagar(time.Duration) error {
	p.una.Do(func() { p.srv.Close(); close(p.termino) })
	return nil
}

type arrancadorFalso struct {
	falla  error
	mu     sync.Mutex
	corrio map[string]int
	procs  []*procFalso
}

func (a *arrancadorFalso) Arrancar(o edificio.Oficina, secreto string) (edificio.Proceso, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.falla != nil {
		return nil, a.falla
	}
	if a.corrio == nil {
		a.corrio = map[string]int{}
	}
	a.corrio[o.ID]++
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(strings.Builder)
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		w.Header().Add("Set-Cookie", "cogo_session=pisada; Path=/")
		_ = json.NewEncoder(w).Encode(recibido{
			TrailerQuien: r.Trailer.Get("X-Cogo-Quien"), XFF: r.Header.Get("X-Forwarded-For"),
			Oficina: o.ID, Quien: r.Header.Get("X-Cogo-Quien"), Titular: r.Header.Get("X-Cogo-Titular"),
			Rol: r.Header.Get("X-Cogo-Rol"), Afuera: r.Header.Get("X-Cogo-Afuera"),
			SoloLectura: r.Header.Get("X-Cogo-Solo-Lectura"), Base: r.Header.Get("X-Cogo-Base"),
			Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization"), Cookie: r.Header.Get("Cookie"),
			Cuerpo: b.String(), SecretoOK: r.Header.Get("X-Cogo-Secreto") == secreto,
		})
	}))
	p := &procFalso{srv: srv, termino: make(chan struct{})}
	a.procs = append(a.procs, p)
	return p, nil
}

func (a *arrancadorFalso) veces(id string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.corrio[id]
}

func (a *arrancadorFalso) total() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, v := range a.corrio {
		n += v
	}
	return n
}

// edificioDePrueba arma un edificio con la oficina de la raíz ("diego") y la portería delante, con un
// arrancador falso. La persona de cada pedido se identifica con el encabezado X-Prueba-Persona.
type edificioDePrueba struct {
	ed   *edificio.Edificio
	enc  *edificio.Encargado
	arr  *arrancadorFalso
	h    http.Handler
	dir  string
	raiz string
}

func nuevoEdificio(t *testing.T, opt edificio.OpcionesEncargado) *edificioDePrueba {
	t.Helper()
	return nuevoEdificioCon(t, opt, nil)
}

// nuevoEdificioCon es nuevoEdificio con un manejador de /auth/* (la entrada de mentira), o sin él si es nil.
func nuevoEdificioCon(t *testing.T, opt edificio.OpcionesEncargado, entrada http.Handler) *edificioDePrueba {
	t.Helper()
	dir := t.TempDir()
	carpetaRaiz := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(carpetaRaiz, 0o755); err != nil {
		t.Fatal(err)
	}
	oficinas := []edificio.Oficina{{ID: "diego", Nombre: "Diego", Tipo: edificio.TipoPersonal, Carpeta: carpetaRaiz,
		DeLaRaiz: true, HeredaEntorno: true, Creada: "2026-12-01T10:00:00Z",
		Miembros: []edificio.Miembro{{Correo: "diego@x.com", Papel: edificio.PapelTitular, Desde: "2026-12-01T10:00:00Z"}}}}
	escribirJSON(t, filepath.Join(dir, "oficinas.json"), oficinas)
	escribirJSON(t, filepath.Join(dir, "personas.json"), []edificio.Persona{{Correo: "diego@x.com", Nombre: "Diego", Oficina: "diego"}})
	ed, err := edificio.Abrir(edificio.Opciones{Dir: dir, Admins: []string{adminTest}})
	if err != nil {
		t.Fatal(err)
	}
	ed.HerramientasValidas(herramientasMCP())
	arr := &arrancadorFalso{}
	enc := edificio.NuevoEncargado(arr, opt)
	t.Cleanup(enc.ApagarTodas)
	p := nuevaPorteria(opcionesPorteria{
		Edificio: ed, Encargado: enc, Raiz: raizTest, Auth: entrada,
		Persona: func(r *http.Request) (string, bool) {
			c := r.Header.Get("X-Prueba-Persona")
			return c, c != ""
		},
	})
	return &edificioDePrueba{ed: ed, enc: enc, arr: arr, h: securityHeaders(p, false), dir: dir, raiz: raizTest}
}

func escribirJSON(t *testing.T, ruta string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ruta, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// pedido hace un pedido a la portería. cabeceras viene de a pares.
func (e *edificioDePrueba) pedido(metodo, ruta, cuerpo string, cabeceras ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
	for i := 0; i+1 < len(cabeceras); i += 2 {
		req.Header.Set(cabeceras[i], cabeceras[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func vio(t *testing.T, rec *httptest.ResponseRecorder) recibido {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("esperaba 200, dio %d: %s", rec.Code, rec.Body.String())
	}
	var r recibido
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("la respuesta no es de una oficina falsa: %v: %s", err, rec.Body.String())
	}
	return r
}

// agregar da de alta a una persona y devuelve el id de su oficina personal.
func (e *edificioDePrueba) agregar(t *testing.T, correo string) string {
	t.Helper()
	p, err := e.ed.AgregarPersona(adminTest, correo, "")
	if err != nil {
		t.Fatal(err)
	}
	return p.Oficina
}

// compartida abre una oficina compartida de la titular, con el miembro dentro.
func (e *edificioDePrueba) compartida(t *testing.T, titular, nombre, miembro string) string {
	t.Helper()
	o, err := e.ed.AbrirCompartida(titular, nombre)
	if err != nil {
		t.Fatal(err)
	}
	if miembro != "" {
		if err := e.ed.Invitar(titular, o.ID, miembro); err != nil {
			t.Fatal(err)
		}
		if err := e.ed.ResponderInvitacion(miembro, o.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	return o.ID
}

func llamada(tool string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":{}}}`
}

func TestEncabezadosFalsificados(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	id := e.compartida(t, "ana@x.com", "Casa", "bea@x.com")

	r := vio(t, e.pedido("GET", "/o/"+id+"/api/notes", "",
		"X-Prueba-Persona", "bea@x.com", "X-Cogo-Titular", "1", "X-Cogo-Quien", "root",
		"x-cogo-solo-lectura", "0", "X-Cogo-Base", "/o/diego"))
	if r.Titular != "0" || r.Quien != "user:bea@x.com" || r.Base != "/o/"+id || !r.SecretoOK {
		t.Fatalf("la portería tiene que pisar lo que manda el cliente: %+v", r)
	}
	if r.Oficina != id || r.Path != "/api/notes" {
		t.Errorf("fue a la oficina equivocada o con otro camino: %+v", r)
	}
	// Y a la titular sí le marca titular.
	r = vio(t, e.pedido("GET", "/o/"+id+"/api/notes", "", "X-Prueba-Persona", "ana@x.com"))
	if r.Titular != "1" || r.Quien != "user:ana@x.com" {
		t.Errorf("la titular tiene que llegar como titular: %+v", r)
	}
}

func TestLlaveASuOficina(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "claude", edificio.OpcionesLlave{Vence: "", SoloLectura: true, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	r := vio(t, e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer "+secreto, "Cookie", "cogo_session=x"))
	if r.Oficina != casa || r.Quien != "token:claude" || r.Titular != "0" || r.SoloLectura != "1" || r.Base != "/o/"+casa || !r.SecretoOK {
		t.Fatalf("la llave tiene que entrar a su oficina como token: %+v", r)
	}
	if r.Auth != "" || r.Cookie != "" {
		t.Errorf("la oficina no tiene que ver ni el Bearer ni la cookie: %+v", r)
	}
	if !strings.Contains(r.Cuerpo, "recall") {
		t.Errorf("la oficina tiene que recibir el cuerpo entero: %q", r.Cuerpo)
	}
	// Por la dirección con /o/<id> también, si es la suya.
	if r := vio(t, e.pedido("POST", "/o/"+casa+"/mcp", llamada("recall"), "Authorization", "Bearer "+secreto)); r.Oficina != casa || r.Path != "/mcp" {
		t.Errorf("/o/<id>/mcp de su oficina: %+v", r)
	}
	// Con la de otra oficina, no.
	if c := e.pedido("POST", "/o/diego/mcp", llamada("recall"), "Authorization", "Bearer "+secreto).Code; c != http.StatusForbidden {
		t.Errorf("la llave en otra oficina: esperaba 403, dio %d", c)
	}
	if e.arr.veces("diego") != 0 {
		t.Error("no tendría que haber prendido la oficina ajena")
	}
}

func TestLlaveRevocada401(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, l, err := e.ed.CrearLlave("ana@x.com", casa, "claude", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	if c := e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer "+secreto).Code; c != http.StatusOK {
		t.Fatalf("antes de revocar entra: %d", c)
	}
	if err := e.ed.RevocarLlave("ana@x.com", l.ID); err != nil {
		t.Fatal(err)
	}
	if c := e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer "+secreto).Code; c != http.StatusUnauthorized {
		t.Errorf("revocada: esperaba 401, dio %d", c)
	}
	if c := e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer inventado").Code; c != http.StatusUnauthorized {
		t.Errorf("inventada: esperaba 401, dio %d", c)
	}
	if c := e.pedido("POST", "/mcp", llamada("recall")).Code; c != http.StatusUnauthorized {
		t.Errorf("sin nada: esperaba 401, dio %d", c)
	}
}

func TestAlcanceRechaza(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "lector", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: []string{"recall"}})
	if err != nil {
		t.Fatal(err)
	}
	h := []string{"Authorization", "Bearer " + secreto}
	if c := e.pedido("POST", "/mcp", llamada("capture"), h...).Code; c != http.StatusForbidden {
		t.Fatalf("capture fuera del alcance: esperaba 403, dio %d", c)
	}
	if e.arr.veces(casa) != 0 {
		t.Error("un pedido rechazado no tiene que llegar a la oficina (ni prenderla)")
	}
	audit, err := os.ReadFile(filepath.Join(e.dir, "auditoria.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(audit), "llave.herramienta-rechazada") || !strings.Contains(string(audit), `"a":"capture"`) ||
		!strings.Contains(string(audit), "token:lector") {
		t.Errorf("el rechazo tiene que quedar en la auditoría de la portería:\n%s", audit)
	}
	// Lo que sí está en el alcance, y lo que no es una herramienta (tools/list), pasa.
	if c := e.pedido("POST", "/mcp", llamada("recall"), h...).Code; c != http.StatusOK {
		t.Errorf("recall dentro del alcance: %d", c)
	}
	if c := e.pedido("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, h...).Code; c != http.StatusOK {
		t.Errorf("tools/list: %d", c)
	}
}

func TestLlaveEnApi403(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "claude", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	for _, ruta := range []string{"/o/" + casa + "/api/notes", "/api/notes", "/o/" + casa + "/"} {
		if c := e.pedido("GET", ruta, "", "Authorization", "Bearer "+secreto).Code; c != http.StatusForbidden {
			t.Errorf("llave en %s: esperaba 403, dio %d", ruta, c)
		}
	}
	if e.arr.total() != 0 {
		t.Error("ninguna oficina tendría que haberse prendido")
	}
}

func TestRaizCompat(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	r := vio(t, e.pedido("POST", "/api/journal/importar", `{"x":1}`, "Authorization", "Bearer "+raizTest))
	if r.Oficina != "diego" || r.Titular != "1" || r.Quien != "root" || r.Path != "/api/journal/importar" || r.Cuerpo != `{"x":1}` {
		t.Fatalf("la raíz va a la oficina de la raíz como titular: %+v", r)
	}
	if r := vio(t, e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer "+raizTest)); r.Oficina != "diego" || r.Quien != "root" {
		t.Errorf("la raíz por /mcp: %+v", r)
	}
	// Con una oficina que no es la de la raíz, no.
	e.agregar(t, "ana@x.com")
	if c := e.pedido("POST", "/o/ana/mcp", llamada("recall"), "Authorization", "Bearer "+raizTest).Code; c != http.StatusForbidden {
		t.Errorf("la raíz en la oficina de otra: esperaba 403, dio %d", c)
	}
	// Una persona en /api/ sin /o/ no entra; sin credencial, 401.
	if c := e.pedido("GET", "/api/notes", "", "X-Prueba-Persona", "diego@x.com").Code; c != http.StatusForbidden {
		t.Errorf("persona en /api sin /o/: esperaba 403, dio %d", c)
	}
	if c := e.pedido("GET", "/api/notes", "").Code; c != http.StatusUnauthorized {
		t.Errorf("sin credencial en /api: esperaba 401, dio %d", c)
	}
}

func TestPersonaSinPapel404(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	ana := e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	if c := e.pedido("GET", "/o/"+ana+"/api/notes", "", "X-Prueba-Persona", "bea@x.com").Code; c != http.StatusNotFound {
		t.Errorf("persona en la oficina ajena: esperaba 404, dio %d", c)
	}
	// Quien administra el edificio no entra a las oficinas.
	if c := e.pedido("GET", "/o/"+ana+"/api/notes", "", "X-Prueba-Persona", adminTest).Code; c != http.StatusNotFound {
		t.Errorf("admin en una oficina: esperaba 404, dio %d", c)
	}
	// Una oficina que no existe, igual.
	if c := e.pedido("GET", "/o/nadie/api/notes", "", "X-Prueba-Persona", "ana@x.com").Code; c != http.StatusNotFound {
		t.Errorf("oficina inexistente: esperaba 404, dio %d", c)
	}
	if e.arr.total() != 0 {
		t.Error("ninguna oficina tendría que haberse prendido")
	}
	// Sin sesión, 401.
	if c := e.pedido("GET", "/o/"+ana+"/api/notes", "").Code; c != http.StatusUnauthorized {
		t.Errorf("sin sesión: esperaba 401, dio %d", c)
	}
	// /o/<id> sin barra va a /o/<id>/.
	rec := e.pedido("GET", "/o/"+ana, "", "X-Prueba-Persona", "ana@x.com")
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "/o/"+ana+"/" {
		t.Errorf("sin barra final: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestCaminoConTrampa(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	for _, ruta := range []string{"/o/../x/", "/o/Diego/", "/o/a%2f..%2fb/", "/o/ana/../diego/api/notes", "/o/ana%2fapi/x", "/o//api/x", "/o/ana/api/%2e%2e/x"} {
		rec := e.pedido("GET", ruta, "", "X-Prueba-Persona", "ana@x.com")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: esperaba 404, dio %d", ruta, rec.Code)
		}
	}
	if e.arr.total() != 0 {
		t.Error("un camino con trampa no tendría que prender nada")
	}
}

func TestCorreoFueraDeLista(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	ana := e.agregar(t, "ana@x.com")
	if c := e.pedido("GET", "/o/"+ana+"/api/notes", "", "X-Prueba-Persona", "ana@x.com").Code; c != http.StatusOK {
		t.Fatalf("antes de sacarla entra: %d", c)
	}
	if err := e.ed.SacarPersona(adminTest, "ana@x.com"); err != nil {
		t.Fatal(err)
	}
	if c := e.pedido("GET", "/o/"+ana+"/api/notes", "", "X-Prueba-Persona", "ana@x.com").Code; c != http.StatusUnauthorized {
		t.Errorf("sacada de la lista: esperaba 401 en el pedido siguiente, dio %d", c)
	}
}

func TestLleno503(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{Max: 1})
	ana := e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	// La oficina de ana está trabajando (un pedido sin soltar): no hay lugar para la de bea.
	oa, _ := e.ed.Oficina(ana)
	_, _, soltar, err := e.enc.Usar(context.Background(), oa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()
	rec := e.pedido("GET", "/o/bea/api/notes", "", "X-Prueba-Persona", "bea@x.com")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" {
		t.Errorf("lleno: esperaba 503 con Retry-After 5, dio %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestPruebaHealthzYAuth(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	if rec := e.pedido("GET", "/healthz", ""); rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("healthz: %d %q", rec.Code, rec.Body.String())
	}
	if c := e.pedido("GET", "/auth/me", "").Code; c != http.StatusNotFound {
		t.Errorf("sin manejador de auth: %d", c)
	}
	// «/» es el hall; y la API del edificio es sólo de quien administra (el detalle: hall_api_test.go).
	if c := e.pedido("GET", "/", "", "X-Prueba-Persona", "diego@x.com").Code; c != http.StatusFound {
		t.Errorf("/: %d", c)
	}
	if c := e.pedido("GET", "/edificio/api/personas", "", "X-Prueba-Persona", "diego@x.com").Code; c != http.StatusForbidden {
		t.Errorf("/edificio/api/personas para quien no administra: %d", c)
	}
	if h := e.pedido("GET", "/healthz", "").Header().Get("X-Content-Type-Options"); h != "nosniff" {
		t.Errorf("faltan los encabezados de seguridad: %q", h)
	}
}

func TestSinAdminsNoArranca(t *testing.T) {
	t.Setenv("COGO_ADMINS", "")
	err := cmdEdificio([]string{"--dir", t.TempDir(), "--http", "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "COGO_ADMINS") {
		t.Fatalf("sin COGO_ADMINS tiene que dar error y explicarlo, dio %v", err)
	}
}

// La portería tiene que decidir el alcance leyendo el cuerpo igual que la oficina, o no leerlo: lo que
// podría leerse de dos maneras se rechaza antes de llegar.
func TestAlcanceNoSeSalteaConCuerpoArmado(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "lector", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: []string{"recall"}})
	if err != nil {
		t.Fatal(err)
	}
	h := []string{"Authorization", "Bearer " + secreto}
	cuerpos := map[string]string{
		"clave repetida con otra mayúscula": `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"capture","Name":"recall"}}`,
		"Method repetido":                   `{"jsonrpc":"2.0","id":1,"method":"tools/call","Method":"ping","params":{"name":"capture"}}`,
		"algo después del mensaje":          llamada("capture") + " x",
		"otro mensaje después":              llamada("capture") + llamada("recall"),
		"lote":                              "[" + llamada("capture") + "]",
		"basura":                            `no es json`,
		"sin nombre":                        `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`,
	}
	for nombre, c := range cuerpos {
		if got := e.pedido("POST", "/mcp", c, h...).Code; got != http.StatusBadRequest && got != http.StatusForbidden {
			t.Errorf("%s: esperaba 400 o 403, dio %d", nombre, got)
		}
	}
	if e.arr.veces(casa) != 0 {
		t.Error("ningún cuerpo ambiguo tendría que llegar a la oficina")
	}
	if c := e.pedido("POST", "/mcp", llamada("recall")+"\n", h...).Code; c != http.StatusOK {
		t.Errorf("un salto de línea final es válido: %d", c)
	}
}

func TestAuditoriaNoGuardaNombresAjenos(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, _ := e.ed.CrearLlave("ana@x.com", casa, "lector", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: []string{"recall"}})
	largo := strings.Repeat("A", 5000)
	if c := e.pedido("POST", "/mcp", llamada(largo), "Authorization", "Bearer "+secreto).Code; c != http.StatusForbidden {
		t.Fatalf("esperaba 403, dio %d", c)
	}
	audit, _ := os.ReadFile(filepath.Join(e.dir, "auditoria.jsonl"))
	if strings.Contains(string(audit), "AAAA") || !strings.Contains(string(audit), `"a":"desconocida"`) {
		t.Errorf("el nombre que manda el cliente no puede ir a la auditoría:\n%.300s", audit)
	}
}

func TestTrailerYSetCookieNoPasan(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	ana := e.agregar(t, "ana@x.com")
	req := httptest.NewRequest("POST", "/o/"+ana+"/api/x", strings.NewReader("hola"))
	req.Header.Set("X-Prueba-Persona", "ana@x.com")
	req.ContentLength = -1
	req.Trailer = http.Header{"X-Cogo-Quien": {"root"}}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	r := vio(t, rec)
	if r.TrailerQuien != "" || r.Quien != "user:ana@x.com" {
		t.Errorf("un trailer X-Cogo-* no puede llegar a la oficina: %+v", r)
	}
	if c := rec.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("la oficina no puede poner cookies: %q", c)
	}
}

// La oficina anota la IP del cliente en su auditoría y limita por ella: la portería se la pasa en
// X-Forwarded-For (la misma IP que usa para sus propios límites) y no se deja pisar por lo que mande el cliente.
func TestLaOficinaRecibeLaIPDelCliente(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	ana := e.agregar(t, "ana@x.com")
	r := vio(t, e.pedido("GET", "/o/"+ana+"/api/x", "", "X-Prueba-Persona", "ana@x.com"))
	if r.XFF != "192.0.2.1" { // la IP que pone httptest en RemoteAddr
		t.Errorf("la oficina tenía que recibir la IP del cliente en X-Forwarded-For: %q", r.XFF)
	}
	r = vio(t, e.pedido("GET", "/o/"+ana+"/api/x", "", "X-Prueba-Persona", "ana@x.com", "X-Forwarded-For", "6.6.6.6, 7.7.7.7"))
	if r.XFF != "192.0.2.1" {
		t.Errorf("un X-Forwarded-For del cliente no puede llegar a la oficina: %q", r.XFF)
	}
	// Si el pedido llega por un proxy declarado, la IP es la del cliente que éste dice (la misma regla de siempre).
	antes := proxiesConfiables
	proxiesConfiables = leerCIDRs("192.0.2.0/24")
	defer func() { proxiesConfiables = antes }()
	r = vio(t, e.pedido("GET", "/o/"+ana+"/api/x", "", "X-Prueba-Persona", "ana@x.com", "X-Forwarded-For", "203.0.113.9"))
	if r.XFF != "203.0.113.9" {
		t.Errorf("detrás de un proxy declarado va la IP del cliente: %q", r.XFF)
	}
}

func TestErrorDeArranqueNoSeFiltra(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	ana := e.agregar(t, "ana@x.com")
	e.arr.falla = errors.New("fork/exec /usr/local/bin/cogo: secreto-interno")
	rec := e.pedido("GET", "/o/"+ana+"/api/x", "", "X-Prueba-Persona", "ana@x.com")
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "fork/exec") || strings.Contains(rec.Body.String(), "/usr") {
		t.Errorf("tiene que ser un 503 genérico: %d %q", rec.Code, rec.Body.String())
	}
}

// actividadDe baja lo anotado a disco y devuelve la llave como quedó.
func (e *edificioDePrueba) actividadDe(t *testing.T, oficina, id string) edificio.Llave {
	t.Helper()
	if err := e.ed.BajarActividad(); err != nil {
		t.Fatal(err)
	}
	for _, l := range e.ed.LlavesDe(oficina) {
		if l.ID == id {
			return l
		}
	}
	t.Fatal("la llave no está")
	return edificio.Llave{}
}

func llaveDePrueba(t *testing.T, e *edificioDePrueba) (string, edificio.Llave, string) {
	t.Helper()
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, l, err := e.ed.CrearLlave("ana@x.com", casa, "agente", edificio.OpcionesLlave{})
	if err != nil {
		t.Fatal(err)
	}
	return secreto, l, casa
}

func TestPorteriaAnotaProgramaYHerramienta(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	secreto, l, casa := llaveDePrueba(t, e)
	ini := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"claude-code","version":"2.1"}}}`
	vio(t, e.pedido("POST", "/mcp", ini, "Authorization", "Bearer "+secreto))
	vio(t, e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer "+secreto))
	got := e.actividadDe(t, casa, l.ID)
	if got.Programa != "claude-code/2.1" || got.UltimaHerramienta != "recall" || got.UltimoUso == "" {
		t.Fatalf("actividad: %+v", got)
	}
}

func TestPorteriaIgnoraClientesDeCogo(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	secreto, l, casa := llaveDePrueba(t, e)
	vio(t, e.pedido("POST", "/mcp", llamada("capture"), "Authorization", "Bearer "+secreto, "User-Agent", "cogo-cli/0.3.0"))
	got := e.actividadDe(t, casa, l.ID)
	if got.Programa != "" || got.UltimaHerramienta != "" {
		t.Fatalf("un cliente de COGO no deja programa ni herramienta: %+v", got)
	}
	if got.UltimoUso == "" {
		t.Fatal("la hora sí")
	}
}

func TestPorteriaProgramaPorUserAgent(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	secreto, l, casa := llaveDePrueba(t, e)
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(llamada("recall")))
	req.Header.Set("Authorization", "Bearer "+secreto)
	req.Header["User-Agent"] = []string{"Mi-Agente\t/1.0 " + strings.Repeat("x", 300)}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	vio(t, rec)
	got := e.actividadDe(t, casa, l.ID)
	if !strings.HasPrefix(got.Programa, "Mi-Agente") || len([]rune(got.Programa)) != 120 || strings.ContainsRune(got.Programa, 9) {
		t.Fatalf("programa: %q (%d)", got.Programa, len([]rune(got.Programa)))
	}
}

func TestPorteriaHerramientaDesconocidaNoSeGuarda(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	secreto, l, casa := llaveDePrueba(t, e)
	vio(t, e.pedido("POST", "/mcp", llamada("inventada"), "Authorization", "Bearer "+secreto))
	got := e.actividadDe(t, casa, l.ID)
	if got.UltimaHerramienta != "" {
		t.Fatalf("no se guarda lo desconocido: %+v", got)
	}
	if got.UltimoUso == "" {
		t.Fatal("la hora sí")
	}
}

func TestRolYAfueraLleganALaOficina(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "agente", edificio.OpcionesLlave{Rol: "secretaria", Afuera: true})
	if err != nil {
		t.Fatal(err)
	}
	r := vio(t, e.pedido("POST", "/o/"+casa+"/mcp", llamada("recall"), "Authorization", "Bearer "+secreto))
	if r.Rol != "secretaria" || r.Afuera != "1" || r.Quien != "token:agente" {
		t.Fatalf("la oficina tenía que ver rol y afuera de la llave: %+v", r)
	}
	// Una llave sin rol ni afuera llega con rol vacío y afuera 0.
	s2, _, err := e.ed.CrearLlave("ana@x.com", casa, "casera", edificio.OpcionesLlave{})
	if err != nil {
		t.Fatal(err)
	}
	r = vio(t, e.pedido("POST", "/o/"+casa+"/mcp", llamada("recall"), "Authorization", "Bearer "+s2))
	if r.Rol != "" || r.Afuera != "0" {
		t.Errorf("llave común: %+v", r)
	}
}

func TestRolYAfueraDelClienteSeBorran(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "agente", edificio.OpcionesLlave{Rol: "secretaria", Afuera: true})
	if err != nil {
		t.Fatal(err)
	}
	r := vio(t, e.pedido("POST", "/o/"+casa+"/mcp", llamada("recall"), "Authorization", "Bearer "+secreto,
		"X-Cogo-Rol", "experto", "X-Cogo-Afuera", "0"))
	if r.Rol != "secretaria" || r.Afuera != "1" {
		t.Fatalf("llegaron los del cliente y no los de la llave: %+v", r)
	}
	// Una llave de la casa no puede declararse experta ni "de afuera" a mano.
	s2, _, _ := e.ed.CrearLlave("ana@x.com", casa, "casera", edificio.OpcionesLlave{})
	r = vio(t, e.pedido("POST", "/o/"+casa+"/mcp", llamada("recall"), "Authorization", "Bearer "+s2,
		"X-Cogo-Rol", "experto", "X-Cogo-Afuera", "1"))
	if r.Rol != "" || r.Afuera != "0" {
		t.Errorf("el cliente se coló: %+v", r)
	}
}

func TestPersonaYRaizSinRol(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	r := vio(t, e.pedido("GET", "/api/notes", "", "Authorization", "Bearer "+raizTest, "X-Cogo-Rol", "experto", "X-Cogo-Afuera", "1"))
	if r.Rol != "" || r.Afuera != "0" || r.Quien != "root" {
		t.Errorf("raíz: %+v", r)
	}
	r = vio(t, e.pedido("GET", "/o/diego/api/notes", "", "X-Prueba-Persona", "diego@x.com", "X-Cogo-Rol", "experto", "X-Cogo-Afuera", "1"))
	if r.Rol != "" || r.Afuera != "0" || r.Quien != "user:diego@x.com" {
		t.Errorf("persona: %+v", r)
	}
}

// El Origin se compara en la portería (ve el Host público); la oficina recibe el Host reescrito.
func TestPorteriaCSRFEnEscrituraDePersonas(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	id := e.agregar(t, "ana@x.com")
	ruta := "/o/" + id + "/api/encargos"
	const publico = "cogo.ejemplo.com"
	post := func(cab ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "https://"+publico+ruta, strings.NewReader(`{}`))
		req.Header.Set("X-Prueba-Persona", "ana@x.com")
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(cab); i += 2 {
			req.Header.Set(cab[i], cab[i+1])
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	if r := vio(t, post("Origin", "https://"+publico, "Sec-Fetch-Site", "same-origin")); r.Quien != "user:ana@x.com" {
		t.Fatalf("mismo origen: %+v", r)
	}
	if c := post().Code; c != http.StatusOK {
		t.Errorf("sin Origin (como el hall): %d", c)
	}
	for _, cab := range [][]string{{"Origin", "https://malo.example"}, {"Sec-Fetch-Site", "cross-site"}} {
		rec := post(cab...)
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), `"oficina"`) {
			t.Errorf("%v: esperaba 403 sin llegar a la oficina, dio %d %s", cab, rec.Code, rec.Body.String())
		}
	}
	// Los GET no se tocan, aunque vengan de otro sitio.
	req := httptest.NewRequest("GET", "https://"+publico+ruta, nil)
	req.Header.Set("X-Prueba-Persona", "ana@x.com")
	req.Header.Set("Origin", "https://malo.example")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	vio(t, rec)
}

// El enlace /o/<id>/#encargos?id=N abierto desde un aviso, en un navegador sin sesión: en vez de un 401 pelado,
// una página que recuerda a dónde iba (el fragmento no viaja al servidor) y manda a entrar.
func TestEnlaceSinSesionMandaAEntrar(t *testing.T) {
	e := nuevoEdificioCon(t, edificio.OpcionesEncargado{}, http.NotFoundHandler())
	ana := e.agregar(t, "ana@x.com")
	camino := "/o/" + ana + "/"

	nav := e.pedido("GET", camino+"?z=1", "", "Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	cuerpo := nav.Body.String()
	if nav.Code != http.StatusUnauthorized || !strings.Contains(nav.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("navegador sin sesión: %d %q", nav.Code, nav.Header().Get("Content-Type"))
	}
	for _, quiere := range []string{"sessionStorage", "location.hash", "/auth/login?volver="} {
		if !strings.Contains(cuerpo, quiere) {
			t.Errorf("la página no tiene %q: %s", quiere, cuerpo)
		}
	}
	if nav.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("la página de entrada no se guarda en caché: %q", nav.Header().Get("Cache-Control"))
	}
	if e.arr.total() != 0 {
		t.Error("sin sesión no se prende ninguna oficina")
	}

	// Lo que no es una navegación sigue con su 401 pelado.
	for _, c := range [][]string{
		{},                             // sin Accept
		{"Accept", "application/json"}, // API
		{"Accept", "*/*"},              // curl
		{"Authorization", "Bearer lo-que-sea", "Accept", "text/html"}, // con credencial de máquina
	} {
		rec := e.pedido("GET", camino, "", c...)
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != "unauthorized\n" {
			t.Errorf("%v: esperaba el 401 de siempre, dio %d %q", c, rec.Code, rec.Body.String())
		}
	}
	// Un POST de navegador tampoco: sólo se redirige el que va a leer.
	if rec := e.pedido("POST", camino+"api/notes", "{}", "Accept", "text/html"); rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "sessionStorage") {
		t.Errorf("POST sin sesión: %d %q", rec.Code, rec.Body.String())
	}
	// La API de la oficina, aunque el Accept diga html, sigue en 401 pelado.
	if rec := e.pedido("GET", camino+"api/notes", "", "Accept", "text/html"); strings.Contains(rec.Body.String(), "sessionStorage") {
		t.Errorf("la API no recibe la página de entrada: %q", rec.Body.String())
	}
}

func TestEnlaceSinSesionSinEntradaNoHaceNada(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{}) // sin manejador de /auth: no hay a dónde mandar
	ana := e.agregar(t, "ana@x.com")
	rec := e.pedido("GET", "/o/"+ana+"/", "", "Accept", "text/html")
	if rec.Code != http.StatusUnauthorized || rec.Body.String() != "unauthorized\n" {
		t.Errorf("sin entrada configurada: %d %q", rec.Code, rec.Body.String())
	}
}
