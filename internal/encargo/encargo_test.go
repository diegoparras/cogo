package encargo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	pedidor  = Actor{ID: "token:reina", Rol: "experto"}
	obrero   = Actor{ID: "token:obrero", Rol: "experto"}
	otro     = Actor{ID: "token:otro", Rol: "experto"}
	persona  = Actor{ID: "user:ana@casa.com", Persona: true}
	titular  = Actor{ID: "user:diego@casa.com", Persona: true, Titular: true}
	secretar = Actor{ID: "token:sec", Rol: "secretaria"}
)

func nuevo(t *testing.T) (*Libro, string) {
	t.Helper()
	dir := t.TempDir()
	return abrirConReloj(dir), dir
}

func abrirConReloj(dir string) *Libro {
	var mu sync.Mutex
	t0 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	return Abrir(dir, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t0 = t0.Add(time.Minute)
		return t0
	})
}

func crear(t *testing.T, l *Libro, para string) Encargo {
	t.Helper()
	e, err := l.Crear(pedidor, NuevoEncargo{Titulo: "Hacer algo", Pedido: "detalle", Para: para})
	if err != nil {
		t.Fatalf("crear: %v", err)
	}
	return e
}

func enCurso(t *testing.T, l *Libro) Encargo {
	t.Helper()
	e := crear(t, l, "token:obrero")
	if _, err := l.Tomar(obrero, e.ID); err != nil {
		t.Fatalf("tomar: %v", err)
	}
	return e
}

func estado(t *testing.T, l *Libro, id int) Encargo {
	t.Helper()
	e, err := l.Ver(id)
	if err != nil {
		t.Fatalf("ver: %v", err)
	}
	return e
}

func TestCrearQuedaPedido(t *testing.T) {
	l, _ := nuevo(t)
	e := crear(t, l, "token:obrero")
	if e.ID != 1 || e.Estado != Pedido || e.De != pedidor.ID || e.Para != "token:obrero" || e.Dueno != "" {
		t.Fatalf("mal: %+v", e)
	}
	if e.Creado.IsZero() || e.Novedad.IsZero() {
		t.Fatal("sin fechas")
	}
	e2 := crear(t, l, "cualquiera")
	if e2.ID != 2 {
		t.Fatalf("id %d", e2.ID)
	}
	ok, err := l.Crear(pedidor, NuevoEncargo{Titulo: "x", Pedido: "y", Para: "rol:experto", NecesitaOK: true})
	if err != nil || ok.Estado != EsperaOK {
		t.Fatalf("necesita ok: %+v %v", ok, err)
	}
	if _, err := l.Crear(pedidor, NuevoEncargo{Titulo: "x", Pedido: "y", Para: "pepe"}); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("para inválido: %v", err)
	}
}

func TestTomarPasaAEnCurso(t *testing.T) {
	l, _ := nuevo(t)
	e := crear(t, l, "token:obrero")
	got, err := l.Tomar(obrero, e.ID)
	if err != nil || got.Estado != EnCurso || got.Dueno != obrero.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := l.Tomar(obrero, 99); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("no existe: %v", err)
	}
}

func TestSoltarVuelveAPedido(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	if _, err := l.Soltar(otro, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("otro: %v", err)
	}
	got, err := l.Soltar(obrero, e.ID)
	if err != nil || got.Estado != Pedido || got.Dueno != "" {
		t.Fatalf("%+v %v", got, err)
	}
	// Se puede volver a tomar.
	if _, err := l.Tomar(obrero, e.ID); err != nil {
		t.Fatal(err)
	}
}

func TestEntregar(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	if _, err := l.Entregar(otro, e.ID, Entrega{Resultado: "listo"}); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("otro: %v", err)
	}
	if _, err := l.Entregar(obrero, e.ID, Entrega{Resultado: "  "}); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("vacía: %v", err)
	}
	got, err := l.Entregar(obrero, e.ID, Entrega{Resultado: "listo", Enlaces: []string{"https://x/pr/1"}})
	if err != nil || got.Estado != Entregado || got.Entrega == nil || got.Entrega.Resultado != "listo" || len(got.Entrega.Enlaces) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if got.Dueno != obrero.ID {
		t.Fatalf("dueño: %q", got.Dueno)
	}
	// Sin tomar no se entrega.
	p := crear(t, l, "token:obrero")
	if _, err := l.Entregar(obrero, p.ID, Entrega{Resultado: "x"}); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("pedido: %v", err)
	}
}

