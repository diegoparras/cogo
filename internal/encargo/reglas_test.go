package encargo

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

var (
	// Un experto de la casa pasa directo; el de afuera, no.
	afuera = Actor{ID: "token:visita", Rol: "experto", Afuera: true}
	sinRol = Actor{ID: "token:sinrol"}
)

func invalido(t *testing.T, err error, contiene string) {
	t.Helper()
	var inv ErrInvalido
	if !errors.As(err, &inv) {
		t.Fatalf("se esperaba ErrInvalido, vino %v", err)
	}
	if contiene != "" && !strings.Contains(inv.Motivo, contiene) {
		t.Fatalf("el motivo %q no dice %q", inv.Motivo, contiene)
	}
}

func TestTopeVueltasPideOK(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	for i := 1; i <= 3; i++ {
		l.Entregar(obrero, e.ID, Entrega{Resultado: "intento"})
		got, err := l.Devolver(pedidor, e.ID, "falta")
		if err != nil || got.Estado != EnCurso || got.Vueltas != i {
			t.Fatalf("vuelta %d: %+v %v", i, got, err)
		}
	}
	l.Entregar(obrero, e.ID, Entrega{Resultado: "intento"})
	got, err := l.Devolver(pedidor, e.ID, "otra vez")
	if err != nil || got.Estado != EsperaOK || got.Vueltas != 4 || got.Dueno != obrero.ID {
		t.Fatalf("pasó el tope: %+v %v", got, err)
	}
	// Con el tope en 1 se pide a la segunda.
	l2, _ := nuevo(t)
	l2.ConReglas(Reglas{TopeVueltas: 1, TopeProfundidad: 2, TopeAbiertos: 10, OKDeSecretarias: true})
	e2 := enCurso(t, l2)
	l2.Entregar(obrero, e2.ID, Entrega{Resultado: "x"})
	if got, _ := l2.Devolver(pedidor, e2.ID, "a"); got.Estado != EnCurso {
		t.Fatalf("1ª: %s", got.Estado)
	}
	l2.Entregar(obrero, e2.ID, Entrega{Resultado: "x"})
	if got, _ := l2.Devolver(pedidor, e2.ID, "b"); got.Estado != EsperaOK {
		t.Fatalf("2ª: %s", got.Estado)
	}
}

func TestTopeProfundidadPideOK(t *testing.T) {
	l, _ := nuevo(t)
	l.ConReglas(Reglas{TopeVueltas: 3, TopeProfundidad: 1, TopeAbiertos: 10, OKDeSecretarias: true})
	raiz := crear(t, l, "token:obrero") // profundidad 0
	if _, err := l.Tomar(obrero, raiz.ID); err != nil {
		t.Fatal(err)
	}
	hijo, err := l.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "token:otro"}) // profundidad 1
	if err != nil || hijo.Estado != Pedido || hijo.Padre != raiz.ID {
		t.Fatalf("hijo: %+v %v", hijo, err)
	}
	l.Tomar(otro, hijo.ID)
	nieto, err := l.Crear(otro, NuevoEncargo{Titulo: "n", Pedido: "p", Para: "cualquiera"}) // profundidad 2 > 1
	if err != nil || nieto.Estado != EsperaOK || nieto.Padre != hijo.ID {
		t.Fatalf("nieto: %+v %v", nieto, err)
	}
	// Con profundidad 0, el primer hijo ya espera.
	l0, _ := nuevo(t)
	l0.ConReglas(Reglas{TopeVueltas: 3, TopeProfundidad: 0, TopeAbiertos: 10, OKDeSecretarias: true})
	r := crear(t, l0, "token:obrero")
	l0.Tomar(obrero, r.ID)
	if h, _ := l0.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera"}); h.Estado != EsperaOK {
		t.Fatalf("tope 0: %s", h.Estado)
	}
}

func TestPadreDeducido(t *testing.T) {
	l, _ := nuevo(t)
	raiz := enCurso(t, l)
	h, err := l.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera"})
	if err != nil || h.Padre != raiz.ID {
		t.Fatalf("deducido: %+v %v", h, err)
	}
	// Sin nada en curso, no hay padre.
	solo, err := l.Crear(secretar, NuevoEncargo{Titulo: "s", Pedido: "p", Para: "cualquiera"})
	if err != nil || solo.Padre != 0 {
		t.Fatalf("sin padre: %+v %v", solo, err)
	}
	// Una persona nunca recibe padre deducido.
	delP, err := l.Crear(persona, NuevoEncargo{Titulo: "x", Pedido: "p", Para: "cualquiera"})
	if err != nil || delP.Padre != 0 {
		t.Fatalf("persona: %+v %v", delP, err)
	}
}

