//go:build integracion

package main

// Pruebas de integración del edificio de oficinas: la portería de verdad, el binario `cogo` de verdad compilado
// con `go build`, y dos oficinas como procesos separados (uno por persona). Es lo que prueba que las piezas de
// las tareas anteriores andan juntas. Sólo en Linux (usan /proc para mirar los procesos). Se corren con
// `go test -tags integracion ./cmd/cogo/`.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/edificio"
)

var (
	binDir  string // carpeta del binario compilado (se borra al terminar)
	binOnce sync.Once
	binRuta string
	binErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

// binarioCogo compila `cogo` una sola vez para todas las pruebas y devuelve su ruta.
func binarioCogo(t *testing.T) string {
	t.Helper()
	binOnce.Do(func() {
		binDir, binErr = os.MkdirTemp("", "cogo-integracion-")
		if binErr != nil {
			return
		}
		binRuta = filepath.Join(binDir, "cogo")
		if out, err := exec.Command("go", "build", "-o", binRuta, ".").CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build: %v\n%s", err, out)
		}
	})
	if binErr != nil {
		t.Fatal(binErr)
	}
	return binRuta
}

// arrancadorEspia es el arrancador de verdad, anotando cada proceso que lanza para poder mirarlo después.
type arrancadorEspia struct {
	arrancadorReal
	mu    sync.Mutex
	procs map[string][]*procesoReal // por oficina, en el orden en que se lanzaron
}

func (a *arrancadorEspia) Arrancar(o edificio.Oficina, secreto string) (edificio.Proceso, error) {
	p, err := a.arrancadorReal.Arrancar(o, secreto)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.procs[o.ID] = append(a.procs[o.ID], p.(*procesoReal))
	a.mu.Unlock()
	return p, nil
}

func (a *arrancadorEspia) de(id string) []*procesoReal {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]*procesoReal(nil), a.procs[id]...)
}

func (a *arrancadorEspia) todos() []*procesoReal {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []*procesoReal
	for _, l := range a.procs {
		out = append(out, l...)
	}
	return out
}

func (p *procesoReal) pid() int { return p.cmd.Process.Pid }

// viva dice si el pid todavía existe para el sistema (un zombi sin recoger también cuenta como existente).
func pidExiste(pid int) bool {
	_, err := os.Stat("/proc/" + strconv.Itoa(pid))
	return err == nil
}

