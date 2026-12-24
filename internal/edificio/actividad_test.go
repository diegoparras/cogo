package edificio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func conLecturas(e *Edificio) { e.HerramientasDeLectura([]string{"recall", "search", "open", "pack"}) }

func TestEstadoDeBordes(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	_, l := crear(t, e, "ana@x.com", "ana", "agente")
	if got := e.EstadoDe(l, r.ahora()).Estado; got != "nunca" {
		t.Fatalf("sin uso: %q", got)
	}
	e.AnotarUso(l.ID, "", "")
	casos := []struct {
		pasa time.Duration
		want string
	}{{9 * time.Minute, "activo"}, {11 * time.Minute, "reciente"}, {23 * time.Hour, "reciente"}, {25 * time.Hour, "dormido"}}
	base := r.ahora()
	for _, c := range casos {
		if got := e.EstadoDe(l, base.Add(c.pasa)).Estado; got != c.want {
			t.Errorf("a los %v: %q, quería %q", c.pasa, got, c.want)
		}
	}
}

func TestEscribiendoSoloSiActivoYEscribe(t *testing.T) {
	e, r, _ := nuevo(t)
	conLecturas(e)
	persona(t, e, "ana@x.com")
	_, l := crear(t, e, "ana@x.com", "ana", "agente")
	e.AnotarUso(l.ID, "", "capture")
	if !e.EstadoDe(l, r.ahora().Add(2*time.Minute)).Escribiendo {
		t.Error("capture hace 2 min tendría que figurar escribiendo")
	}
	if e.EstadoDe(l, r.ahora().Add(2*time.Hour)).Escribiendo {
		t.Error("capture hace 2 h no es escribir")
	}
	e.AnotarUso(l.ID, "", "recall")
	if e.EstadoDe(l, r.ahora().Add(2*time.Minute)).Escribiendo {
		t.Error("recall es de lectura")
	}
}

func TestBajarActividadUnaEscritura(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	_, l1 := crear(t, e, "ana@x.com", "ana", "uno")
	_, l2 := crear(t, e, "ana@x.com", "ana", "dos")
	e.AnotarUso(l1.ID, "Claude Code", "capture")
	e.AnotarUso(l2.ID, "", "")
	var rutas []string
	orig := escribir
	escribir = func(ruta string, b []byte, m os.FileMode) error {
		rutas = append(rutas, filepath.Base(ruta))
		return orig(ruta, b, m)
	}
	defer func() { escribir = orig }()
	r.pasan(time.Minute)
	if err := e.BajarActividad(); err != nil {
		t.Fatal(err)
	}
	if len(rutas) != 1 || rutas[0] != "llaves.json" {
		t.Fatalf("esperaba una sola escritura de llaves.json: %v", rutas)
	}
	e2, _ := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	for _, l := range e2.LlavesDe("ana") {
		if l.UltimoUso == "" {
			t.Errorf("%s sin hora", l.Nombre)
		}
		if l.ID == l1.ID && (l.Programa != "Claude Code" || l.UltimaHerramienta != "capture") {
			t.Errorf("faltan programa y herramienta: %+v", l)
		}
		if l.ID == l2.ID && (l.Programa != "" || l.UltimaHerramienta != "") {
			t.Errorf("lo vacío no inventa nada: %+v", l)
		}
	}
	// Ya bajado: otra vez, nada.
	rutas = nil
	if err := e.BajarActividad(); err != nil || len(rutas) != 0 {
		t.Fatalf("sin nada nuevo no escribe: %v %v", err, rutas)
	}
}

func TestBajarActividadSinNadaNoEscribe(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	crear(t, e, "ana@x.com", "ana", "uno")
	n := 0
	orig := escribir
	escribir = func(string, []byte, os.FileMode) error { n++; return nil }
	defer func() { escribir = orig }()
	if err := e.BajarActividad(); err != nil || n != 0 {
		t.Fatalf("no tendría que escribir: %v %d", err, n)
	}
}

func TestReinicioNadieActivo(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	_, l := crear(t, e, "ana@x.com", "ana", "agente")
	e.AnotarUso(l.ID, "", "capture")
	r.pasan(2 * time.Minute)
	if err := e.BajarActividad(); err != nil {
		t.Fatal(err)
	}
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}, Ahora: r.ahora})
	if err != nil {
		t.Fatal(err)
	}
	l2 := e2.LlavesDe("ana")[0]
	if l2.UltimoUso == "" {
		t.Fatal("la hora tendría que haber bajado")
	}
	if got := e2.EstadoDe(l2, r.ahora()).Estado; got != "reciente" {
		t.Fatalf("después de reiniciar: %q, quería reciente", got)
	}
}

func TestAnotarUsoLimpiaElPrograma(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	_, l := crear(t, e, "ana@x.com", "ana", "agente")
	e.AnotarUso(l.ID, "  Mal\x00\x1b[31mo\n"+strings.Repeat("é", 200), "")
	p := e.ActividadDe(l).Programa
	if strings.ContainsAny(p, "\x00\x1b\n") || len([]rune(p)) > 120 || !strings.HasPrefix(p, "Mal") {
		t.Fatalf("programa sin limpiar: %q", p)
	}
	e.AnotarUso(l.ID, "   ", "")
	if e.ActividadDe(l).Programa != p {
		t.Fatal("un programa vacío no borra el conocido")
	}
}

func TestEscribiendoUsaLaHoraDeLaHerramienta(t *testing.T) {
	e, r, _ := nuevo(t)
	conLecturas(e)
	persona(t, e, "ana@x.com")
	_, l := crear(t, e, "ana@x.com", "ana", "agente")
	e.AnotarUso(l.ID, "", "capture")
	r.pasan(time.Hour)
	e.AnotarUso(l.ID, "", "") // un pedido sin herramienta (un ping) no renueva la herramienta
	st := e.EstadoDe(l, r.ahora())
	if st.Estado != "activo" || st.Escribiendo {
		t.Fatalf("capture de hace 1 h y ping de ahora: %+v, quería activo sin escribir", st)
	}
	e.AnotarUso(l.ID, "", "capture")
	if !e.EstadoDe(l, r.ahora()).Escribiendo {
		t.Fatal("capture de ahora tiene que figurar escribiendo")
	}
}

func TestLimpiarProgramaSacaCaracteresDeFormato(t *testing.T) {
	got := limpiarPrograma("Cla\u202eude\u200b Code\ufeff")
	if got != "Claude Code" {
		t.Fatalf("quedó %q", got)
	}
}