func TestPadreObligatorioConVarios(t *testing.T) {
	l, _ := nuevo(t)
	a := enCurso(t, l)
	b := enCurso(t, l)
	_, err := l.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera"})
	invalido(t, err, "")
	if !strings.Contains(err.Error(), fmt.Sprintf("#%d", a.ID)) || !strings.Contains(err.Error(), fmt.Sprintf("#%d", b.ID)) {
		t.Fatalf("no nombra cuáles: %v", err)
	}
	h, err := l.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera", Padre: b.ID})
	if err != nil || h.Padre != b.ID {
		t.Fatalf("con padre explícito: %+v %v", h, err)
	}
}

func TestPadreAjenoRechazado(t *testing.T) {
	l, _ := nuevo(t)
	mio := enCurso(t, l)               // de obrero
	ajeno := crear(t, l, "cualquiera") // pedido, nadie lo tiene
	_, err := l.Crear(otro, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera", Padre: mio.ID})
	invalido(t, err, "padre")
	_, err = l.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera", Padre: ajeno.ID})
	invalido(t, err, "padre")
	if _, err := l.Crear(obrero, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera", Padre: 99}); err == nil {
		t.Fatal("padre inexistente aceptado")
	}
	// Una persona puede nombrar cualquiera que exista.
	if h, err := l.Crear(persona, NuevoEncargo{Titulo: "h", Pedido: "p", Para: "cualquiera", Padre: ajeno.ID}); err != nil || h.Padre != ajeno.ID {
		t.Fatalf("persona: %+v %v", h, err)
	}
}

func TestTopeAbiertos(t *testing.T) {
	l, _ := nuevo(t)
	l.ConReglas(Reglas{TopeVueltas: 3, TopeProfundidad: 2, TopeAbiertos: 2, OKDeSecretarias: true})
	a := crear(t, l, "cualquiera")
	crear(t, l, "cualquiera")
	_, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	invalido(t, err, "2")
	// Los de otro no cuentan, y uno terminado libera lugar.
	if _, err := l.Crear(secretar, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"}); err != nil {
		t.Fatalf("otro agente: %v", err)
	}
	l.Cancelar(pedidor, a.ID, "ya no")
	if _, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"}); err != nil {
		t.Fatalf("liberó lugar: %v", err)
	}
}

func TestPersonaSinTope(t *testing.T) {
	l, _ := nuevo(t)
	l.ConReglas(Reglas{TopeVueltas: 3, TopeProfundidad: 2, TopeAbiertos: 1, OKDeSecretarias: true})
	for i := 0; i < 5; i++ {
		if _, err := l.Crear(persona, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"}); err != nil {
			t.Fatalf("persona #%d: %v", i, err)
		}
	}
}

func TestNoASiMismo(t *testing.T) {
	l, _ := nuevo(t)
	_, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: pedidor.ID})
	invalido(t, err, "")
	// Si el único experto es él, no se puede saber: se acepta.
	for _, para := range []string{"rol:experto", "cualquiera"} {
		if _, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: para}); err != nil {
			t.Fatalf("%s: %v", para, err)
		}
	}
	// Reasignar tampoco se lo deja a quien lo pidió.
	e := crear(t, l, "token:obrero")
	_, err = l.Reasignar(titular, e.ID, pedidor.ID)
	invalido(t, err, "")
}

