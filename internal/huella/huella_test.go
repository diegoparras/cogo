package huella

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// reloj es la hora de mentira de las pruebas: arranca el 1/6/2026 al mediodía.
type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func nuevoReloj() *reloj { return &reloj{t: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)} }

func (r *reloj) ahora() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.t
}

func (r *reloj) pasar(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.t = r.t.Add(d)
}

const dia = 24 * time.Hour

func libroDePrueba(t *testing.T) (*Libro, *reloj, string) {
	t.Helper()
	dir, r := t.TempDir(), nuevoReloj()
	return Abrir(dir, r.ahora), r, dir
}

func nacer(id string) Huella {
	return Huella{Accion: "nacer", ID: id, Fecha: "2026-05-30", Origen: "human", Tipo: "nota"}
}

func anotar(t *testing.T, l *Libro, quien string, hs ...Huella) int {
	t.Helper()
	n, rech, err := l.Anotar(quien, hs)
	if err != nil || len(rech) != 0 {
		t.Fatalf("anotar: %v, rechazadas %v", err, rech)
	}
	return n
}

func archivo(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".cogo", "huellas.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func TestValidar(t *testing.T) {
	buena := nacer("nota:abc-1_Z")
	buena.Prueba = "secretaria://evidencia/correo:abc"
	if err := buena.Validar(); err != nil {
		t.Fatalf("la buena: %v", err)
	}
	if err := (Huella{Accion: "quitar", ID: "nota:1"}).Validar(); err != nil {
		t.Fatalf("quitar sólo necesita el id: %v", err)
	}
	casos := map[string]func(*Huella){
		"acción":             func(h *Huella) { h.Accion = "borrar" },
		"id con espacio":     func(h *Huella) { h.ID = "nota:hola mundo" },
		"id sin prefijo":     func(h *Huella) { h.ID = "abc" },
		"id de 81":           func(h *Huella) { h.ID = "nota:" + strings.Repeat("a", 81) },
		"prefijo de 21":      func(h *Huella) { h.ID = strings.Repeat("a", 21) + ":1" },
		"id con renglón":     func(h *Huella) { h.ID = "nota:1\n" },
		"fecha al revés":     func(h *Huella) { h.Fecha = "30-05-2026" },
		"fecha imposible":    func(h *Huella) { h.Fecha = "2026-02-30" },
		"sin fecha":          func(h *Huella) { h.Fecha = "" },
		"origen":             func(h *Huella) { h.Origen = "robot" },
		"texto en tipo":      func(h *Huella) { h.Tipo = "la clave es 1234" },
		"sin tipo":           func(h *Huella) { h.Tipo = "" },
		"prueba https":       func(h *Huella) { h.Prueba = "https://ejemplo.test/a" },
		"prueba con texto":   func(h *Huella) { h.Prueba = "secretaria://evidencia/un texto" },
		"prueba sin prefijo": func(h *Huella) { h.Prueba = "secretaria://evidencia/abc" },
	}
	for nombre, romper := range casos {
		h := buena
		romper(&h)
		if h.Validar() == nil {
			t.Errorf("%s: pasó", nombre)
		}
	}
}

func TestLoRechazadoNoSeGuarda(t *testing.T) {
	l, _, dir := libroDePrueba(t)
	mala := nacer("nota:2")
	mala.Tipo = "secreto muy largo"
	n, rech, err := l.Anotar("a", []Huella{nacer("nota:1"), mala, nacer("nota:3")})
	if err != nil || n != 2 {
		t.Fatalf("guardadas %d, %v", n, err)
	}
	if len(rech) != 1 || rech[0] != (Rechazo{Indice: 1, Motivo: "forma"}) {
		t.Fatalf("rechazadas %v", rech)
	}
	if s := archivo(t, dir); strings.Contains(s, "secreto") || strings.Contains(s, "nota:2") {
		t.Fatalf("quedó lo rechazado: %s", s)
	}
}

