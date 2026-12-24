package edificio

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// procFalso es un proceso que no existe: se «cae» cerrando su canal.
type procFalso struct {
	dir     string
	secreto string
	termino chan struct{}
	una     sync.Once
	apagado atomic.Bool
	listo   func(ctx context.Context) error
	cierra  chan struct{} // si no es nil, tras Apagar el proceso sólo termina cuando se cierra
}

func (p *procFalso) Direccion() string { return p.dir }
func (p *procFalso) Listo(ctx context.Context) error {
	if p.listo != nil {
		return p.listo(ctx)
	}
	return nil
}
func (p *procFalso) Apagar(time.Duration) error {
	p.apagado.Store(true)
	if p.cierra != nil {
		go func() { <-p.cierra; p.caer() }()
		return nil
	}
	p.caer()
	return nil
}
func (p *procFalso) Termino() <-chan struct{} { return p.termino }
func (p *procFalso) caer()                    { p.una.Do(func() { close(p.termino) }) }

// arrancadorFalso cuenta arranques y guarda los procesos que armó.
type arrancadorFalso struct {
	mu       sync.Mutex
	n        int
	procs    map[string][]*procFalso
	falla    error
	demora   chan struct{} // si no es nil, Arrancar espera a que se cierre
	listo    func(ctx context.Context) error
	cierra   chan struct{} // se le pasa a cada proceso (ver procFalso.cierra)
	entraron atomic.Int32
}

func (a *arrancadorFalso) Arrancar(o Oficina, secreto string) (Proceso, error) {
	a.entraron.Add(1)
	if a.demora != nil {
		<-a.demora
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.falla != nil {
		return nil, a.falla
	}
	a.n++
	p := &procFalso{dir: "127.0.0.1:1", secreto: secreto, termino: make(chan struct{}), listo: a.listo, cierra: a.cierra}
	if a.procs == nil {
		a.procs = map[string][]*procFalso{}
	}
	a.procs[o.ID] = append(a.procs[o.ID], p)
	return p, nil
}

func (a *arrancadorFalso) arranques() int { a.mu.Lock(); defer a.mu.Unlock(); return a.n }
func (a *arrancadorFalso) ultimo(id string) *procFalso {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.procs[id]
	return l[len(l)-1]
}

// relojFalso se mueve a mano.
type relojFalso struct {
	mu sync.Mutex
	t  time.Time
}

func (r *relojFalso) Ahora() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *relojFalso) Sumar(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

// esperarEnUso espera (con tope) a que n pedidos estén sumados a la oficina: así se sabe que los demás ya esperan
// el arranque en curso.
func esperarEnUso(t *testing.T, e *Encargado, id string, n int) {
	t.Helper()
	limite := time.Now().Add(5 * time.Second)
	for {
		e.mu.Lock()
		st := e.ofs[id]
		llegaron := st != nil && st.enUso >= n
		e.mu.Unlock()
		if llegaron {
			return
		}
		if time.Now().After(limite) {
			t.Fatalf("no llegaron %d pedidos a esperar", n)
		}
		time.Sleep(time.Millisecond)
	}
}

// esperarApagado espera (con tope) a que el proceso haya recibido el aviso de apagar.
func esperarApagado(t *testing.T, a *arrancadorFalso, id string) {
	t.Helper()
	limite := time.Now().Add(5 * time.Second)
	for !a.ultimo(id).apagado.Load() {
		if time.Now().After(limite) {
			t.Fatal("el proceso no recibió el aviso de apagar")
		}
		time.Sleep(time.Millisecond)
	}
}

func nuevoReloj() *relojFalso { return &relojFalso{t: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)} }

func encargadoDePrueba(a Arrancador, r *relojFalso, max int) *Encargado {
	return NuevoEncargado(a, OpcionesEncargado{Max: max, Quieta: 15 * time.Minute, Prender: time.Second, Gracia: time.Second, Ahora: r.Ahora})
}