func TestSecretariaEsperaOK(t *testing.T) {
	l, _ := nuevo(t)
	e, err := l.Crear(secretar, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "token:obrero"})
	if err != nil || e.Estado != EsperaOK {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestSinRolEsperaOK(t *testing.T) {
	l, _ := nuevo(t)
	e, err := l.Crear(sinRol, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	if err != nil || e.Estado != EsperaOK {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestExpertoDeAfueraEsperaOK(t *testing.T) {
	l, _ := nuevo(t)
	e, err := l.Crear(afuera, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	if err != nil || e.Estado != EsperaOK {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestExpertoDeLaCasaPasaDirecto(t *testing.T) {
	l, _ := nuevo(t)
	e, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	if err != nil || e.Estado != Pedido {
		t.Fatalf("%+v %v", e, err)
	}
	p, err := l.Crear(persona, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	if err != nil || p.Estado != Pedido {
		t.Fatalf("persona: %+v %v", p, err)
	}
}

func TestOKApagadoNoPide(t *testing.T) {
	l, _ := nuevo(t)
	l.ConReglas(Reglas{TopeVueltas: 3, TopeProfundidad: 2, TopeAbiertos: 10, OKDeSecretarias: false})
	for _, a := range []Actor{secretar, sinRol, afuera} {
		e, err := l.Crear(a, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
		if err != nil || e.Estado != Pedido {
			t.Fatalf("%s: %+v %v", a.ID, e, err)
		}
	}
}

func TestNecesitaOK(t *testing.T) {
	l, _ := nuevo(t)
	l.ConReglas(Reglas{TopeVueltas: 3, TopeProfundidad: 2, TopeAbiertos: 10, OKDeSecretarias: false})
	for _, a := range []Actor{pedidor, persona} {
		e, err := l.Crear(a, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera", NecesitaOK: true})
		if err != nil || e.Estado != EsperaOK {
			t.Fatalf("%s: %+v %v", a.ID, e, err)
		}
	}
}

func TestSecretoSaleLimpio(t *testing.T) {
	l, _ := nuevo(t)
	r := ReglasPorDefecto()
	r.Scrub = func(s string) (string, error) { return strings.ReplaceAll(s, "SECRETO", "[oculto]"), nil }
	l.ConReglas(r)
	e, err := l.Crear(pedidor, NuevoEncargo{Titulo: "con SECRETO", Pedido: "clave SECRETO", Para: "token:obrero"})
	if err != nil || strings.Contains(e.Titulo+e.Pedido, "SECRETO") || !strings.Contains(e.Titulo, "[oculto]") {
		t.Fatalf("crear: %+v %v", e, err)
	}
	l.Tomar(obrero, e.ID)
	l.Comentar(pedidor, e.ID, "ojo SECRETO")
	got, _ := l.Entregar(obrero, e.ID, Entrega{Resultado: "listo SECRETO", Enlaces: []string{"https://x/?k=SECRETO"}})
	if strings.Contains(got.Entrega.Resultado, "SECRETO") || strings.Contains(got.Entrega.Enlaces[0], "SECRETO") {
		t.Fatalf("entrega: %+v", got.Entrega)
	}
	got, _ = l.Devolver(pedidor, e.ID, "motivo SECRETO")
	l.Cancelar(pedidor, e.ID, "cierro SECRETO")
	got = estado(t, l, e.ID)
	for _, m := range got.Hilo {
		if strings.Contains(m.Texto, "SECRETO") {
			t.Fatalf("hilo: %+v", got.Hilo)
		}
	}
	for _, ev := range got.Historia {
		if strings.Contains(ev.Texto, "SECRETO") {
			t.Fatalf("historia: %+v", got.Historia)
		}
	}
	// En el archivo tampoco.
	b, _ := readFile(l.ruta)
	if strings.Contains(b, "SECRETO") {
		t.Fatal("el archivo guarda el secreto")
	}
}

func TestScrubQueFallaCierra(t *testing.T) {
	l, _ := nuevo(t)
	boom := errors.New("scrub caído")
	r := ReglasPorDefecto()
	r.Scrub = func(string) (string, error) { return "", boom }
	l.ConReglas(r)
	if _, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"}); !errors.Is(err, boom) {
		t.Fatalf("crear: %v", err)
	}
	if lista, _ := l.Listar(Filtro{}); len(lista) != 0 {
		t.Fatalf("quedó algo guardado: %+v", lista)
	}
}

func TestValidacionesDeForma(t *testing.T) {
	l, _ := nuevo(t)
	nu := func(a Actor, n NuevoEncargo) error {
		if n.Titulo == "" {
			n.Titulo = "t"
		}
		if n.Pedido == "" {
			n.Pedido = "p"
		}
		if n.Para == "" {
			n.Para = "cualquiera"
		}
		_, err := l.Crear(a, n)
		return err
	}
	invalido(t, nu(Actor{}, NuevoEncargo{}), "")
	invalido(t, nu(pedidor, NuevoEncargo{Para: "token:" + strings.Repeat("a", 200)}), "")
	invalido(t, nu(pedidor, NuevoEncargo{Para: "token:a\nb"}), "")
	invalido(t, nu(pedidor, NuevoEncargo{Proyecto: strings.Repeat("ñ", 201)}), "")
	invalido(t, nu(pedidor, NuevoEncargo{Proyecto: "a\x00b"}), "")
	if err := nu(pedidor, NuevoEncargo{Proyecto: strings.Repeat("ñ", 200)}); err != nil {
		t.Fatalf("en el tope: %v", err)
	}
	// Entrega.
	e := enCurso(t, l)
	_, err := l.Entregar(Actor{}, e.ID, Entrega{Resultado: "x"})
	invalido(t, err, "")
	veintiuno := make([]string, 21)
	for i := range veintiuno {
		veintiuno[i] = "a"
	}
	_, err = l.Entregar(obrero, e.ID, Entrega{Resultado: "x", Enlaces: veintiuno})
	invalido(t, err, "")
	_, err = l.Entregar(obrero, e.ID, Entrega{Resultado: "x", Enlaces: []string{strings.Repeat("a", 501)}})
	invalido(t, err, "")
	_, err = l.Entregar(obrero, e.ID, Entrega{Resultado: "x", Enlaces: []string{"a\tb"}})
	invalido(t, err, "")
	if _, err := l.Entregar(obrero, e.ID, Entrega{Resultado: "x", Enlaces: veintiuno[:20]}); err != nil {
		t.Fatalf("20 enlaces: %v", err)
	}
	// Reasignar.
	r := crear(t, l, "token:obrero")
	_, err = l.Reasignar(Actor{ID: "", Titular: true, Persona: true}, r.ID, "cualquiera")
	invalido(t, err, "")
	_, err = l.Reasignar(titular, r.ID, "token:"+strings.Repeat("a", 200))
	invalido(t, err, "")
	// Textos largos y vacíos.
	e2 := enCurso(t, l)
	_, err = l.Comentar(pedidor, e2.ID, strings.Repeat("c", 20001))
	invalido(t, err, "")
	_, err = l.Comentar(pedidor, e2.ID, "  ")
	invalido(t, err, "")
}

func readFile(ruta string) (string, error) {
	b, err := os.ReadFile(ruta)
	return string(b), err
}

// Item 3: reasignar lo que espera OK no lo aprueba por la puerta de atrás.
func TestReasignarDesdeEsperaOKSigueEsperandoOK(t *testing.T) {
	l, _ := nuevo(t)
	e, _ := l.Crear(secretar, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "token:obrero", NecesitaOK: true})
	if e.Estado != EsperaOK {
		t.Fatalf("estado %s", e.Estado)
	}
	got, err := l.Reasignar(titular, e.ID, "token:otro")
	if err != nil || got.Para != "token:otro" || got.Estado != EsperaOK {
		t.Fatalf("reasignar no aprueba: %+v %v", got, err)
	}
	if _, err := l.Tomar(otro, e.ID); err == nil {
		t.Fatal("sigue esperando OK: nadie lo toma")
	}
	if got, err := l.Aprobar(titular, e.ID); err != nil || got.Estado != Pedido {
		t.Fatalf("recién al aprobar pasa a pedido: %+v %v", got, err)
	}
}

// Item 4: sin ID de quien actúa no se muta nada.
func TestSinActorIDNoSeMuta(t *testing.T) {
	l, dir := nuevo(t)
	e := crear(t, l, "cualquiera")
	_, err := l.Tomar(Actor{Rol: "experto"}, e.ID)
	invalido(t, err, "")
	if _, err := l.Cancelar(Actor{}, e.ID, "x"); err == nil {
		t.Fatal("cancelar sin ID")
	}
	b, _ := os.ReadFile(dir + "/.cogo/encargos.jsonl")
	if n := strings.Count(string(b), "\n"); n != 1 {
		t.Fatalf("sólo el evento de crear: %d líneas", n)
	}
}

// Item 1: el proyecto y el destinatario también pasan por el scrub.
func TestProyectoPasaPorElScrubYParaNoPuedeCambiar(t *testing.T) {
	l, dir := nuevo(t)
	r := ReglasPorDefecto()
	r.Scrub = func(s string) (string, error) { return strings.ReplaceAll(s, "hunter2", "[X]"), nil }
	l = l.ConReglas(r)
	e, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Proyecto: "web hunter2", Para: "cualquiera"})
	if err != nil || strings.Contains(e.Proyecto, "hunter2") {
		t.Fatalf("el proyecto se limpia: %+v %v", e, err)
	}
	_, err = l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "token:hunter2"})
	invalido(t, err, "")
	b, _ := os.ReadFile(dir + "/.cogo/encargos.jsonl")
	if strings.Contains(string(b), "hunter2") {
		t.Fatalf("nada con el secreto se escribe: %s", b)
	}
}