func TestDeUnaACien(t *testing.T) {
	l, _, _ := libroDePrueba(t)
	for _, n := range []int{0, 101} {
		if _, _, err := l.Anotar("a", make([]Huella, n)); err == nil {
			t.Errorf("anotar %d: sin error", n)
		}
		if _, err := l.Estados("a", make([]string, n), Opciones{}); err == nil {
			t.Errorf("estado de %d: sin error", n)
		}
	}
}

func TestRepetirNoAgranda(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	anotar(t, l, "a", nacer("nota:1"))
	antes := archivo(t, dir)
	r.pasar(time.Hour)
	if n := anotar(t, l, "a", nacer("nota:1"), nacer("nota:1"), Huella{Accion: "quitar", ID: "nota:no"}); n != 3 {
		t.Fatalf("guardadas %d", n)
	}
	if archivo(t, dir) != antes {
		t.Fatal("el archivo creció")
	}
}

func TestPendientesYPruebas(t *testing.T) {
	l, r, _ := libroDePrueba(t)
	con := nacer("nota:1")
	con.Prueba = "secretaria://evidencia/correo:1"
	otra := nacer("nota:2")
	otra.Prueba = con.Prueba
	anotar(t, l, "a", con, otra, nacer("nota:3"))
	ids := []string{"nota:1", "nota:2", "nota:3", "nota:4"}

	if got := l.Pendientes("a", ids, dia); len(got) != 1 || got[0] != "correo:1" {
		t.Fatalf("pendientes %v", got)
	}
	if got := l.Pendientes("b", ids, dia); len(got) != 0 {
		t.Fatalf("de otra llave %v", got)
	}
	if err := l.AnotarPrueba("a", "correo:1", Prueba{Existe: true}); err != nil {
		t.Fatal(err)
	}
	if got := l.Pendientes("a", ids, dia); len(got) != 0 {
		t.Fatalf("recién comprobada %v", got)
	}
	r.pasar(dia + time.Minute)
	if got := l.Pendientes("a", ids, dia); len(got) != 1 {
		t.Fatalf("al otro día %v", got)
	}
	if err := l.AnotarPrueba("a", "un texto cualquiera", Prueba{}); err == nil {
		t.Fatal("aceptó una referencia sin forma")
	}
}

func TestReabrirDaLoMismo(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	con := nacer("nota:1")
	con.Prueba = "secretaria://evidencia/correo:1"
	anotar(t, l, "a", con, nacer("nota:2"))
	anotar(t, l, "a", Huella{Accion: "contradecir", ID: "nota:2", Fecha: "2026-05-30", Origen: "human", Tipo: "nota"})
	if err := l.AnotarPrueba("a", "correo:1", Prueba{Existe: true, DeLaPersona: true}); err != nil {
		t.Fatal(err)
	}
	ids := []string{"nota:1", "nota:2"}
	r.pasar(2 * time.Minute)
	estados(t, l, "a", ids, Opciones{VentanaDias: 90})
	r.pasar(2 * time.Minute)
	antes := estados(t, l, "a", ids, Opciones{VentanaDias: 90})
	r.pasar(2 * time.Minute)

	despues := estados(t, Abrir(dir, r.ahora), "a", ids, Opciones{VentanaDias: 90})
	for i := range antes {
		if antes[i].Color != despues[i].Color || antes[i].Razon != despues[i].Razon {
			t.Errorf("%s: %+v / %+v", ids[i], antes[i], despues[i])
		}
	}
	if despues[0].Consultada != "2026-06-01T12:04:00Z" {
		t.Errorf("consultada %q", despues[0].Consultada)
	}
}

func TestVeCambiosDeAfuera(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	anotar(t, l, "a", nacer("nota:1"))
	anotar(t, Abrir(dir, r.ahora), "a", nacer("nota:2"))
	if e := estados(t, l, "a", []string{"nota:2"}, Opciones{}); !e[0].Conocida {
		t.Fatal("no releyó el archivo")
	}
}

func TestCompartido(t *testing.T) {
	dir := t.TempDir()
	if Compartido(dir) != Compartido(dir+string(filepath.Separator)+".") {
		t.Fatal("dos libros para la misma carpeta")
	}
}