func TestAceptarHecho(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	if _, err := l.Aceptar(pedidor, e.ID); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("sin entregar: %v", err)
	}
	l.Entregar(obrero, e.ID, Entrega{Resultado: "listo"})
	if _, err := l.Aceptar(otro, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("otro agente: %v", err)
	}
	if _, err := l.Aceptar(obrero, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("el dueño no acepta lo suyo: %v", err)
	}
	got, err := l.Aceptar(pedidor, e.ID)
	if err != nil || got.Estado != Hecho {
		t.Fatalf("%+v %v", got, err)
	}
	// Una persona también acepta.
	e2 := enCurso(t, l)
	l.Entregar(obrero, e2.ID, Entrega{Resultado: "listo"})
	if got, err := l.Aceptar(persona, e2.ID); err != nil || got.Estado != Hecho {
		t.Fatalf("persona: %+v %v", got, err)
	}
}

func TestDevolverVuelveAlMismoDueno(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	l.Entregar(obrero, e.ID, Entrega{Resultado: "listo"})
	if _, err := l.Devolver(otro, e.ID, "falta"); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("otro: %v", err)
	}
	if _, err := l.Devolver(pedidor, e.ID, " "); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("sin motivo: %v", err)
	}
	got, err := l.Devolver(pedidor, e.ID, "falta algo")
	if err != nil || got.Estado != EnCurso || got.Dueno != obrero.ID || got.Vueltas != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if n := len(got.Hilo); n != 1 || got.Hilo[0].Texto != "falta algo" || got.Hilo[0].Autor != pedidor.ID {
		t.Fatalf("hilo: %+v", got.Hilo)
	}
	l.Entregar(obrero, e.ID, Entrega{Resultado: "otra vez"})
	got, _ = l.Devolver(persona, e.ID, "aún no")
	if got.Vueltas != 2 {
		t.Fatalf("vueltas %d", got.Vueltas)
	}
}

func TestCancelarDesdeCualquierNoFinal(t *testing.T) {
	l, _ := nuevo(t)
	desde := map[string]func() int{
		Pedido:  func() int { return crear(t, l, "token:obrero").ID },
		EnCurso: func() int { return enCurso(t, l).ID },
		Entregado: func() int {
			e := enCurso(t, l)
			l.Entregar(obrero, e.ID, Entrega{Resultado: "x"})
			return e.ID
		},
		EsperaOK: func() int {
			e, _ := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera", NecesitaOK: true})
			return e.ID
		},
	}
	for est, mk := range desde {
		id := mk()
		if estado(t, l, id).Estado != est {
			t.Fatalf("%s: arranca en %s", est, estado(t, l, id).Estado)
		}
		if _, err := l.Cancelar(otro, id, "no"); !errors.Is(err, ErrNoPuede) {
			t.Fatalf("%s otro: %v", est, err)
		}
		if _, err := l.Cancelar(pedidor, id, ""); !errors.As(err, new(ErrInvalido)) {
			t.Fatalf("%s sin motivo: %v", est, err)
		}
		got, err := l.Cancelar(pedidor, id, "ya no hace falta")
		if err != nil || got.Estado != Cancelado {
			t.Fatalf("%s: %+v %v", est, got, err)
		}
	}
}

func TestFinalNoSeReabre(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	l.Entregar(obrero, e.ID, Entrega{Resultado: "x"})
	l.Aceptar(pedidor, e.ID)
	c := crear(t, l, "token:obrero")
	l.Cancelar(pedidor, c.ID, "no")
	for _, id := range []int{e.ID, c.ID} {
		ops := map[string]error{}
		_, ops["tomar"] = l.Tomar(obrero, id)
		_, ops["soltar"] = l.Soltar(obrero, id)
		_, ops["comentar"] = l.Comentar(pedidor, id, "hola")
		_, ops["entregar"] = l.Entregar(obrero, id, Entrega{Resultado: "x"})
		_, ops["aceptar"] = l.Aceptar(pedidor, id)
		_, ops["devolver"] = l.Devolver(pedidor, id, "x")
		_, ops["cancelar"] = l.Cancelar(pedidor, id, "x")
		_, ops["aprobar"] = l.Aprobar(titular, id)
		_, ops["rechazar"] = l.Rechazar(titular, id, "x")
		_, ops["liberar"] = l.Liberar(titular, id)
		_, ops["reasignar"] = l.Reasignar(titular, id, "cualquiera")
		for op, err := range ops {
			if !errors.Is(err, ErrFinal) {
				t.Fatalf("#%d %s: %v", id, op, err)
			}
		}
	}
}