func of(id string) Oficina { return Oficina{ID: id, Carpeta: "/edificio/" + id} }

func TestUsarPrendeUnaVez(t *testing.T) {
	a := &arrancadorFalso{demora: make(chan struct{})}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	var wg sync.WaitGroup
	secretos := make([]string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dir, sec, soltar, err := e.Usar(context.Background(), of("ana"))
			if err != nil || dir == "" {
				t.Errorf("Usar: %q %v", dir, err)
				return
			}
			secretos[i] = sec
			soltar()
		}()
	}
	// Dejo que alguno entre a esperar y suelto el arranque.
	esperarEnUso(t, e, "ana", 10)
	close(a.demora)
	wg.Wait()
	if a.entraron.Load() != 1 || a.arranques() != 1 {
		t.Fatalf("arranques: %d (entraron %d), quería 1", a.arranques(), a.entraron.Load())
	}
	for _, s := range secretos {
		if s == "" || s != secretos[0] {
			t.Fatalf("todos tienen que recibir el mismo secreto: %v", secretos)
		}
	}
}

func TestSiFallaElArranqueTodosRecibenElError(t *testing.T) {
	a := &arrancadorFalso{demora: make(chan struct{}), falla: errors.New("no arranca")}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	var wg sync.WaitGroup
	var fallaron atomic.Int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, _, err := e.Usar(context.Background(), of("ana")); err != nil {
				fallaron.Add(1)
			}
		}()
	}
	esperarEnUso(t, e, "ana", 6)
	close(a.demora)
	wg.Wait()
	if a.entraron.Load() != 1 {
		t.Fatalf("Arrancar se llamó %d veces, quería 1", a.entraron.Load())
	}
	if fallaron.Load() != 6 {
		t.Fatalf("fallaron %d de 6", fallaron.Load())
	}
	if p, _ := e.Estado("ana"); p {
		t.Fatal("no tendría que figurar prendida")
	}
}

func TestSecretoNuevoEnCadaArranque(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	_, s1, soltar, _ := e.Usar(context.Background(), of("ana"))
	soltar()
	e.Apagar("ana")
	_, s2, soltar, err := e.Usar(context.Background(), of("ana"))
	if err != nil {
		t.Fatal(err)
	}
	soltar()
	if s1 == "" || s2 == "" || s1 == s2 {
		t.Fatalf("secretos: %q %q", s1, s2)
	}
	if a.ultimo("ana").secreto != s2 {
		t.Fatal("el proceso tiene que haber recibido el secreto que devuelve Usar")
	}
}

func TestSeApagaQuieta(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	_, _, soltar, _ := e.Usar(context.Background(), of("ana"))
	_, _, sinSoltar, _ := e.Usar(context.Background(), of("bea"))
	_ = sinSoltar
	soltar()
	r.Sumar(14 * time.Minute)
	e.Revisar()
	if p, _ := e.Estado("ana"); !p {
		t.Fatal("a los 14 minutos todavía no se apaga")
	}
	r.Sumar(time.Minute)
	e.Revisar()
	if p, _ := e.Estado("ana"); p || !a.ultimo("ana").apagado.Load() {
		t.Fatal("a los 15 minutos quieta se apaga")
	}
	if p, _ := e.Estado("bea"); !p {
		t.Fatal("bea tiene un pedido en curso: no se apaga")
	}
	sinSoltar()
	r.Sumar(15 * time.Minute)
	e.Revisar()
	if p, _ := e.Estado("bea"); p {
		t.Fatal("soltada y quieta, se apaga")
	}
}

func TestSoltarVuelveAContarLaQuietud(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	_, _, soltar, _ := e.Usar(context.Background(), of("ana"))
	r.Sumar(40 * time.Minute) // mucho trabajo
	e.Revisar()
	soltar()
	soltar() // soltar dos veces no descuenta de más
	e.Revisar()
	if p, _ := e.Estado("ana"); !p {
		t.Fatal("recién soltada no se apaga: la quietud cuenta desde que soltó")
	}
}

