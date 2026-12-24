package huella

import (
	"testing"
	"time"
)

func estados(t *testing.T, l *Libro, quien string, ids []string, o Opciones) []Estado {
	t.Helper()
	es, err := l.Estados(quien, ids, o)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func uno(t *testing.T, l *Libro, quien, id string, o Opciones) Estado {
	t.Helper()
	return estados(t, l, quien, []string{id}, o)[0]
}

var opciones = Opciones{VentanaDias: 90, DiasSinConsultar: 180}

func TestColores(t *testing.T) {
	const prueba = "secretaria://evidencia/correo:1"
	de := func(accion, origen, fecha, prueba string) Huella {
		return Huella{Accion: accion, ID: "nota:1", Fecha: fecha, Origen: origen, Tipo: "nota", Prueba: prueba}
	}
	const hoy, vieja = "2026-05-30", "2026-01-01"
	buena := &Prueba{Existe: true, DeLaPersona: true}
	ajena := &Prueba{Existe: true}
	rota := &Prueba{}
	casos := []struct {
		nombre       string
		h            Huella
		p            *Prueba
		afuera       bool
		color, razon string
	}{
		{"contradicha", de("contradecir", "human", hoy, prueba), buena, false, "red", "contradicha"},
		{"contradicha y rota", de("contradecir", "human", hoy, prueba), rota, false, "red", "contradicha"},
		{"prueba rota", de("nacer", "human", hoy, prueba), rota, false, "red", "prueba_rota"},
		{"prueba rota de un agente", de("nacer", "agent", hoy, prueba), rota, false, "red", "prueba_rota"},
		{"prueba rota, confirmada, de afuera", de("confirmar", "tercero", hoy, prueba), rota, true, "red", "prueba_rota"},
		{"comprobada", de("nacer", "human", hoy, prueba), buena, false, "green", "comprobada"},
		{"confirmada y comprobada", de("confirmar", "agent", hoy, prueba), buena, false, "green", "comprobada"},
		{"sin prueba", de("nacer", "human", hoy, ""), nil, false, "yellow", "sin_chequear"},
		{"todavía no comprobada", de("nacer", "human", hoy, prueba), nil, false, "yellow", "sin_chequear"},
		{"confirmada sin prueba", de("confirmar", "tercero", hoy, ""), nil, false, "yellow", "sin_chequear"},
		{"de afuera sin comprobar", de("nacer", "human", hoy, prueba), nil, true, "yellow", "sin_chequear"},
		{"prueba ajena", de("nacer", "human", hoy, prueba), ajena, false, "yellow", "prueba_ajena"},
		{"llave de afuera", de("nacer", "human", hoy, prueba), buena, true, "yellow", "llave_de_afuera"},
		{"de tercero", de("nacer", "tercero", hoy, prueba), buena, false, "yellow", "de_tercero"},
		{"de tercero en el borde", de("nacer", "tercero", "2026-03-03", ""), nil, false, "yellow", "de_tercero"},
		{"vencida", de("nacer", "tercero", "2026-03-02", ""), nil, false, "yellow", "vencida"},
		{"agente sin confirmar", de("nacer", "agent", vieja, prueba), buena, false, "ungraded", "sin_confirmar"},
	}
	for _, c := range casos {
		l, _, _ := libroDePrueba(t)
		anotar(t, l, "a", c.h)
		if c.p != nil {
			if err := l.AnotarPrueba("a", "correo:1", *c.p); err != nil {
				t.Fatal(err)
			}
		}
		o := opciones
		o.Afuera = c.afuera
		e := uno(t, l, "a", "nota:1", o)
		if !e.Conocida || e.Color != c.color || e.Razon != c.razon {
			t.Errorf("%s: %s %s, quería %s %s", c.nombre, e.Color, e.Razon, c.color, c.razon)
		}
		afuera := func(string) bool { return c.afuera }
		cuenta := l.Resumen(afuera)["a"]
		quiero := Cuenta{Total: 1}
		switch c.color {
		case "green":
			quiero.Verde = 1
		case "yellow":
			quiero.Amarillo = 1
		case "red":
			quiero.Rojo = 1
		default:
			quiero.SinColor = 1
		}
		if cuenta != quiero {
			t.Errorf("%s: resumen %+v", c.nombre, cuenta)
		}
	}
}

func TestDesconocidaYDosLlaves(t *testing.T) {
	l, _, _ := libroDePrueba(t)
	anotar(t, l, "a", nacer("nota:1"))
	b := nacer("nota:1")
	b.Origen = "agent"
	if e := uno(t, l, "b", "nota:1", opciones); e != (Estado{ID: "nota:1"}) {
		t.Fatalf("b ve lo de a: %+v", e)
	}
	anotar(t, l, "b", b)
	anotar(t, l, "b", Huella{Accion: "quitar", ID: "nota:1"})
	if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "sin_chequear" {
		t.Fatalf("b tocó lo de a: %+v", e)
	}
	es := estados(t, l, "a", []string{"nota:no", "nota:1"}, opciones)
	if es[0].ID != "nota:no" || es[0].Conocida || es[1].ID != "nota:1" || !es[1].Conocida {
		t.Fatalf("orden: %+v", es)
	}
}

func TestNacerSacaElJuicio(t *testing.T) {
	l, _, _ := libroDePrueba(t)
	h := nacer("nota:1")
	h.Accion = "contradecir"
	anotar(t, l, "a", h)
	if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "contradicha" {
		t.Fatalf("contradecir lo nuevo lo hace nacer contradicho: %+v", e)
	}
	anotar(t, l, "a", nacer("nota:1"))
	if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "sin_chequear" {
		t.Fatalf("nacer no sacó el juicio: %+v", e)
	}
}

func TestQuitarEmpiezaDeCero(t *testing.T) {
	l, r, _ := libroDePrueba(t)
	h := nacer("nota:1")
	h.Origen = "agent"
	anotar(t, l, "a", h)
	uno(t, l, "a", "nota:1", opciones)
	anotar(t, l, "a", Huella{Accion: "quitar", ID: "nota:1"})
	if e := uno(t, l, "a", "nota:1", opciones); e.Conocida {
		t.Fatalf("quitada: %+v", e)
	}
	r.pasar(time.Hour)
	anotar(t, l, "a", h)
	if e := uno(t, l, "a", "nota:1", opciones); e.Consultada != "" {
		t.Fatalf("se acordó de la consulta vieja: %+v", e)
	}
}

func TestLatente(t *testing.T) {
	vieja := func(origen, accion string) Huella {
		return Huella{Accion: accion, ID: "nota:1", Fecha: "2020-01-01", Origen: origen, Tipo: "nota"}
	}
	latente := func(t *testing.T, h Huella, pasan int, o Opciones) bool {
		t.Helper()
		l, r, _ := libroDePrueba(t)
		anotar(t, l, "a", h)
		r.pasar(time.Duration(pasan) * dia)
		return *uno(t, l, "a", "nota:1", o).Latente
	}
	for _, origen := range []string{"tercero", "agent"} {
		if latente(t, vieja(origen, "nacer"), 179, opciones) {
			t.Errorf("%s: se cuenta desde que se conoció, no desde su fecha", origen)
		}
		if !latente(t, vieja(origen, "nacer"), 180, opciones) {
			t.Errorf("%s: nunca consultada hace 180 días", origen)
		}
		if latente(t, vieja(origen, "contradecir"), 400, opciones) {
			t.Errorf("%s: una contradicha no se olvida", origen)
		}
		if latente(t, vieja(origen, "nacer"), 400, Opciones{VentanaDias: 90}) {
			t.Errorf("%s: umbral 0 lo apaga", origen)
		}
		if latente(t, vieja(origen, "nacer"), 400, Opciones{VentanaDias: 5000, DiasSinConsultar: 180}) {
			t.Errorf("%s: todavía no pasó el doble de la ventana", origen)
		}
	}
	if latente(t, vieja("human", "nacer"), 400, opciones) {
		t.Error("lo de la persona no se olvida")
	}

	l, r, _ := libroDePrueba(t)
	anotar(t, l, "a", vieja("agent", "nacer"))
	r.pasar(200 * dia)
	uno(t, l, "a", "nota:1", opciones)
	r.pasar(dia)
	e := uno(t, l, "a", "nota:1", opciones)
	if *e.Latente || e.Consultada != "2026-12-18T12:00:00Z" {
		t.Errorf("consultada ayer: latente %v, consultada %q", *e.Latente, e.Consultada)
	}
}

func TestLoConfirmadoNoSeOlvida(t *testing.T) {
	for _, origen := range []string{"tercero", "agent"} {
		l, r, _ := libroDePrueba(t)
		anotar(t, l, "a", Huella{Accion: "confirmar", ID: "nota:1", Fecha: "2020-01-01", Origen: origen, Tipo: "nota"})
		r.pasar(400 * dia)
		if *uno(t, l, "a", "nota:1", opciones).Latente {
			t.Errorf("%s confirmada: latente", origen)
		}
	}
}

func TestJuzgarSinPruebaConservaLaQueHabia(t *testing.T) {
	const prueba = "secretaria://evidencia/correo:1"
	l, r, dir := libroDePrueba(t)
	h := nacer("nota:1")
	h.Prueba = prueba
	anotar(t, l, "a", h)
	for _, accion := range []string{"confirmar", "contradecir"} {
		j := nacer("nota:1")
		j.Accion = accion
		anotar(t, l, "a", j)
		for _, libro := range []*Libro{l, Abrir(dir, r.ahora)} {
			if got := libro.Pendientes("a", []string{"nota:1"}, dia); len(got) != 1 {
				t.Errorf("%s: se perdió la prueba", accion)
			}
		}
	}
	anotar(t, l, "a", nacer("nota:1"))
	if got := l.Pendientes("a", []string{"nota:1"}, dia); len(got) != 0 {
		t.Errorf("nacer reemplaza todo: %v", got)
	}
}

func TestUnCambioDejaViejaLaComprobacion(t *testing.T) {
	const prueba = "secretaria://evidencia/correo:1"
	h := nacer("nota:1")
	h.Prueba = prueba
	confirmada, cambiada := h, h
	confirmada.Accion = "confirmar"
	cambiada.Fecha = "2026-05-31"
	contradicha := h
	contradicha.Accion = "contradecir"
	for nombre, cambio := range map[string]Huella{"nacer": cambiada, "confirmar": confirmada, "contradecir": contradicha} {
		l, r, dir := libroDePrueba(t)
		anotar(t, l, "a", h)
		r.pasar(time.Minute)
		if err := l.AnotarPrueba("a", "correo:1", Prueba{}); err != nil {
			t.Fatal(err)
		}
		r.pasar(time.Minute)
		anotar(t, l, "a", h) // repetir no es un cambio
		if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "prueba_rota" {
			t.Fatalf("%s: antes del cambio %s", nombre, e.Razon)
		}
		r.pasar(time.Minute)
		anotar(t, l, "a", cambio)
		quiero := "sin_chequear"
		if nombre == "contradecir" {
			quiero = "contradicha"
		}
		for _, libro := range []*Libro{l, Abrir(dir, r.ahora)} {
			if got := libro.Pendientes("a", []string{"nota:1"}, dia); len(got) != 1 {
				t.Errorf("%s: no la vuelve a pedir", nombre)
			}
			if e := uno(t, libro, "a", "nota:1", opciones); e.Razon != quiero {
				t.Errorf("%s: después del cambio %s", nombre, e.Razon)
			}
		}
		r.pasar(time.Minute)
		if err := l.AnotarPrueba("a", "correo:1", Prueba{}); err != nil {
			t.Fatal(err)
		}
		if got := l.Pendientes("a", []string{"nota:1"}, dia); len(got) != 0 {
			t.Errorf("%s: con la respuesta nueva %v", nombre, got)
		}
		if nombre != "contradecir" {
			if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "prueba_rota" {
				t.Errorf("%s: la respuesta nueva vale: %s", nombre, e.Razon)
			}
		}
	}
}

// Lo que se comprobó bien sigue valiendo mientras llega la respuesta nueva.
func TestUnCambioNoApagaElVerde(t *testing.T) {
	l, r, _ := libroDePrueba(t)
	h := nacer("nota:1")
	h.Prueba = "secretaria://evidencia/correo:1"
	anotar(t, l, "a", h)
	if err := l.AnotarPrueba("a", "correo:1", Prueba{Existe: true, DeLaPersona: true}); err != nil {
		t.Fatal(err)
	}
	r.pasar(time.Minute)
	h.Accion = "confirmar"
	anotar(t, l, "a", h)
	if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "comprobada" {
		t.Fatalf("quedó %s", e.Razon)
	}
}