func TestAprobarRecienCreadoPasaAPedido(t *testing.T) {
	l, _ := nuevo(t)
	e, _ := l.Crear(secretar, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "token:obrero", NecesitaOK: true})
	if e.Estado != EsperaOK {
		t.Fatalf("estado %s", e.Estado)
	}
	if _, err := l.Tomar(obrero, e.ID); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("no se toma esperando OK: %v", err)
	}
	if _, err := l.Aprobar(persona, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("persona no titular: %v", err)
	}
	got, err := l.Aprobar(titular, e.ID)
	if err != nil || got.Estado != Pedido || got.Dueno != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := l.Aprobar(titular, e.ID); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("ya aprobado: %v", err)
	}
	// Rechazar manda a cancelado.
	r, _ := l.Crear(secretar, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera", NecesitaOK: true})
	got, err = l.Rechazar(titular, r.ID, "no corresponde")
	if err != nil || got.Estado != Cancelado {
		t.Fatalf("rechazar: %+v %v", got, err)
	}
}

func TestAprobarDespuesDeTopeVuelveAlDueno(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	l.Entregar(obrero, e.ID, Entrega{Resultado: "x"})
	// La devolución que pasa el tope la deja esperando OK, con su dueño y
	// una vuelta más (la regla la pone la tarea 6; acá se escribe el evento).
	if err := l.agregar(evento{Tipo: evDevuelto, ID: e.ID, Quien: pedidor.ID, Texto: "otra", EsperaOK: true, Cuando: l.ahora()}); err != nil {
		t.Fatal(err)
	}
	got := estado(t, l, e.ID)
	if got.Estado != EsperaOK || got.Dueno != obrero.ID || got.Vueltas != 1 {
		t.Fatalf("%+v", got)
	}
	got, err := l.Aprobar(titular, e.ID)
	if err != nil || got.Estado != EnCurso || got.Dueno != obrero.ID || got.Vueltas != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLiberarSacaDueno(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	if _, err := l.Liberar(persona, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("persona: %v", err)
	}
	got, err := l.Liberar(titular, e.ID)
	if err != nil || got.Estado != Pedido || got.Dueno != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := l.Liberar(titular, e.ID); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("sin dueño: %v", err)
	}
}

func TestReasignarCambiaParaYQuedaPedido(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	got, err := l.Reasignar(titular, e.ID, "token:otro")
	if err != nil || got.Para != "token:otro" || got.Estado != Pedido || got.Dueno != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := l.Tomar(obrero, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("el viejo ya no lo toma: %v", err)
	}
	if _, err := l.Tomar(otro, e.ID); err != nil {
		t.Fatalf("el nuevo lo toma: %v", err)
	}
	if _, err := l.Reasignar(titular, e.ID, "cualquier cosa"); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("para inválido: %v", err)
	}
}

func TestPersonaNoToma(t *testing.T) {
	l, _ := nuevo(t)
	e := crear(t, l, "cualquiera")
	if _, err := l.Tomar(persona, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("persona: %v", err)
	}
	if _, err := l.Tomar(titular, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("titular: %v", err)
	}
}

func TestQuienPideNoToma(t *testing.T) {
	l, _ := nuevo(t)
	e := crear(t, l, "cualquiera")
	if _, err := l.Tomar(pedidor, e.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("el que pide: %v", err)
	}
}

func TestTomarPorRolYCualquiera(t *testing.T) {
	l, _ := nuevo(t)
	porRol := crear(t, l, "rol:experto")
	if _, err := l.Tomar(secretar, porRol.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("otro rol: %v", err)
	}
	if _, err := l.Tomar(obrero, porRol.ID); err != nil {
		t.Fatalf("rol: %v", err)
	}
	porNombre := crear(t, l, "token:obrero")
	if _, err := l.Tomar(otro, porNombre.ID); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("otro nombre: %v", err)
	}
	cual := crear(t, l, "cualquiera")
	if _, err := l.Tomar(secretar, cual.ID); err != nil {
		t.Fatalf("cualquiera: %v", err)
	}
	sec := crear(t, l, "rol:secretaria")
	if _, err := l.Tomar(Actor{ID: "token:s2", Rol: "secretaria"}, sec.ID); err != nil {
		t.Fatalf("rol secretaria: %v", err)
	}
}