func TestSiemprePrendidaNoSeApaga(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	o := of("ana")
	o.SiemprePrendida = true
	_, _, soltar, _ := e.Usar(context.Background(), o)
	soltar()
	r.Sumar(5 * time.Hour)
	e.Revisar()
	if p, _ := e.Estado("ana"); !p {
		t.Fatal("una siempre prendida no se apaga por quieta")
	}
}

func TestTopeApagaLaMasQuieta(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 2)
	siempre := of("fija")
	siempre.SiemprePrendida = true
	_, _, s1, _ := e.Usar(context.Background(), siempre)
	s1()
	r.Sumar(time.Minute)
	_, _, s2, _ := e.Usar(context.Background(), of("vieja"))
	s2()
	// Con el tope en 2 y dos prendidas, la tercera apaga a «vieja», no a «fija» (que es más quieta).
	_, _, s3, err := e.Usar(context.Background(), of("nueva"))
	if err != nil {
		t.Fatal(err)
	}
	s3()
	if p, _ := e.Estado("vieja"); p {
		t.Fatal("tendría que haberse apagado la más quieta que no es fija")
	}
	if p, _ := e.Estado("fija"); !p {
		t.Fatal("la siempre prendida no se toca")
	}
	if p, _ := e.Estado("nueva"); !p {
		t.Fatal("la nueva tendría que estar prendida")
	}
}

func TestTopeEligeLaDeMasTiempoQuieta(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 2)
	_, _, s, _ := e.Usar(context.Background(), of("a1"))
	s()
	r.Sumar(time.Minute)
	_, _, s, _ = e.Usar(context.Background(), of("a2"))
	s()
	r.Sumar(time.Minute)
	if _, _, s, err := e.Usar(context.Background(), of("a3")); err != nil {
		t.Fatal(err)
	} else {
		s()
	}
	if p, _ := e.Estado("a1"); p {
		t.Fatal("a1 es la más quieta")
	}
	if p, _ := e.Estado("a2"); !p {
		t.Fatal("a2 sigue")
	}
}

func TestTopeTodasTrabajando(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 2)
	_, _, s1, _ := e.Usar(context.Background(), of("a1"))
	_, _, s2, _ := e.Usar(context.Background(), of("a2"))
	if _, _, _, err := e.Usar(context.Background(), of("a3")); !errors.Is(err, ErrLleno) {
		t.Fatalf("quería ErrLleno, vino %v", err)
	}
	s1()
	if _, _, s, err := e.Usar(context.Background(), of("a3")); err != nil {
		t.Fatalf("con un lugar libre tiene que entrar: %v", err)
	} else {
		s()
	}
	s2()
}

func TestTodasSiemprePrendidasDaLleno(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 1)
	o := of("fija")
	o.SiemprePrendida = true
	_, _, s, _ := e.Usar(context.Background(), o)
	s()
	if _, _, _, err := e.Usar(context.Background(), of("otra")); !errors.Is(err, ErrLleno) {
		t.Fatalf("quería ErrLleno, vino %v", err)
	}
}

func TestTresCaidas(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	usar := func(id string) error {
		_, _, s, err := e.Usar(context.Background(), of(id))
		if err == nil {
			s()
		}
		return err
	}
	if err := usar("otra"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := usar("ana"); err != nil {
			t.Fatalf("caída %d: no tendría que dar error todavía: %v", i, err)
		}
		r.Sumar(time.Minute)
		a.ultimo("ana").caer()
	}
	if err := usar("ana"); !errors.Is(err, ErrConProblemas) {
		t.Fatalf("quería ErrConProblemas, vino %v", err)
	}
	if _, malas := e.Estado("ana"); !malas {
		t.Fatal("Estado tiene que decir con problemas")
	}
	if a.arranques() != 4 { // otra + 3 de ana
		t.Fatalf("arranques: %d", a.arranques())
	}
	if err := usar("otra"); err != nil {
		t.Fatalf("las otras siguen: %v", err)
	}
	e.Reintentar("ana")
	if err := usar("ana"); err != nil {
		t.Fatalf("después de Reintentar vuelve a prender: %v", err)
	}
	if _, malas := e.Estado("ana"); malas {
		t.Fatal("Reintentar lo limpia")
	}
}