func TestVerificar(t *testing.T) {
	l, _, dir := libroDePrueba(t)
	if err := l.Verificar(); err != nil {
		t.Fatalf("vacío: %v", err)
	}
	anotar(t, l, "a", nacer("nota:1"), nacer("nota:2"))
	anotar(t, l, "a", nacer("nota:3"))
	if err := l.Verificar(); err != nil {
		t.Fatalf("sano: %v", err)
	}
	ruta := filepath.Join(dir, ".cogo", "huellas.jsonl")
	sano := archivo(t, dir)

	os.WriteFile(ruta, []byte(strings.Replace(sano, "nota:2", "nota:9", 1)), 0o600)
	if Abrir(dir, nil).Verificar() == nil {
		t.Fatal("no vio la línea cambiada")
	}

	lineas := strings.SplitAfter(sano, "\n")
	os.WriteFile(ruta, []byte(lineas[0]+"basura\n"+lineas[1]+lineas[2]), 0o600)
	roto := Abrir(dir, nil)
	if roto.Verificar() == nil {
		t.Fatal("no vio la basura en el medio")
	}
	if e := estados(t, roto, "a", []string{"nota:3"}, Opciones{}); !e[0].Conocida {
		t.Fatal("una línea rota impidió leer")
	}
}

func TestLineaCortadaAlFinal(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	anotar(t, l, "a", nacer("nota:1"))
	ruta := filepath.Join(dir, ".cogo", "huellas.jsonl")
	os.WriteFile(ruta, []byte(archivo(t, dir)+`{"cuando":"2026-06-`), 0o600)

	l = Abrir(dir, r.ahora)
	if err := l.Verificar(); err != nil {
		t.Fatalf("un corte de luz no rompe la cadena: %v", err)
	}
	anotar(t, l, "a", nacer("nota:2"))
	if err := Abrir(dir, r.ahora).Verificar(); err != nil {
		t.Fatalf("después de seguir escribiendo: %v", err)
	}
	for _, e := range estados(t, Abrir(dir, r.ahora), "a", []string{"nota:1", "nota:2"}, Opciones{}) {
		if !e.Conocida {
			t.Errorf("se perdió %s", e.ID)
		}
	}
}

func TestMuchosALaVez(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := fmt.Sprintf("nota:%d", i)
			h := nacer(id)
			h.Prueba = "secretaria://evidencia/" + id
			if _, _, err := l.Anotar("a", []Huella{h}); err != nil {
				t.Error(err)
			}
			if _, err := l.Estados("a", []string{id}, Opciones{}); err != nil {
				t.Error(err)
			}
			l.Pendientes("a", []string{id}, dia)
			if err := l.AnotarPrueba("a", id, Prueba{Existe: true}); err != nil {
				t.Error(err)
			}
			r.pasar(time.Second)
			l.Resumen(nil)
		}()
	}
	wg.Wait()
	if err := l.Verificar(); err != nil {
		t.Fatal(err)
	}
	if n := Abrir(dir, r.ahora).Resumen(nil)["a"].Total; n != 100 {
		t.Fatalf("quedaron %d", n)
	}
}

func TestVeinteMil(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	lote := make([]Huella, 100)
	for i := range 200 {
		for k := range lote {
			lote[k] = nacer(fmt.Sprintf("nota:%d", i*100+k))
		}
		anotar(t, l, "a", lote...)
	}
	ids := make([]string, 100)
	for i := range ids {
		ids[i] = fmt.Sprintf("nota:%d", i*200)
	}
	l = Abrir(dir, r.ahora)
	estados(t, l, "a", ids, Opciones{}) // la primera pliega el archivo
	// El mejor de cinco: la máquina de pruebas puede estar ocupada.
	mejor := time.Hour
	for range 5 {
		ini := time.Now()
		estados(t, l, "a", ids, Opciones{})
		mejor = min(mejor, time.Since(ini))
	}
	if mejor > 50*time.Millisecond {
		t.Fatalf("Estados de 100 entre 20.000 tardó %v", mejor)
	}
}