func TestComentarSoloParticipantes(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	if _, err := l.Comentar(otro, e.ID, "me meto"); !errors.Is(err, ErrNoPuede) {
		t.Fatalf("ajeno: %v", err)
	}
	for _, a := range []Actor{pedidor, obrero, persona, titular} {
		if _, err := l.Comentar(a, e.ID, "hola de "+a.ID); err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
	}
	if _, err := l.Comentar(pedidor, e.ID, "  "); !errors.As(err, new(ErrInvalido)) {
		t.Fatalf("vacío: %v", err)
	}
	got := estado(t, l, e.ID)
	if len(got.Hilo) != 4 || got.Hilo[0].Autor != pedidor.ID {
		t.Fatalf("hilo: %+v", got.Hilo)
	}
	// El otro agente puede leer.
	if _, err := l.Ver(e.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAccionesDeTitularSoloTitular(t *testing.T) {
	l, _ := nuevo(t)
	e := enCurso(t, l)
	for _, a := range []Actor{pedidor, obrero, persona} {
		if _, err := l.Aprobar(a, e.ID); !errors.Is(err, ErrNoPuede) {
			t.Fatalf("aprobar %s: %v", a.ID, err)
		}
		if _, err := l.Rechazar(a, e.ID, "x"); !errors.Is(err, ErrNoPuede) {
			t.Fatalf("rechazar %s: %v", a.ID, err)
		}
		if _, err := l.Liberar(a, e.ID); !errors.Is(err, ErrNoPuede) {
			t.Fatalf("liberar %s: %v", a.ID, err)
		}
		if _, err := l.Reasignar(a, e.ID, "cualquiera"); !errors.Is(err, ErrNoPuede) {
			t.Fatalf("reasignar %s: %v", a.ID, err)
		}
	}
	if estado(t, l, e.ID).Estado != EnCurso {
		t.Fatal("cambió")
	}
}

func TestDosTomarALaVezUnDueno(t *testing.T) {
	l, _ := nuevo(t)
	e := crear(t, l, "rol:experto")
	const n = 100
	var wg sync.WaitGroup
	res := make([]error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, res[i] = l.Tomar(Actor{ID: fmt.Sprintf("token:a%d", i), Rol: "experto"}, e.ID)
		}(i)
	}
	close(start)
	wg.Wait()
	ganadores := 0
	for _, err := range res {
		if err == nil {
			ganadores++
		}
	}
	if ganadores != 1 {
		t.Fatalf("ganadores: %d", ganadores)
	}
	dueno := estado(t, l, e.ID).Dueno
	for i, err := range res {
		if err == nil {
			if dueno != fmt.Sprintf("token:a%d", i) {
				t.Fatalf("dueño %q", dueno)
			}
			continue
		}
		var y ErrYaTieneDueno
		if !errors.As(err, &y) || y.Dueno != dueno || y.Desde.IsZero() {
			t.Fatalf("perdedor %d: %v", i, err)
		}
	}
}

func TestReabrirArchivoRecalculaIgual(t *testing.T) {
	l, dir := nuevo(t)
	e := enCurso(t, l)
	l.Comentar(pedidor, e.ID, "ojo")
	l.Entregar(obrero, e.ID, Entrega{Resultado: "listo", Enlaces: []string{"a", "b"}})
	l.Devolver(pedidor, e.ID, "falta")
	crear(t, l, "cualquiera")
	antes, _ := l.Listar(Filtro{Que: "todos"})
	l2 := abrirConReloj(dir)
	despues, _ := l2.Listar(Filtro{Que: "todos"})
	if !reflect.DeepEqual(antes, despues) {
		t.Fatalf("difiere:\n%+v\n%+v", antes, despues)
	}
	// Los ids siguen donde iban.
	n, _ := l2.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	if n.ID != 3 {
		t.Fatalf("id %d", n.ID)
	}
}

func TestTituloYPedidoTopes(t *testing.T) {
	l, _ := nuevo(t)
	nu := func(ti, pe string) error {
		_, err := l.Crear(pedidor, NuevoEncargo{Titulo: ti, Pedido: pe, Para: "cualquiera"})
		return err
	}
	if err := nu(strings.Repeat("ñ", 120), strings.Repeat("p", 20000)); err != nil {
		t.Fatalf("en el tope: %v", err)
	}
	for _, c := range [][2]string{
		{strings.Repeat("ñ", 121), "p"},
		{"t", strings.Repeat("p", 20001)},
		{"  ", "p"},
		{"t", " \n"},
	} {
		var inv ErrInvalido
		if err := nu(c[0], c[1]); !errors.As(err, &inv) || inv.Motivo == "" {
			t.Fatalf("%q: %v", c[0][:min(3, len(c[0]))], err)
		}
	}
}

func TestRenglonCortadoSeSalta(t *testing.T) {
	l, dir := nuevo(t)
	e := crear(t, l, "cualquiera")
	ruta := filepath.Join(dir, ".cogo", "encargos.jsonl")
	f, err := os.OpenFile(ruta, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"tipo":"tomado","id":1,"quien":"tok`) // se cortó sin salto de línea
	f.Close()
	l2 := abrirConReloj(dir)
	if got := estado(t, l2, e.ID); got.Estado != Pedido {
		t.Fatalf("estado %s", got.Estado)
	}
	// Lo que se agrega después no se pega al renglón cortado.
	if _, err := l2.Tomar(obrero, e.ID); err != nil {
		t.Fatalf("tomar: %v", err)
	}
	l3 := abrirConReloj(dir)
	if got := estado(t, l3, e.ID); got.Estado != EnCurso || got.Dueno != obrero.ID {
		t.Fatalf("después: %+v", got)
	}
}

func TestListarFiltros(t *testing.T) {
	l, _ := nuevo(t)
	a := crear(t, l, "token:obrero")                                                               // #1 pedido para obrero
	b := enCurso(t, l)                                                                             // #2 en curso de obrero
	c, _ := l.Crear(pedidor, NuevoEncargo{Titulo: "Limpiar", Pedido: "cache", Para: "cualquiera"}) // #3
	l.Cancelar(pedidor, c.ID, "no")
	ids := func(fs Filtro) []int {
		var out []int
		lista, err := l.Listar(fs)
		if err != nil {
			t.Fatalf("listar: %v", err)
		}
		for _, e := range lista {
			out = append(out, e.ID)
		}
		return out
	}
	if got := ids(Filtro{Que: "todos"}); len(got) != 3 {
		t.Fatalf("todos: %v", got)
	}
	if got := ids(Filtro{Que: "abiertos"}); len(got) != 2 {
		t.Fatalf("abiertos: %v", got)
	}
	if got := ids(Filtro{Que: "para_mi", Para: obrero}); len(got) != 1 || got[0] != a.ID {
		t.Fatalf("para_mi: %v", got)
	}
	if got := ids(Filtro{Que: "mios", Para: obrero}); len(got) != 1 || got[0] != b.ID {
		t.Fatalf("mios obrero: %v", got)
	}
	if got := ids(Filtro{Que: "mios", Para: pedidor}); len(got) != 3 {
		t.Fatalf("mios pedidor: %v", got)
	}
	if got := ids(Filtro{Que: "todos", Estado: Cancelado}); len(got) != 1 || got[0] != c.ID {
		t.Fatalf("estado: %v", got)
	}
	if got := ids(Filtro{Que: "todos", Texto: "CACHE"}); len(got) != 1 || got[0] != c.ID {
		t.Fatalf("texto: %v", got)
	}
	if got := ids(Filtro{Que: "todos", Agente: "token:obrero"}); len(got) != 2 {
		t.Fatalf("agente: %v", got)
	}
}

func TestErrorDeLecturaSePropaga(t *testing.T) {
	dir := t.TempDir()
	// Un directorio donde va el archivo: leerlo da un error que no es "no existe".
	if err := os.MkdirAll(filepath.Join(dir, ".cogo", "encargos.jsonl"), 0o755); err != nil {
		t.Fatal(err)
	}
	l := abrirConReloj(dir)
	if _, err := l.Crear(pedidor, NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"}); err == nil || errors.Is(err, ErrNoExiste) {
		t.Fatalf("crear: %v", err)
	}
	if _, err := l.Ver(1); err == nil || errors.Is(err, ErrNoExiste) {
		t.Fatalf("ver: %v", err)
	}
	if _, err := l.Tomar(obrero, 1); err == nil || errors.Is(err, ErrNoExiste) {
		t.Fatalf("tomar: %v", err)
	}
	if got, err := l.Listar(Filtro{Que: "todos"}); err == nil || len(got) != 0 {
		t.Fatalf("listar: %v %v", got, err)
	}
}

func TestCompartidoDevuelveElMismoLibro(t *testing.T) {
	dir := t.TempDir()
	a := Compartido(dir, nil)
	b := Compartido(filepath.Join(dir, "."), nil)
	if a != b {
		t.Fatal("la misma carpeta debe dar el mismo Libro (un solo cerrojo)")
	}
	if c := Compartido(t.TempDir(), nil); c == a {
		t.Fatal("otra carpeta debe dar otro Libro")
	}
}