func TestCaidasViejasNoCuentan(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	for i := 0; i < 5; i++ {
		_, _, s, err := e.Usar(context.Background(), of("ana"))
		if err != nil {
			t.Fatalf("vuelta %d: %v", i, err)
		}
		s()
		a.ultimo("ana").caer()
		r.Sumar(3 * time.Minute) // cada caída queda a más de 5 minutos de la tercera anterior
	}
}

func TestSiTerminaSoloElProximoUsarLaPrendeDeNuevo(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	_, _, s, _ := e.Usar(context.Background(), of("ana"))
	s()
	a.ultimo("ana").caer()
	if p, _ := e.Estado("ana"); p {
		t.Fatal("caída, no está prendida")
	}
	_, _, s, err := e.Usar(context.Background(), of("ana"))
	if err != nil {
		t.Fatal(err)
	}
	s()
	if a.arranques() != 2 {
		t.Fatalf("arranques: %d", a.arranques())
	}
}

func TestNoPrendeAPorTiempo(t *testing.T) {
	a := &arrancadorFalso{listo: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }}
	e := NuevoEncargado(a, OpcionesEncargado{Max: 5, Prender: 30 * time.Millisecond, Gracia: time.Second})
	_, _, _, err := e.Usar(context.Background(), of("ana"))
	if err == nil {
		t.Fatal("tendría que dar error si /healthz no contesta a tiempo")
	}
	if p, _ := e.Estado("ana"); p {
		t.Fatal("no tiene que quedar prendida")
	}
	if !a.ultimo("ana").apagado.Load() {
		t.Fatal("el proceso a medio prender se apaga")
	}
}

func TestUsarConContextoCancelado(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Con la oficina ya prendida no hace falta esperar; con el contexto muerto y sin prender, tampoco prende.
	if _, _, _, err := e.Usar(ctx, of("ana")); err == nil {
		t.Fatal("con el contexto cancelado no tendría que prender")
	}
	if a.arranques() != 0 {
		t.Fatal("no tendría que haber arrancado nada")
	}
}

func TestApagarYApagarTodas(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	for _, id := range []string{"a1", "a2", "a3"} {
		_, _, s, _ := e.Usar(context.Background(), of(id))
		_ = s // sin soltar: Apagar apaga igual
	}
	e.Apagar("a1")
	if p, _ := e.Estado("a1"); p || !a.ultimo("a1").apagado.Load() {
		t.Fatal("Apagar apaga aunque tenga pedidos")
	}
	e.ApagarTodas()
	for _, id := range []string{"a2", "a3"} {
		if p, _ := e.Estado(id); p || !a.ultimo(id).apagado.Load() {
			t.Fatalf("%s sigue prendida", id)
		}
	}
	e.Apagar("noexiste") // no revienta
}

func TestUsarYRevisarEnParalelo(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 3)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids := []string{"a", "b", "c", "d", "e"}
			for j := 0; j < 30; j++ {
				if _, _, s, err := e.Usar(context.Background(), of(ids[(i+j)%5])); err == nil {
					s()
				} else if !errors.Is(err, ErrLleno) {
					t.Errorf("error inesperado: %v", err)
				}
				r.Sumar(time.Minute)
				e.Revisar()
			}
		}()
	}
	wg.Wait()
	e.ApagarTodas()
}