// esperarHasta sondea cada 50 ms hasta que cond sea verdadera o se acabe el tope. Nada de esperas fijas.
func esperarHasta(t *testing.T, tope time.Duration, que string, cond func() bool) {
	t.Helper()
	fin := time.Now().Add(tope)
	for {
		if cond() {
			return
		}
		if time.Now().After(fin) {
			t.Fatalf("pasó el tiempo (%s) esperando: %s", tope, que)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// edificioReal es un edificio con la portería de verdad en un servidor HTTP de verdad y procesos `cogo` de verdad.
type edificioReal struct {
	ed   *edificio.Edificio
	enc  *edificio.Encargado
	arr  *arrancadorEspia
	url  string
	dir  string
	ofi  map[string]string // correo -> id de su oficina
	llav map[string]string // correo -> secreto de su llave
}

func nuevoEdificioReal(t *testing.T, opt edificio.OpcionesEncargado, personas ...string) *edificioReal {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("las pruebas de integración del edificio usan /proc: sólo en Linux")
	}
	exe := binarioCogo(t)
	dir := t.TempDir()
	ed, err := edificio.Abrir(edificio.Opciones{Dir: dir, Admins: []string{adminTest}})
	if err != nil {
		t.Fatal(err)
	}
	ed.HerramientasValidas(herramientasMCP())
	arr := &arrancadorEspia{arrancadorReal: arrancadorReal{exe: exe, dirEdificio: dir}, procs: map[string][]*procesoReal{}}
	if opt.Prender == 0 {
		opt.Prender = 30 * time.Second // un binario con -race en un CI lento
	}
	if opt.Gracia == 0 {
		opt.Gracia = 5 * time.Second
	}
	enc := edificio.NuevoEncargado(arr, opt)
	e := &edificioReal{ed: ed, enc: enc, arr: arr, dir: dir, ofi: map[string]string{}, llav: map[string]string{}}
	for _, correo := range personas {
		p, err := ed.AgregarPersona(adminTest, correo, "")
		if err != nil {
			t.Fatal(err)
		}
		e.ofi[correo] = p.Oficina
		secreto, _, err := ed.CrearLlave(correo, p.Oficina, "claude", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
		if err != nil {
			t.Fatal(err)
		}
		e.llav[correo] = secreto
	}
	porteria := nuevaPorteria(opcionesPorteria{
		Edificio: ed, Encargado: enc,
		Persona: func(r *http.Request) (string, bool) {
			c := r.Header.Get("X-Prueba-Persona")
			return c, c != ""
		},
	})
	srv := httptest.NewServer(securityHeaders(porteria, false))
	e.url = srv.URL
	// Al terminar: se cierra la puerta, se apagan todas y no puede quedar ningún proceso hijo vivo.
	t.Cleanup(func() {
		srv.Close()
		enc.ApagarTodas()
		for _, p := range arr.todos() {
			select {
			case <-p.Termino():
			default:
				t.Errorf("el proceso %d de una oficina no terminó después de ApagarTodas", p.pid())
				continue
			}
			if pidExiste(p.pid()) {
				t.Errorf("el proceso %d quedó vivo (o zombi) después de ApagarTodas", p.pid())
			}
		}
	})
	return e
}

// respuesta es lo que contestó la portería.
type respuesta struct {
	Codigo int
	Cuerpo string
}

func (e *edificioReal) pedir(t *testing.T, metodo, ruta, cuerpo string, cab ...string) respuesta {
	t.Helper()
	return pedirA(t, e.url, metodo, ruta, cuerpo, cab...)
}

func pedirA(t *testing.T, base, metodo, ruta, cuerpo string, cab ...string) respuesta {
	t.Helper()
	req, err := http.NewRequest(metodo, base+ruta, strings.NewReader(cuerpo))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(cab); i += 2 {
		req.Header.Set(cab[i], cab[i+1])
	}
	cli := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", metodo, ruta, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return respuesta{Codigo: resp.StatusCode, Cuerpo: string(b)}
}

// comoTitular hace un pedido a la oficina de la persona, con su sesión.
func (e *edificioReal) comoPersona(t *testing.T, correo, metodo, ruta, cuerpo string) respuesta {
	return e.pedir(t, metodo, ruta, cuerpo, "X-Prueba-Persona", correo, "Content-Type", "application/json")
}

// herramienta llama a una herramienta de MCP con la llave de la persona, por la portería, y devuelve su texto.
func (e *edificioReal) herramienta(t *testing.T, correo, nombre string, args map[string]any) (texto string, esError bool) {
	t.Helper()
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": nombre, "arguments": args},
	})
	r := e.pedir(t, "POST", "/mcp", string(msg),
		"Authorization", "Bearer "+e.llav[correo], "Content-Type", "application/json",
		"Accept", "application/json, text/event-stream", "Mcp-Protocol-Version", "2025-11-25")
	if r.Codigo != http.StatusOK {
		t.Fatalf("tools/call %s: esperaba 200, dio %d: %s", nombre, r.Codigo, r.Cuerpo)
	}
	// La respuesta puede venir como JSON a secas o como un evento SSE ("data: {...}").
	cuerpo := r.Cuerpo
	for _, l := range strings.Split(cuerpo, "\n") {
		if d, ok := strings.CutPrefix(strings.TrimSpace(l), "data:"); ok && strings.Contains(d, `"result"`) {
			cuerpo = strings.TrimSpace(d)
			break
		}
	}
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct{ Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &out); err != nil {
		t.Fatalf("tools/call %s: respuesta ilegible: %v: %s", nombre, err, r.Cuerpo)
	}
	if out.Error != nil {
		t.Fatalf("tools/call %s: error de MCP: %s", nombre, out.Error.Message)
	}
	var sb strings.Builder
	for _, c := range out.Result.Content {
		sb.WriteString(c.Text)
	}
	return sb.String(), out.Result.IsError
}

// valorParametro lee un parámetro del panel de la oficina, como la persona.
func (e *edificioReal) valorParametro(t *testing.T, correo, oficina, clave string) any {
	t.Helper()
	r := e.comoPersona(t, correo, "GET", "/o/"+oficina+"/api/parametros", "")
	if r.Codigo != http.StatusOK {
		t.Fatalf("GET parametros de %s: %d: %s", oficina, r.Codigo, r.Cuerpo)
	}
	var out struct {
		Grupos []struct {
			Params []struct {
				Clave string `json:"clave"`
				Valor any    `json:"valor"`
			} `json:"params"`
		} `json:"grupos"`
	}
	if err := json.Unmarshal([]byte(r.Cuerpo), &out); err != nil {
		t.Fatal(err)
	}
	for _, g := range out.Grupos {
		for _, p := range g.Params {
			if p.Clave == clave {
				return p.Valor
			}
		}
	}
	t.Fatalf("el parámetro %s no aparece en %s", clave, oficina)
	return nil
}

func archivoTexto(t *testing.T, ruta string) string {
	t.Helper()
	b, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDosOficinasNoSeMezclan(t *testing.T) {
	const a, b = "ana@x.com", "beto@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, a, b)
	ofA, ofB := e.ofi[a], e.ofi[b]
	if ofA == ofB {
		t.Fatalf("las dos personas tienen la misma oficina: %s", ofA)
	}

	// Un parámetro cambiado por la titular de `a` no cambia el de `b`.
	antesB := e.valorParametro(t, b, ofB, "frescura.bug")
	if r := e.comoPersona(t, a, "POST", "/o/"+ofA+"/api/parametros", `{"clave":"frescura.bug","valor":7}`); r.Codigo != 200 || !strings.Contains(r.Cuerpo, `"ok":true`) {
		t.Fatalf("cambiar el parámetro en a: %d: %s", r.Codigo, r.Cuerpo)
	}
	if v := e.valorParametro(t, a, ofA, "frescura.bug"); fmt.Sprint(v) != "7" {
		t.Errorf("el parámetro de a no quedó en 7: %v", v)
	}
	if v := e.valorParametro(t, b, ofB, "frescura.bug"); fmt.Sprint(v) != fmt.Sprint(antesB) {
		t.Errorf("el parámetro de b cambió: antes %v, ahora %v", antesB, v)
	}

	// Un capture por MCP con la llave de `a` no aparece en `search` con la llave de `b`.
	txt, esErr := e.herramienta(t, a, "capture", map[string]any{
		"type": "decision", "id": "nota-de-ana", "body": "Claim: el flamenco-violeta de ana vive en el estanque.\n",
	})
	if esErr || !strings.Contains(txt, "nota-de-ana") {
		t.Fatalf("capture en a: %q (error=%v)", txt, esErr)
	}
	if txt, _ := e.herramienta(t, a, "search", map[string]any{"query": "flamenco-violeta"}); !strings.Contains(txt, "nota-de-ana") {
		t.Errorf("a no encuentra su propia nota: %q", txt)
	}
	if txt, _ := e.herramienta(t, b, "search", map[string]any{"query": "flamenco-violeta"}); strings.Contains(txt, "nota-de-ana") || strings.Contains(txt, "flamenco") {
		t.Errorf("b encontró la nota de a: %q", txt)
	}

	// Cada oficina tiene su auditoría y su carpeta de trabajo propias, cada una en su carpeta.
	carpA, carpB := filepath.Join(e.dir, "oficinas", ofA), filepath.Join(e.dir, "oficinas", ofB)
	if _, err := os.Stat(filepath.Join(carpA, "nota-de-ana.md")); err != nil {
		t.Errorf("la nota de a no está en su carpeta: %v", err)
	}
	if _, err := os.Stat(filepath.Join(carpB, "nota-de-ana.md")); err == nil {
		t.Error("la nota de a apareció en la carpeta de b")
	}
	auditA := archivoTexto(t, filepath.Join(carpA, ".cogo", "audit.jsonl"))
	if !strings.Contains(auditA, `"tool":"capture"`) || !strings.Contains(auditA, "nota-de-ana") {
		t.Errorf("la auditoría de a no tiene su capture: %s", auditA)
	}
	if strings.Contains(auditA, "user:") && strings.Contains(auditA, b) {
		t.Errorf("la auditoría de a nombra a b: %s", auditA)
	}
	auditB := archivoTexto(t, filepath.Join(carpB, ".cogo", "audit.jsonl"))
	if strings.Contains(auditB, "nota-de-ana") || strings.Contains(auditB, `"tool":"capture"`) {
		t.Errorf("la auditoría de b tiene cosas de a: %s", auditB)
	}
	if _, err := os.Stat(filepath.Join(carpA, ".cogo", "parametros.json")); err != nil {
		t.Errorf("los parámetros de a no están en su carpeta: %v", err)
	}
	if _, err := os.Stat(filepath.Join(carpB, ".cogo", "parametros.json")); err == nil {
		t.Error("b tiene un parametros.json que no editó nadie")
	}
	// Su journal y su historial viven dentro de su carpeta (el capture sólo dejó historial en a).
	for _, c := range []string{carpA, carpB} {
		if i, err := os.Stat(filepath.Join(c, ".cogo", "journal")); err != nil || !i.IsDir() {
			t.Errorf("falta el journal en %s: %v", c, err)
		}
	}
	if _, err := os.Stat(filepath.Join(carpA, ".cogo", "history", "nota-de-ana.jsonl")); err != nil {
		t.Errorf("el historial de la nota no está en la carpeta de a: %v", err)
	}
	if _, err := os.Stat(filepath.Join(carpB, ".cogo", "history", "nota-de-ana.jsonl")); err == nil {
		t.Error("b tiene el historial de la nota de a")
	}
	// Son dos procesos distintos.
	pa, pb := e.arr.de(ofA), e.arr.de(ofB)
	if len(pa) != 1 || len(pb) != 1 || pa[0].pid() == pb[0].pid() {
		t.Errorf("tenían que ser dos procesos separados: %v %v", pa, pb)
	}
}

// La auditoría de una oficina anota la IP real del cliente, no la 127.0.0.1 de la portería: el proceso de cada
// oficina confía en la portería (COGO_TRUSTED_PROXIES=127.0.0.1/32) y no en lo que mande el cliente.
func TestLaAuditoriaDeLaOficinaAnotaLaIPDelCliente(t *testing.T) {
	// La portería de esta prueba también está en loopback: se declara a sí misma proxy confiable, para que el
	// X-Forwarded-For de abajo haga de cliente real.
	antes := proxiesConfiables
	proxiesConfiables = leerCIDRs("127.0.0.1/32")
	t.Cleanup(func() { proxiesConfiables = antes })
	const a = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, a)
	msg := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"capture","arguments":{"type":"decision","id":"nota-ip","body":"Claim: la IP.\n"}}}`
	r := e.pedir(t, "POST", "/mcp", msg, "Authorization", "Bearer "+e.llav[a], "Content-Type", "application/json",
		"Accept", "application/json, text/event-stream", "Mcp-Protocol-Version", "2025-11-25", "X-Forwarded-For", "203.0.113.9")
	if r.Codigo != http.StatusOK {
		t.Fatalf("capture: %d: %s", r.Codigo, r.Cuerpo)
	}
	audit := archivoTexto(t, filepath.Join(e.dir, "oficinas", e.ofi[a], ".cogo", "audit.jsonl"))
	if !strings.Contains(audit, `"ip":"203.0.113.9"`) {
		t.Errorf("la auditoría de la oficina no anotó la IP del cliente: %s", audit)
	}
}

func TestProcesoSinSecreto401(t *testing.T) {
	const a = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, a)
	ofA := e.ofi[a]
	// Se prende la oficina con un pedido de verdad.
	if r := e.comoPersona(t, a, "GET", "/o/"+ofA+"/api/notes", ""); r.Codigo != 200 {
		t.Fatalf("GET notes: %d: %s", r.Codigo, r.Cuerpo)
	}
	direccion, secreto, ok := e.enc.Mirar(ofA)
	if !ok {
		t.Fatal("la oficina tendría que estar prendida")
	}
	directo := "http://" + direccion
	for _, c := range []struct{ metodo, ruta string }{{"GET", "/api/notes"}, {"GET", "/"}, {"POST", "/mcp"}, {"POST", "/api/parametros"}} {
		if r := pedirA(t, directo, c.metodo, c.ruta, `{}`); r.Codigo != http.StatusUnauthorized {
			t.Errorf("%s %s sin secreto: esperaba 401, dio %d", c.metodo, c.ruta, r.Codigo)
		}
		if r := pedirA(t, directo, c.metodo, c.ruta, `{}`, "X-Cogo-Secreto", "otro-secreto", "X-Cogo-Quien", "root", "X-Cogo-Titular", "1"); r.Codigo != http.StatusUnauthorized {
			t.Errorf("%s %s con un secreto equivocado: esperaba 401, dio %d", c.metodo, c.ruta, r.Codigo)
		}
	}
	// Control: con el secreto de verdad sí contesta (si no, el 401 de arriba no probaría nada).
	if r := pedirA(t, directo, "GET", "/api/notes", "", "X-Cogo-Secreto", secreto, "X-Cogo-Quien", "user:ana@x.com"); r.Codigo != 200 {
		t.Errorf("con el secreto correcto esperaba 200, dio %d: %s", r.Codigo, r.Cuerpo)
	}
}

func TestArrancadorRealSinSecretoEnLinea(t *testing.T) {
	const a = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, a)
	ofA := e.ofi[a]
	if r := e.comoPersona(t, a, "GET", "/o/"+ofA+"/api/notes", ""); r.Codigo != 200 {
		t.Fatalf("GET notes: %d", r.Codigo)
	}
	_, secreto, ok := e.enc.Mirar(ofA)
	if !ok || secreto == "" {
		t.Fatal("no hay secreto que mirar")
	}
	ps := e.arr.de(ofA)
	if len(ps) != 1 {
		t.Fatalf("esperaba un proceso, hay %d", len(ps))
	}
	linea := archivoTexto(t, fmt.Sprintf("/proc/%d/cmdline", ps[0].pid()))
	if !strings.Contains(linea, "--detras-de-porteria") {
		t.Fatalf("la línea de comandos no es la de una oficina: %q", linea)
	}
	if strings.Contains(linea, secreto) {
		t.Errorf("el secreto está en la línea de comandos del proceso: %q", linea)
	}
	// Va por el entorno (así lo lee el proceso): se ve en /proc/<pid>/environ, que sólo lee su mismo usuario.
	if env := archivoTexto(t, fmt.Sprintf("/proc/%d/environ", ps[0].pid())); !strings.Contains(env, "COGO_PORTERIA_SECRETO="+secreto) {
		t.Error("el secreto no llegó por el entorno")
	}
}

func TestNotaCitaOtraOficina(t *testing.T) {
	const a, b = "ana@x.com", "beto@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, a, b)
	ofA := e.ofi[a]

	// La nota de a, con un texto que no puede aparecer en ningún lado de b.
	const marca = "TEXTO-SOLO-DE-ANA-9137"
	if txt, esErr := e.herramienta(t, a, "capture", map[string]any{
		"type": "decision", "id": "privada-de-ana", "body": "Claim: " + marca + "\n",
	}); esErr {
		t.Fatalf("capture en a: %s", txt)
	}
	notaA := filepath.Join(e.dir, "oficinas", ofA, "privada-de-ana.md")
	if _, err := os.Stat(notaA); err != nil {
		t.Fatal(err)
	}

	// b la cita como evidencia por ruta y verifica.
	txt, esErr := e.herramienta(t, b, "capture", map[string]any{
		"type": "decision", "id": "cita-de-beto", "body": "Claim: beto dice que ana dijo algo.\n",
		"evidence": []map[string]string{{"kind": "file_read", "ref": notaA + ":1-5"}},
	})
	if esErr {
		t.Fatalf("capture en b: %s", txt)
	}
	// Control: la misma cita, pero a una nota de la propia oficina de b, sí cuenta.
	if txt, esErr := e.herramienta(t, b, "capture", map[string]any{
		"type": "decision", "id": "propia-de-beto", "body": "Claim: la nota propia de beto.\n",
	}); esErr {
		t.Fatalf("capture propia en b: %s", txt)
	}
	propia := filepath.Join(e.dir, "oficinas", e.ofi[b], "propia-de-beto.md")
	if txt, esErr := e.herramienta(t, b, "capture", map[string]any{
		"type": "decision", "id": "cita-propia", "body": "Claim: beto cita su propia nota.\n",
		"evidence": []map[string]string{{"kind": "file_read", "ref": propia + ":1-5"}},
	}); esErr {
		t.Fatalf("capture de la cita propia: %s", txt)
	}
	if ver, _ := e.herramienta(t, b, "verify", map[string]any{"id": "cita-propia"}); strings.HasPrefix(ver, "red ") {
		t.Fatalf("la cita a la propia oficina tendría que contar (si no, la prueba de abajo no prueba nada): %q", ver)
	}
	// La cita a la oficina de a no cuenta: la oficina de b no puede leer ahí, la prueba queda rota y la nota roja.
	if ver, _ := e.herramienta(t, b, "verify", map[string]any{"id": "cita-de-beto"}); !strings.HasPrefix(ver, "red ") {
		t.Errorf("la prueba tendría que quedar rota y la nota roja: %q", ver)
	}
	// La nota de b no tiene texto de a, ni siquiera lo que se leería de la ruta citada.
	notaB := archivoTexto(t, filepath.Join(e.dir, "oficinas", e.ofi[b], "cita-de-beto.md"))
	if strings.Contains(notaB, marca) {
		t.Errorf("la nota de b tiene texto de a:\n%s", notaB)
	}
	abierta, _ := e.herramienta(t, b, "open", map[string]any{"id": "cita-de-beto"})
	if strings.Contains(abierta, marca) {
		t.Errorf("abrir la nota de b muestra texto de a: %s", abierta)
	}
}

func TestSeApagaYVuelve(t *testing.T) {
	const a = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{Quieta: 2 * time.Second}, a)
	ofA := e.ofi[a]
	if r := e.comoPersona(t, a, "GET", "/o/"+ofA+"/api/notes", ""); r.Codigo != 200 {
		t.Fatalf("GET notes: %d: %s", r.Codigo, r.Cuerpo)
	}
	primero := e.arr.de(ofA)
	if len(primero) != 1 {
		t.Fatalf("esperaba un proceso, hay %d", len(primero))
	}
	viejo := primero[0].pid()

	// Pasados los 2 s sin pedidos, el reloj del edificio la apaga (acá se lo hace tocar a mano, sondeando).
	esperarHasta(t, 30*time.Second, "que la oficina quieta se apague", func() bool {
		e.enc.Revisar()
		prendida, _ := e.enc.Estado(ofA)
		return !prendida
	})
	select {
	case <-primero[0].Termino():
	default:
		t.Fatal("la oficina figura apagada pero su proceso no terminó")
	}
	if pidExiste(viejo) {
		t.Errorf("el proceso viejo (%d) quedó vivo o zombi", viejo)
	}

	// El pedido siguiente la vuelve a prender, con otro proceso, y contesta.
	if r := e.comoPersona(t, a, "GET", "/o/"+ofA+"/api/notes", ""); r.Codigo != 200 {
		t.Fatalf("después de apagada, GET notes: %d: %s", r.Codigo, r.Cuerpo)
	}
	todos := e.arr.de(ofA)
	if len(todos) != 2 {
		t.Fatalf("esperaba dos procesos en total, hay %d", len(todos))
	}
	if nuevo := todos[1].pid(); nuevo == viejo {
		t.Errorf("el pid no cambió (%d): no se apagó de verdad", nuevo)
	}
	if prendida, _ := e.enc.Estado(ofA); !prendida {
		t.Error("después del pedido la oficina tendría que estar prendida")
	}
}

func TestServidoBajoOficina(t *testing.T) {
	const a = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, a)
	ofA := e.ofi[a]
	base := "/o/" + ofA + "/"

	// El visor, servido por la oficina a través de la portería, cuelga de /o/<id>/.
	r := e.comoPersona(t, a, "GET", base, "")
	if r.Codigo != 200 {
		t.Fatalf("GET %s: %d: %s", base, r.Codigo, r.Cuerpo)
	}
	if !strings.Contains(r.Cuerpo, `<base href="`+base+`">`) {
		t.Errorf("el HTML del visor no tiene la base de la oficina %q:\n%.400s", base, r.Cuerpo)
	}
	// Sus pedidos son relativos (sin barra inicial): con esa base caen en /o/<id>/api/...
	js := e.comoPersona(t, a, "GET", base+"app.js", "")
	if js.Codigo != 200 {
		t.Fatalf("GET app.js: %d", js.Codigo)
	}
	for _, mala := range []string{`"/api/`, `'/api/`, "`/api/"} {
		if strings.Contains(js.Cuerpo, mala) {
			t.Errorf("app.js pide con una barra inicial (%s): se saldría de la oficina", mala)
		}
	}
	if !strings.Contains(js.Cuerpo, `"api/`) {
		t.Error("app.js no tiene pedidos relativos a api/")
	}
	// Y uno de esos caminos, resuelto contra la base, contesta 200 de la oficina.
	if c := e.comoPersona(t, a, "GET", base+"api/config", ""); c.Codigo != 200 {
		t.Errorf("GET %sapi/config: esperaba 200, dio %d: %s", base, c.Codigo, c.Cuerpo)
	}
	// Una persona de afuera no la ve.
	if c := e.pedir(t, "GET", base+"api/config", "", "X-Prueba-Persona", "otra@x.com"); c.Codigo == 200 {
		t.Errorf("alguien sin lugar en la oficina entró: %d", c.Codigo)
	}
}

