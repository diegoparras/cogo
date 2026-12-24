package edificio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// trio arma tres oficinas personales (ana, bea, caro) y una compartida «Equipo» con Ana de titular y Luis de miembro.
func trio(t *testing.T, e *Edificio) string {
	t.Helper()
	persona(t, e, "bea@x.com")
	persona(t, e, "caro@x.com")
	return equipoDe(t, e)
}

func TestVinculoLoAceptaLaOtra(t *testing.T) {
	e, _, dir := nuevo(t)
	trio(t, e)
	v, err := e.ProponerVinculo("ana@x.com", "ana", "bea")
	if err != nil {
		t.Fatal(err)
	}
	if v.Estado != "propuesto" || v.A != "ana" || v.B != "bea" || v.PropuestoPor != "ana@x.com" || v.ID == "" || v.El == "" {
		t.Fatalf("vínculo: %+v", v)
	}
	// Quien propuso no lo acepta, ni una persona de afuera.
	if err := e.ResponderVinculo("ana@x.com", v.ID, true); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("la que propuso no acepta: %v", err)
	}
	if err := e.ResponderVinculo("caro@x.com", v.ID, true); !errors.Is(err, ErrVinculoNoExiste) {
		t.Fatalf("una ajena no se entera de que existe: %v", err)
	}
	if err := e.ResponderVinculo("bea@x.com", v.ID, true); err != nil {
		t.Fatal(err)
	}
	got := e.VinculosDe("bea")
	if len(got) != 1 || got[0].Estado != "activo" || got[0].RespondidoPor != "bea@x.com" {
		t.Fatalf("después de aceptar: %+v", got)
	}
	// Ya respondido: no se responde otra vez.
	if err := e.ResponderVinculo("bea@x.com", v.ID, false); !errors.Is(err, ErrVinculoEstado) {
		t.Fatalf("esperaba ErrVinculoEstado: %v", err)
	}
	// Queda en disco y en la auditoría.
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if g := e2.VinculosDe("ana"); len(g) != 1 || g[0].Estado != "activo" {
		t.Fatalf("reabierto: %+v", g)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl"))
	for _, que := range []string{"vinculo.proponer", "vinculo.aceptar"} {
		if !strings.Contains(string(a), que) {
			t.Errorf("falta %q en la auditoría", que)
		}
	}
}

func TestVinculoRechazado(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	v, _ := e.ProponerVinculo("ana@x.com", "ana", "bea")
	if err := e.ResponderVinculo("bea@x.com", v.ID, false); err != nil {
		t.Fatal(err)
	}
	if g := e.VinculosDe("ana"); len(g) != 1 || g[0].Estado != "rechazado" || g[0].RespondidoPor != "bea@x.com" {
		t.Fatalf("rechazado: %+v", g)
	}
	// Rechazado no bloquea una propuesta nueva.
	if _, err := e.ProponerVinculo("bea@x.com", "bea", "ana"); err != nil {
		t.Fatalf("después de rechazar se puede volver a proponer: %v", err)
	}
	// Y lo rechazado no se corta.
	if err := e.CortarVinculo("ana@x.com", v.ID); !errors.Is(err, ErrVinculoEstado) {
		t.Fatalf("esperaba ErrVinculoEstado: %v", err)
	}
}

func TestVinculoMiembroNoPropone(t *testing.T) {
	e, _, _ := nuevo(t)
	eq := trio(t, e)
	// Luis es miembro de Equipo, no titular.
	if _, err := e.ProponerVinculo("luis@x.com", eq, "bea"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro no propone: %v", err)
	}
	// Tampoco desde una oficina ajena ni desde una que no existe: mismo error.
	if _, err := e.ProponerVinculo("caro@x.com", "ana", "bea"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("desde una oficina ajena: %v", err)
	}
	if _, err := e.ProponerVinculo("ana@x.com", "no-existe", "bea"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("desde una que no existe: %v", err)
	}
	// Un miembro de B tampoco acepta; una titular de B sí.
	v, err := e.ProponerVinculo("bea@x.com", "bea", eq)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ResponderVinculo("luis@x.com", v.ID, true); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro de B no acepta: %v", err)
	}
	if err := e.ResponderVinculo("ana@x.com", v.ID, true); err != nil {
		t.Fatalf("una titular de B acepta: %v", err)
	}
}