func TestAmbientePermitido(t *testing.T) {
	entorno := []string{
		"PATH=/bin", "HOME=/root", "TZ=UTC", "COGO_AUDIT_MAX=5", "COGO_MOTOR=x",
		"COGO_JEV_API_KEY=j", "COGO_GITHUB_TOKEN=g", "COGO_LLM_API_KEY=l", "COGO_MCP_TOKEN=m",
		"LOCKATUS_ISSUER=i", "COGO_VAULT=/otra", "COGO_PORTERIA_SECRETO=viejo",
	}
	comun := Ambiente(Oficina{ID: "ana", Carpeta: "/edificio/ana"}, entorno)
	for _, k := range []string{"COGO_JEV_API_KEY", "COGO_GITHUB_TOKEN", "COGO_LLM_API_KEY", "COGO_MCP_TOKEN", "LOCKATUS_ISSUER", "COGO_PORTERIA_SECRETO"} {
		if tiene(comun, k) {
			t.Errorf("la oficina común no tendría que tener %s", k)
		}
	}
	for _, v := range []string{"PATH=/bin", "HOME=/root", "TZ=UTC", "COGO_AUDIT_MAX=5", "COGO_MOTOR=x", "COGO_VAULT=/edificio/ana"} {
		if !slices.Contains(comun, v) {
			t.Errorf("falta %s en %v", v, comun)
		}
	}
	if len(comun) != 6 {
		t.Errorf("sobran variables: %v", comun)
	}

	heredera := Ambiente(Oficina{ID: "diego", Carpeta: "/edificio/diego", HeredaEntorno: true}, append(entorno,
		"AUTH_MODE=a", "SECRET_KEY=s", "COOKIE_SECURE=1", "COGO_TRUSTED_PROXIES=p", "COGO_ALLOW_INSECURE=1",
		"COGO_ADMINS=x@y", "COGO_EDIFICIO_DIR=/e", "COGO_EDIFICIO_MAX_PRENDIDAS=3", "LOCKATUS_CLIENT=c", "OTRA=ok",
		"COGO_MODO=edificio"))
	for _, k := range []string{"COGO_JEV_API_KEY", "COGO_GITHUB_TOKEN", "COGO_LLM_API_KEY", "OTRA"} {
		if !tiene(heredera, k) {
			t.Errorf("la que hereda tendría que tener %s", k)
		}
	}
	for _, k := range []string{"COGO_MCP_TOKEN", "LOCKATUS_ISSUER", "LOCKATUS_CLIENT", "AUTH_MODE", "SECRET_KEY", "COOKIE_SECURE",
		"COGO_TRUSTED_PROXIES", "COGO_ALLOW_INSECURE", "COGO_ADMINS", "COGO_EDIFICIO_DIR", "COGO_EDIFICIO_MAX_PRENDIDAS", "COGO_PORTERIA_SECRETO",
		"COGO_MODO"} {
		if tiene(heredera, k) {
			t.Errorf("la que hereda no tendría que tener %s", k)
		}
	}
	// COGO_VAULT sale siempre de la carpeta de la oficina, una sola vez.
	n := 0
	for _, kv := range heredera {
		if strings.HasPrefix(kv, "COGO_VAULT=") {
			n++
			if kv != "COGO_VAULT=/edificio/diego" {
				t.Errorf("COGO_VAULT: %s", kv)
			}
		}
	}
	if n != 1 {
		t.Errorf("COGO_VAULT %d veces", n)
	}
}

func tiene(env []string, clave string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, clave+"=") {
			return true
		}
	}
	return false
}

func TestApagarDuranteUnArranqueDejaLaOficinaApagada(t *testing.T) {
	a := &arrancadorFalso{demora: make(chan struct{})}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	usado := make(chan struct{})
	go func() {
		defer close(usado)
		if _, _, s, err := e.Usar(context.Background(), of("ana")); err == nil {
			s()
		}
	}()
	esperarEnUso(t, e, "ana", 1)
	apagada := make(chan struct{})
	go func() { e.Apagar("ana"); close(apagada) }()
	select {
	case <-apagada:
		t.Fatal("Apagar no puede volver mientras se está prendiendo")
	case <-time.After(30 * time.Millisecond):
	}
	close(a.demora)
	<-usado
	<-apagada
	if p, _ := e.Estado("ana"); p || !a.ultimo("ana").apagado.Load() {
		t.Fatal("la oficina tiene que quedar apagada")
	}
}