// --- la Colmena y los encargos ---

// llamarMCP llama a una herramienta con el secreto de una llave (y cabeceras extra), por la portería de verdad.
func (e *edificioReal) llamarMCP(t *testing.T, secreto, nombre string, args map[string]any, cab ...string) (string, bool) {
	t.Helper()
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": nombre, "arguments": args},
	})
	cabs := append([]string{"Authorization", "Bearer " + secreto, "Content-Type", "application/json",
		"Accept", "application/json, text/event-stream", "Mcp-Protocol-Version", "2025-11-25"}, cab...)
	r := e.pedir(t, "POST", "/mcp", string(msg), cabs...)
	if r.Codigo != http.StatusOK {
		t.Fatalf("tools/call %s: esperaba 200, dio %d: %s", nombre, r.Codigo, r.Cuerpo)
	}
	cuerpo := r.Cuerpo
	for _, l := range strings.Split(cuerpo, "\n") {
		if d, ok := strings.CutPrefix(strings.TrimSpace(l), "data:"); ok && strings.Contains(d, `"result"`) {
			cuerpo = strings.TrimSpace(d)
			break
		}
	}
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &out); err != nil {
		t.Fatalf("tools/call %s: respuesta ilegible: %v: %s", nombre, err, r.Cuerpo)
	}
	var sb strings.Builder
	for _, c := range out.Result.Content {
		sb.WriteString(c.Text)
	}
	return sb.String(), out.Result.IsError
}