func TestVinculoCortaCualquiera(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	for _, quien := range []string{"ana@x.com", "bea@x.com"} {
		v, err := e.ProponerVinculo("ana@x.com", "ana", "bea")
		if err != nil {
			t.Fatal(err)
		}
		if err := e.ResponderVinculo("bea@x.com", v.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := e.CortarVinculo("caro@x.com", v.ID); !errors.Is(err, ErrVinculoNoExiste) {
			t.Fatalf("una ajena no corta ni se entera: %v", err)
		}
		if err := e.CortarVinculo(quien, v.ID); err != nil {
			t.Fatalf("%s corta: %v", quien, err)
		}
		g := e.VinculosDe("ana")
		if ult := g[len(g)-1]; ult.ID != v.ID || ult.Estado != "cortado" || ult.RespondidoPor != quien {
			t.Fatalf("cortado: %+v", ult)
		}
		if err := e.CortarVinculo(quien, v.ID); !errors.Is(err, ErrVinculoEstado) {
			t.Fatalf("cortar dos veces: %v", err)
		}
	}
	// Una propuesta todavía sin aceptar la puede retirar quien la hizo.
	v, _ := e.ProponerVinculo("bea@x.com", "bea", "ana")
	if err := e.CortarVinculo("bea@x.com", v.ID); err != nil {
		t.Fatal(err)
	}
}

func TestVinculoMiembroNoCorta(t *testing.T) {
	e, _, _ := nuevo(t)
	eq := trio(t, e)
	v, _ := e.ProponerVinculo("ana@x.com", eq, "bea")
	if err := e.ResponderVinculo("bea@x.com", v.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.CortarVinculo("luis@x.com", v.ID); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro no corta: %v", err)
	}
	if g := e.VinculosDe("bea"); len(g) != 1 || g[0].Estado != "activo" {
		t.Fatalf("sigue activo: %+v", g)
	}
}

func TestCadaUnaVeLosSuyos(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	v, _ := e.ProponerVinculo("ana@x.com", "ana", "bea")
	if g := e.VinculosDe("ana"); len(g) != 1 || g[0].ID != v.ID {
		t.Fatalf("ana: %+v", g)
	}
	if g := e.VinculosDe("bea"); len(g) != 1 || g[0].ID != v.ID {
		t.Fatalf("bea: %+v", g)
	}
	if g := e.VinculosDe("caro"); len(g) != 0 || g == nil {
		t.Fatalf("caro no ve el de ana y bea: %+v", g)
	}
	if g := e.VinculosDe("../x"); len(g) != 0 {
		t.Fatalf("id inválido: %+v", g)
	}
	if g := e.Vinculos(); len(g) != 1 {
		t.Fatalf("quien administra ve todos: %+v", g)
	}
	// Lo devuelto es una copia.
	e.Vinculos()[0].Estado = "roto"
	if e.Vinculos()[0].Estado != "propuesto" {
		t.Fatal("Vinculos tiene que devolver una copia")
	}
}

func TestVinculoDuplicado(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	v, err := e.ProponerVinculo("ana@x.com", "ana", "bea")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProponerVinculo("bea@x.com", "bea", "ana"); !errors.Is(err, ErrVinculoYaExiste) {
		t.Fatalf("B→A con A→B propuesto: %v", err)
	}
	if _, err := e.ProponerVinculo("ana@x.com", "ana", "bea"); !errors.Is(err, ErrVinculoYaExiste) {
		t.Fatalf("A→B repetido: %v", err)
	}
	// Tampoco con el vínculo ya activo.
	if err := e.ResponderVinculo("bea@x.com", v.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProponerVinculo("bea@x.com", "bea", "ana"); !errors.Is(err, ErrVinculoYaExiste) {
		t.Fatalf("con el activo: %v", err)
	}
	// Cortado, se puede volver a empezar.
	if err := e.CortarVinculo("bea@x.com", v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProponerVinculo("bea@x.com", "bea", "ana"); err != nil {
		t.Fatalf("después de cortar: %v", err)
	}
}

func TestVinculoDuplicadoConcurrente(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				_, err = e.ProponerVinculo("ana@x.com", "ana", "bea")
			} else {
				_, err = e.ProponerVinculo("bea@x.com", "bea", "ana")
			}
			if err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			} else if !errors.Is(err, ErrVinculoYaExiste) {
				t.Errorf("error inesperado: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 || len(e.Vinculos()) != 1 {
		t.Fatalf("tenía que quedar una sola: ok=%d vínculos=%+v", ok, e.Vinculos())
	}
}

func TestVinculoConsigoMisma(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	if _, err := e.ProponerVinculo("ana@x.com", "ana", "ana"); !errors.Is(err, ErrVinculoConsigoMisma) {
		t.Fatalf("esperaba ErrVinculoConsigoMisma: %v", err)
	}
	if len(e.Vinculos()) != 0 {
		t.Fatal("no tenía que quedar nada")
	}
}

func TestVinculoAOficinaQueNoExiste(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	for _, hacia := range []string{"no-existe", "../x", ""} {
		if _, err := e.ProponerVinculo("ana@x.com", "ana", hacia); !errors.Is(err, ErrNoExiste) {
			t.Fatalf("hacia %q: esperaba ErrNoExiste: %v", hacia, err)
		}
	}
	// Una cerrada se ve igual que una que no existe.
	c, _ := e.AbrirCompartida("caro@x.com", "Sola")
	if err := e.Irse("caro@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProponerVinculo("ana@x.com", "ana", c.ID); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("hacia una cerrada: %v", err)
	}
	if len(e.Vinculos()) != 0 {
		t.Fatal("no tenía que quedar nada")
	}
}

func TestCerrarCortaVinculos(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "bea@x.com")
	c, err := e.AbrirCompartida("ana@x.com", "Sola")
	if err != nil {
		t.Fatal(err)
	}
	activo, _ := e.ProponerVinculo("ana@x.com", c.ID, "bea")
	if err := e.ResponderVinculo("bea@x.com", activo.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProponerVinculo("bea@x.com", "bea", "ana"); err != nil {
		t.Fatal(err)
	}
	prop2, err := e.ProponerVinculo("ana@x.com", "ana", c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Irse("ana@x.com", c.ID); err != nil { // sola: irse es cerrarla
		t.Fatal(err)
	}
	for _, v := range e.Vinculos() {
		switch v.ID {
		case activo.ID, prop2.ID:
			if v.Estado != "cortado" || v.RespondidoPor != "ana@x.com" {
				t.Errorf("tenía que quedar cortado: %+v", v)
			}
		default:
			if v.Estado != "propuesto" {
				t.Errorf("un vínculo ajeno al cierre no se toca: %+v", v)
			}
		}
	}
	if g := e.VinculosDe("bea"); len(g) != 2 {
		t.Fatalf("bea conserva el historial: %+v", g)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl"))
	if n := strings.Count(string(a), "vinculo.cortar"); n != 2 {
		t.Errorf("esperaba 2 cortes en la auditoría, hay %d", n)
	}
}

func TestSacarPersonaCortaSusVinculos(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	v, _ := e.ProponerVinculo("ana@x.com", "ana", "bea")
	if err := e.ResponderVinculo("bea@x.com", v.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.SacarPersona("diego@x.com", "ana@x.com"); err != nil { // cierra su personal
		t.Fatal(err)
	}
	if g := e.VinculosDe("bea"); len(g) != 1 || g[0].Estado != "cortado" || g[0].RespondidoPor != "diego@x.com" {
		t.Fatalf("cortado al sacarla: %+v", g)
	}
}

func TestVencerSacaLosVinculosDeLasBorradas(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "bea@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Efimera")
	if _, err := e.ProponerVinculo("ana@x.com", c.ID, "bea"); err != nil {
		t.Fatal(err)
	}
	if err := e.Irse("ana@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	r.pasan(31 * 24 * time.Hour)
	if b, err := e.Vencer(); err != nil || len(b) != 1 || b[0] != c.ID {
		t.Fatalf("vencer: %v %v", b, err)
	}
	if g := e.Vinculos(); len(g) != 0 {
		t.Fatalf("los vínculos de la borrada tienen que irse: %+v", g)
	}
	// Un id reusado no hereda vínculos viejos.
	n, _ := e.AbrirCompartida("ana@x.com", "Efimera")
	if n.ID != c.ID {
		t.Fatalf("esperaba el mismo id: %s", n.ID)
	}
	if g := e.VinculosDe(n.ID); len(g) != 0 {
		t.Fatalf("hereda vínculos: %+v", g)
	}
}

func TestVinculoSiFallaElGuardadoVuelveAtras(t *testing.T) {
	e, _, dir := nuevo(t)
	trio(t, e)
	original := escribir
	escribir = func(p string, b []byte, m os.FileMode) error {
		if filepath.Base(p) == "personas.json" { // el último que se guarda: vinculos.json ya quedó escrito
			return errors.New("disco lleno")
		}
		return original(p, b, m)
	}
	if _, err := e.ProponerVinculo("ana@x.com", "ana", "bea"); err == nil {
		escribir = original
		t.Fatal("tendría que fallar")
	}
	escribir = original
	if g := e.Vinculos(); len(g) != 0 {
		t.Fatalf("la memoria tendría que haber vuelto atrás: %+v", g)
	}
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if g := e2.Vinculos(); len(g) != 0 {
		t.Fatalf("el disco tendría que haber vuelto atrás: %+v", g)
	}
}

func TestVinculoGuardaCuandoSeAcepto(t *testing.T) {
	e, _, _ := nuevo(t)
	trio(t, e)
	v, _ := e.ProponerVinculo("ana@x.com", "ana", "bea")
	if v.LlegoAActivo() {
		t.Fatal("recién propuesto no llegó a activo")
	}
	if err := e.ResponderVinculo("bea@x.com", v.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.CortarVinculo("ana@x.com", v.ID); err != nil {
		t.Fatal(err)
	}
	lista := e.VinculosDe("ana")
	if len(lista) != 1 || lista[0].Estado != VinculoCortado || lista[0].AceptadoEl == "" || !lista[0].LlegoAActivo() {
		t.Fatalf("cortado, pero se acordaba de que se aceptó: %+v", lista)
	}
	w, _ := e.ProponerVinculo("ana@x.com", "ana", "caro")
	_ = e.CortarVinculo("ana@x.com", w.ID)
	for _, x := range e.VinculosDe("caro") {
		if x.ID == w.ID && x.LlegoAActivo() {
			t.Fatal("uno retirado antes de aceptarse nunca fue activo")
		}
	}
}