func TestApagarTodasEsperaALaQueSeEstabaApagando(t *testing.T) {
	a := &arrancadorFalso{cierra: make(chan struct{})}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	_, _, s, _ := e.Usar(context.Background(), of("ana"))
	s()
	r.Sumar(20 * time.Minute)
	go e.Revisar() // la empieza a apagar: el proceso tarda en terminar
	esperarApagado(t, a, "ana")
	terminada := make(chan struct{})
	go func() { e.ApagarTodas(); close(terminada) }()
	select {
	case <-terminada:
		t.Fatal("ApagarTodas no puede volver con un proceso todavía vivo")
	case <-time.After(30 * time.Millisecond):
	}
	close(a.cierra)
	<-terminada
}

func TestUsarDespuesDeApagarTodasDaError(t *testing.T) {
	a := &arrancadorFalso{}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	_, _, s, _ := e.Usar(context.Background(), of("ana"))
	s()
	e.ApagarTodas()
	if _, _, _, err := e.Usar(context.Background(), of("ana")); !errors.Is(err, ErrEdificioCerrado) {
		t.Fatalf("quería ErrEdificioCerrado, vino %v", err)
	}
	if _, _, _, err := e.Usar(context.Background(), of("nueva")); !errors.Is(err, ErrEdificioCerrado) {
		t.Fatalf("quería ErrEdificioCerrado, vino %v", err)
	}
	if a.arranques() != 1 {
		t.Fatalf("arranques: %d", a.arranques())
	}
}

func TestNoSePrendeDeNuevoHastaQueElViejoTermina(t *testing.T) {
	a := &arrancadorFalso{cierra: make(chan struct{})}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	_, _, s, _ := e.Usar(context.Background(), of("ana"))
	s()
	go e.Apagar("ana")
	esperarApagado(t, a, "ana")
	hecho := make(chan error, 1)
	go func() {
		_, _, s, err := e.Usar(context.Background(), of("ana"))
		if err == nil {
			s()
		}
		hecho <- err
	}()
	time.Sleep(30 * time.Millisecond)
	if a.arranques() != 1 {
		t.Fatal("no se puede arrancar otro mientras el viejo no terminó")
	}
	close(a.cierra)
	if err := <-hecho; err != nil {
		t.Fatal(err)
	}
	if a.arranques() != 2 {
		t.Fatalf("arranques: %d", a.arranques())
	}
}

func TestSiElViejoNoTerminaLaOficinaQuedaConProblemas(t *testing.T) {
	a := &arrancadorFalso{cierra: make(chan struct{})} // nunca se cierra: el proceso no muere
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	e.topeTermino = 30 * time.Millisecond
	_, _, s, _ := e.Usar(context.Background(), of("ana"))
	s()
	e.Apagar("ana")
	if _, malas := e.Estado("ana"); !malas {
		t.Fatal("tendría que quedar con problemas")
	}
	if _, _, _, err := e.Usar(context.Background(), of("ana")); !errors.Is(err, ErrConProblemas) {
		t.Fatalf("quería ErrConProblemas, vino %v", err)
	}
	e.Reintentar("ana")
	close(a.cierra)
}

func TestReintentarNoPrendeOtroConElViejoVivo(t *testing.T) {
	a := &arrancadorFalso{cierra: make(chan struct{})}
	e := encargadoDePrueba(a, nuevoReloj(), 5)
	e.topeTermino = 30 * time.Millisecond
	_, _, s, _ := e.Usar(context.Background(), of("ana"))
	s()
	e.Apagar("ana") // el viejo no muere: queda como zombi
	e.Reintentar("ana")
	if _, _, _, err := e.Usar(context.Background(), of("ana")); !errors.Is(err, ErrConProblemas) {
		t.Fatalf("con el viejo vivo quería ErrConProblemas, vino %v", err)
	}
	if a.arranques() != 1 {
		t.Fatalf("no se puede arrancar otro: arranques %d", a.arranques())
	}
	close(a.cierra) // el viejo por fin termina
	e.Reintentar("ana")
	_, _, s, err := e.Usar(context.Background(), of("ana"))
	if err != nil {
		t.Fatalf("muerto el viejo tiene que prender: %v", err)
	}
	s()
	if a.arranques() != 2 {
		t.Fatalf("arranques: %d", a.arranques())
	}
}