// idDeEncargo saca el número de "# Encargo #7 — ...".
func idDeEncargo(t *testing.T, texto string) int {
	t.Helper()
	i := strings.Index(texto, "# Encargo #")
	if i < 0 {
		t.Fatalf("no encuentro el encargo en: %s", texto)
	}
	var n int
	if _, err := fmt.Sscanf(texto[i:], "# Encargo #%d", &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// llaveDeAgente crea una llave por la API del hall, como la crea una persona.
func (e *edificioReal) llaveDeAgente(t *testing.T, correo, oficina, nombre, rol string, afuera bool) (secreto, id string) {
	t.Helper()
	cuerpo, _ := json.Marshal(map[string]any{"nombre": nombre, "rol": rol, "afuera": afuera})
	r := e.comoPersona(t, correo, "POST", "/edificio/api/oficinas/"+oficina+"/llaves", string(cuerpo))
	if r.Codigo != http.StatusCreated {
		t.Fatalf("crear llave %s: %d: %s", nombre, r.Codigo, r.Cuerpo)
	}
	var out struct {
		Secreto string `json:"secreto"`
		Llave   struct {
			ID string `json:"id"`
		} `json:"llave"`
	}
	if err := json.Unmarshal([]byte(r.Cuerpo), &out); err != nil {
		t.Fatal(err)
	}
	return out.Secreto, out.Llave.ID
}

func TestEncargoEnUnaCompartida(t *testing.T) {
	const ana = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, ana)
	o, err := e.ed.AbrirCompartida(ana, "Casa")
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := e.llaveDeAgente(t, ana, o.ID, "secretaria", "secretaria", true)
	exp, _ := e.llaveDeAgente(t, ana, o.ID, "experto", "experto", false)

	// La secretaria pide: lo de un agente que no es experto de la casa espera el OK de una persona.
	txt, esErr := e.llamarMCP(t, sec, "encargo", map[string]any{"accion": "crear", "titulo": "Revisar el informe",
		"pedido": "Mirá el informe de ventas y decime qué falta.", "para": "rol:experto"})
	if esErr || !strings.Contains(txt, "state: espera_ok") {
		t.Fatalf("crear: esperaba espera_ok, dio (error=%v): %s", esErr, txt)
	}
	n := idDeEncargo(t, txt)

	// Mientras espera, nadie lo puede tomar.
	if txt, esErr := e.llamarMCP(t, exp, "encargo", map[string]any{"accion": "tomar", "id": n}); !esErr {
		t.Fatalf("tomar sin OK tenía que fallar: %s", txt)
	}

	// Una llave no entra a la API de las personas; la titular sí y lo aprueba.
	if r := e.pedir(t, "GET", "/o/"+o.ID+"/api/encargos", "", "Authorization", "Bearer "+sec); r.Codigo != http.StatusForbidden && r.Codigo != http.StatusUnauthorized {
		t.Errorf("una llave en la API de encargos: esperaba 401/403, dio %d: %s", r.Codigo, r.Cuerpo)
	}
	r := e.comoPersona(t, ana, "POST", fmt.Sprintf("/o/%s/api/encargos/%d/aprobar", o.ID, n), "{}")
	if r.Codigo != http.StatusOK {
		t.Fatalf("aprobar: %d: %s", r.Codigo, r.Cuerpo)
	}

	for _, paso := range []struct {
		llave  string
		args   map[string]any
		estado string
	}{
		{exp, map[string]any{"accion": "tomar", "id": n}, "state: en_curso"},
		{exp, map[string]any{"accion": "entregar", "id": n, "resultado": "Falta el total de marzo."}, "state: entregado"},
		{sec, map[string]any{"accion": "aceptar", "id": n}, "state: hecho"},
	} {
		txt, esErr := e.llamarMCP(t, paso.llave, "encargo", paso.args)
		if esErr || !strings.Contains(txt, paso.estado) {
			t.Fatalf("%v: esperaba %q (error=%v): %s", paso.args["accion"], paso.estado, esErr, txt)
		}
	}
}

func TestAgentesEnElHall(t *testing.T) {
	const ana = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, ana)
	oficina := e.ofi[ana]
	secreto, id := e.llaveDeAgente(t, ana, oficina, "mi-agente", "experto", false)
	if _, esErr := e.llamarMCP(t, secreto, "recall", map[string]any{"query": "algo"}, "User-Agent", "claude-code/2.1"); esErr {
		t.Log("recall dio error de herramienta (no importa para la actividad)")
	}
	r := e.comoPersona(t, ana, "GET", "/edificio/api/oficinas/"+oficina+"/llaves", "")
	if r.Codigo != http.StatusOK {
		t.Fatalf("listar llaves: %d: %s", r.Codigo, r.Cuerpo)
	}
	var crudo struct {
		Llaves []map[string]any `json:"llaves"`
	}
	if err := json.Unmarshal([]byte(r.Cuerpo), &crudo); err != nil {
		t.Fatal(err)
	}
	var vista map[string]any
	for _, l := range crudo.Llaves {
		if l["id"] == id {
			vista = l
		}
	}
	if vista == nil {
		t.Fatalf("la llave %s no aparece en el hall: %s", id, r.Cuerpo)
	}
	if vista["estado"] != "activo" {
		t.Errorf("estado: esperaba activo, dio %v", vista["estado"])
	}
	if p, _ := vista["programa"].(string); !strings.HasPrefix(p, "claude-code") {
		t.Errorf("programa: %v", vista["programa"])
	}
	if p, _ := vista["programa_legible"].(string); p == "" {
		t.Errorf("programa_legible vacío")
	}
	if vista["ultima_herramienta"] != "recall" || vista["rol"] != "experto" {
		t.Errorf("herramienta/rol: %v / %v", vista["ultima_herramienta"], vista["rol"])
	}
}

func TestRolFalsoNoPasa(t *testing.T) {
	const ana = "ana@x.com"
	e := nuevoEdificioReal(t, edificio.OpcionesEncargado{}, ana)
	oficina := e.ofi[ana]
	// Una llave sin rol (como las de antes de la 0.4.0) que se declara experta y "de la casa" por sus cabeceras.
	secreto, _, err := e.ed.CrearLlave(ana, oficina, "sin-rol", edificio.OpcionesLlave{})
	if err != nil {
		t.Fatal(err)
	}
	txt, esErr := e.llamarMCP(t, secreto, "encargo", map[string]any{"accion": "crear", "titulo": "Algo", "pedido": "Hacé algo.", "para": "cualquiera"},
		"X-Cogo-Rol", "experto", "X-Cogo-Afuera", "false", "X-Cogo-Quien", "token:otra")
	if esErr || !strings.Contains(txt, "state: espera_ok") {
		t.Fatalf("lo que pide una llave sin rol tenía que esperar OK (error=%v): %s", esErr, txt)
	}
	if !strings.Contains(txt, "token:sin-rol") {
		t.Errorf("el pedido tenía que ir a nombre de la llave y no de lo que dijo el cliente: %s", txt)
	}
	// Una llave con rol no entra a la API de las personas.
	sec, _ := e.llaveDeAgente(t, ana, oficina, "secre", "secretaria", true)
	for _, ruta := range []string{"/o/" + oficina + "/api/encargos", "/o/" + oficina + "/api/encargos/1/aprobar"} {
		for _, m := range []string{"GET", "POST"} {
			r := e.pedir(t, m, ruta, "{}", "Authorization", "Bearer "+sec, "Content-Type", "application/json")
			if r.Codigo != http.StatusForbidden && r.Codigo != http.StatusUnauthorized {
				t.Errorf("%s %s con llave: esperaba 401/403, dio %d", m, ruta, r.Codigo)
			}
		}
	}
}