func TestArranqueFallidoEsperaAQueElColgadoMuera(t *testing.T) {
	a := &arrancadorFalso{cierra: make(chan struct{}), listo: func(context.Context) error { return errors.New("no contesta") }}
	e := NuevoEncargado(a, OpcionesEncargado{Max: 5, Prender: 20 * time.Millisecond, Gracia: time.Second})
	e.topeTermino = 30 * time.Millisecond
	if _, _, _, err := e.Usar(context.Background(), of("ana")); err == nil {
		t.Fatal("tendría que fallar")
	}
	if _, malas := e.Estado("ana"); !malas {
		t.Fatal("con el colgado vivo, la oficina queda con problemas")
	}
	e.Reintentar("ana")
	if _, _, _, err := e.Usar(context.Background(), of("ana")); !errors.Is(err, ErrConProblemas) {
		t.Fatalf("quería ErrConProblemas, vino %v", err)
	}
	if a.arranques() != 1 {
		t.Fatalf("no se puede arrancar otro con el colgado vivo: %d", a.arranques())
	}
	close(a.cierra)
	a.listo = nil
	e.Reintentar("ana")
	if _, _, s, err := e.Usar(context.Background(), of("ana")); err != nil {
		t.Fatalf("muerto el colgado tiene que prender: %v", err)
	} else {
		s()
	}
}

func TestActualizarHaceQueUnaOficinaYaPrendidaNoSeApague(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	o := of("ana")
	_, _, soltar, err := e.Usar(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	soltar()
	// Se marca «siempre prendida» con la oficina ya prendida: sin Actualizar, el encargado no se entera.
	o.SiemprePrendida = true
	e.Actualizar(o)
	r.Sumar(2 * time.Hour)
	e.Revisar()
	if p, _ := e.Estado("ana"); !p {
		t.Fatal("una oficina marcada siempre prendida no se apaga por quieta")
	}
	// Y al revés: desmarcada, vuelve a apagarse.
	o.SiemprePrendida = false
	e.Actualizar(o)
	e.Revisar()
	if p, _ := e.Estado("ana"); p {
		t.Fatal("desmarcada y quieta, se apaga")
	}
	// Una que el encargado no conoce no se inventa.
	e.Actualizar(of("nadie"))
	if p, pr := e.Estado("nadie"); p || pr {
		t.Fatal("Actualizar no prende ni crea estado")
	}
}

func TestMirarSoloSiEstaPrendidaYNoLaCuentaEnUso(t *testing.T) {
	a := &arrancadorFalso{}
	r := nuevoReloj()
	e := encargadoDePrueba(a, r, 5)
	if _, _, ok := e.Mirar("ana"); ok {
		t.Fatal("apagada no se mira")
	}
	_, secreto, soltar, err := e.Usar(context.Background(), of("ana"))
	if err != nil {
		t.Fatal(err)
	}
	soltar()
	dir, sec, ok := e.Mirar("ana")
	if !ok || dir == "" || sec != secreto {
		t.Fatalf("prendida se mira: %q %q %v", dir, sec, ok)
	}
	// Mirar no cuenta como trabajo: pasada la quietud, se apaga igual.
	r.Sumar(20 * time.Minute)
	e.Revisar()
	if _, _, ok := e.Mirar("ana"); ok {
		t.Fatal("quieta se apagó: mirarla no la mantuvo despierta")
	}
}
