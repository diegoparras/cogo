package edificio

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

// Proceso es un `cogo serve --detras-de-porteria` en marcha.
type Proceso interface {
	Direccion() string                 // "127.0.0.1:43123"
	Listo(ctx context.Context) error   // espera /healthz
	Apagar(gracia time.Duration) error // aviso (SIGTERM / Interrupt) y, al vencer la gracia, a la fuerza
	Termino() <-chan struct{}          // se cierra cuando el proceso terminó, por lo que sea
}

// Arrancador lanza el proceso de una oficina con el secreto que le da la portería.
type Arrancador interface {
	Arrancar(o Oficina, secreto string) (Proceso, error)
}

var (
	ErrLleno           = errors.New("Hay demasiadas oficinas trabajando a la vez. Probá de nuevo en unos segundos.")
	ErrEdificioCerrado = errors.New("El edificio se está apagando. Probá de nuevo en un rato.")
	ErrConProblemas    = errors.New("Esta oficina se cayó varias veces seguidas y está con problemas. Una titular puede volver a intentar desde el hall.")
)

const (
	maxPorDefecto      = 20
	quietaPorDefecto   = 15 * time.Minute
	prenderPorDefecto  = 10 * time.Second
	graciaPorDefecto   = 10 * time.Second
	ventanaCaidas      = 5 * time.Minute
	caidasParaProblema = 3
)

// OpcionesEncargado: lo que está en cero toma el valor por defecto. Max sale también de
// COGO_EDIFICIO_MAX_PRENDIDAS.
type OpcionesEncargado struct {
	Max                     int
	Quieta, Prender, Gracia time.Duration
	Ahora                   func() time.Time
}

// intento es un arranque en curso: los que llegan mientras tanto esperan a que termine.
type intento struct {
	hecho chan struct{}
	err   error
}

// estado es lo que el encargado sabe de una oficina. Sobrevive al proceso: guarda las caídas.
type estado struct {
	o          Oficina
	proc       Proceso
	secreto    string
	prendiendo *intento
	apagando   chan struct{} // abierto mientras se le está apagando el proceso
	enUso      int           // pedidos sin soltar
	ultimo     time.Time     // el último movimiento: prender o soltar
	caidas     []time.Time
	problemas  bool
	zombi      Proceso // un proceso que no murió al apagarlo: mientras viva no se prende otro
}

// Encargado prende y apaga el proceso de cada oficina. No lee el disco del edificio.
type Encargado struct {
	arr Arrancador
	opt OpcionesEncargado

	mu      sync.Mutex
	ofs     map[string]*estado
	cerrado bool // ApagarTodas: ya no se prende nada

	// topeTermino es lo que se espera a que un proceso termine de verdad después de Apagar.
	topeTermino time.Duration
}

func NuevoEncargado(a Arrancador, o OpcionesEncargado) *Encargado {
	if o.Max <= 0 {
		if n, err := strconv.Atoi(os.Getenv("COGO_EDIFICIO_MAX_PRENDIDAS")); err == nil && n > 0 {
			o.Max = n
		} else {
			o.Max = maxPorDefecto
		}
	}
	if o.Quieta <= 0 {
		o.Quieta = quietaPorDefecto
	}
	if o.Prender <= 0 {
		o.Prender = prenderPorDefecto
	}
	if o.Gracia <= 0 {
		o.Gracia = graciaPorDefecto
	}
	if o.Ahora == nil {
		o.Ahora = time.Now
	}
	return &Encargado{arr: a, opt: o, ofs: map[string]*estado{}, topeTermino: o.Gracia + 5*time.Second}
}

func secretoNuevo() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// verCaida anota que el proceso terminó solo, si pasó. Con el candado tomado.
func (e *Encargado) verCaida(st *estado) {
	if st.proc == nil {
		return
	}
	select {
	case <-st.proc.Termino():
		st.proc = nil
		e.anotarCaida(st)
	default:
	}
}

// anotarCaida suma una caída y, a la tercera dentro de la ventana, marca la oficina con problemas.
func (e *Encargado) anotarCaida(st *estado) {
	ahora := e.opt.Ahora()
	vivas := st.caidas[:0]
	for _, c := range st.caidas {
		if ahora.Sub(c) < ventanaCaidas {
			vivas = append(vivas, c)
		}
	}
	st.caidas = append(vivas, ahora)
	if len(st.caidas) >= caidasParaProblema {
		st.problemas = true
	}
}

func (e *Encargado) estadoDe(o Oficina) *estado {
	st := e.ofs[o.ID]
	if st == nil {
		st = &estado{}
		e.ofs[o.ID] = st
	}
	st.o = o
	return st
}

// tomar saca el proceso de la oficina para apagarlo afuera del candado. Con el candado tomado.
func (st *estado) tomar() (Proceso, chan struct{}) {
	p := st.proc
	st.proc = nil
	st.apagando = make(chan struct{})
	return p, st.apagando
}

// matar apaga el proceso y espera a que termine de verdad (hasta topeTermino), anotando el error con el id. Sin el
// candado. Devuelve true si sigue vivo.
func (e *Encargado) matar(id string, p Proceso) (vivo bool) {
	if err := p.Apagar(e.opt.Gracia); err != nil {
		log.Printf("edificio: no se pudo apagar la oficina %s: %v", id, err)
	}
	espera := time.NewTimer(e.topeTermino)
	defer espera.Stop()
	select {
	case <-p.Termino():
		return false
	case <-espera.C:
		log.Printf("edificio: la oficina %s sigue viva después de apagarla", id)
		return true
	}
}

// apagarTomado apaga el proceso que se sacó con tomar y avisa a los que esperaban. Sin el candado.
// No avisa que terminó hasta que el proceso terminó de verdad: si no, dos procesos podrían compartir carpeta.
// Si al vencer el tope sigue vivo, queda como zombi y la oficina con problemas hasta que Reintentar lo vea muerto.
func (e *Encargado) apagarTomado(st *estado, p Proceso, ch chan struct{}) {
	e.mu.Lock()
	id := st.o.ID
	e.mu.Unlock()
	vivo := e.matar(id, p)
	e.mu.Lock()
	if vivo {
		st.problemas, st.zombi = true, p
	}
	st.apagando = nil
	e.mu.Unlock()
	close(ch)
}

// Usar devuelve la dirección y el secreto del proceso de la oficina, prendiéndolo si hace falta. Mientras no se
// llame a soltar, la oficina cuenta como trabajando y no se apaga por quieta ni para hacerle lugar a otra.
func (e *Encargado) Usar(ctx context.Context, o Oficina) (direccion, secreto string, soltar func(), err error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", "", nil, err
		}
		e.mu.Lock()
		if e.cerrado {
			e.mu.Unlock()
			return "", "", nil, ErrEdificioCerrado
		}
		st := e.estadoDe(o)
		e.verCaida(st)
		if st.problemas {
			e.mu.Unlock()
			return "", "", nil, ErrConProblemas
		}
		if st.apagando != nil { // se está apagando: espero y vuelvo a mirar
			ch := st.apagando
			e.mu.Unlock()
			if err := esperar(ctx, ch); err != nil {
				return "", "", nil, err
			}
			continue
		}
		if st.prendiendo != nil { // otro la está prendiendo: me sumo
			in := st.prendiendo
			st.enUso++
			e.mu.Unlock()
			if err := esperar(ctx, in.hecho); err != nil {
				e.soltarDe(st)
				return "", "", nil, err
			}
			if in.err != nil {
				e.soltarDe(st)
				return "", "", nil, in.err
			}
			e.mu.Lock()
			if st.proc == nil { // se cayó justo después de prender: que vuelva a intentar desde cero
				e.mu.Unlock()
				e.soltarDe(st)
				continue
			}
			d, s := st.proc.Direccion(), st.secreto
			e.mu.Unlock()
			return d, s, e.soltador(st), nil
		}
		if st.proc != nil {
			st.enUso++
			d, s := st.proc.Direccion(), st.secreto
			e.mu.Unlock()
			return d, s, e.soltador(st), nil
		}

		// Hay que prender. Primero, lugar.
		if espera, err := e.hacerLugar(st); err != nil {
			e.mu.Unlock()
			return "", "", nil, err
		} else if espera != nil {
			e.mu.Unlock()
			if err := esperar(ctx, espera); err != nil {
				return "", "", nil, err
			}
			continue
		}
		in := &intento{hecho: make(chan struct{})}
		st.prendiendo = in
		st.enUso++
		e.mu.Unlock()
		return e.prender(st, in, o)
	}
}

// hacerLugar se asegura de que haya lugar para una oficina más. Con el candado tomado, y lo suelta si tiene que
// apagar a otra (devuelve el canal a esperar). Devuelve ErrLleno si todas están trabajando.
func (e *Encargado) hacerLugar(st *estado) (chan struct{}, error) {
	cuenta := 0
	var victima *estado
	var otraApagando chan struct{}
	for _, x := range e.ofs {
		if x == st {
			continue
		}
		e.verCaida(x)
		if x.proc == nil && x.prendiendo == nil && x.apagando == nil {
			continue
		}
		cuenta++
		if x.apagando != nil {
			otraApagando = x.apagando
			continue
		}
		if x.proc != nil && x.prendiendo == nil && x.enUso == 0 && !x.o.SiemprePrendida &&
			(victima == nil || x.ultimo.Before(victima.ultimo)) {
			victima = x
		}
	}
	if cuenta < e.opt.Max {
		return nil, nil
	}
	if victima != nil {
		p, ch := victima.tomar()
		go e.apagarTomado(victima, p, ch)
		return ch, nil
	}
	if otraApagando != nil { // hay una apagándose: cuando termine, va a haber lugar
		return otraApagando, nil
	}
	return nil, ErrLleno
}

// prender arranca el proceso de la oficina (sin el candado) y avisa a los que esperan.
func (e *Encargado) prender(st *estado, in *intento, o Oficina) (string, string, func(), error) {
	proc, secreto, zombi, err := e.arrancar(o)
	e.mu.Lock()
	st.prendiendo = nil
	if err != nil {
		in.err = err
		e.anotarCaida(st)
		if zombi != nil {
			st.problemas, st.zombi = true, zombi
		}
		st.enUso--
	} else {
		st.proc, st.secreto, st.ultimo = proc, secreto, e.opt.Ahora()
	}
	e.mu.Unlock()
	close(in.hecho)
	if err != nil {
		return "", "", nil, err
	}
	return proc.Direccion(), secreto, e.soltador(st), nil
}

// arrancar prende el proceso. Si no llega a estar listo lo apaga y espera a que muera; si no muere, lo devuelve
// como zombi.
func (e *Encargado) arrancar(o Oficina) (proc Proceso, secreto string, zombi Proceso, err error) {
	secreto, err = secretoNuevo()
	if err != nil {
		return nil, "", nil, err
	}
	proc, err = e.arr.Arrancar(o, secreto)
	if err != nil {
		return nil, "", nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), e.opt.Prender)
	defer cancel()
	if err := proc.Listo(ctx); err != nil {
		if e.matar(o.ID, proc) {
			zombi = proc
		}
		return nil, "", zombi, errors.New("La oficina no llegó a prender: " + err.Error())
	}
	return proc, secreto, nil, nil
}

func esperar(ctx context.Context, ch <-chan struct{}) error {
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// soltador arma el soltar de un pedido: se puede llamar más de una vez.
func (e *Encargado) soltador(st *estado) func() {
	var una sync.Once
	return func() { una.Do(func() { e.soltarDe(st) }) }
}

func (e *Encargado) soltarDe(st *estado) {
	e.mu.Lock()
	st.enUso--
	st.ultimo = e.opt.Ahora()
	e.mu.Unlock()
}

// Revisar apaga las oficinas quietas (sin pedidos en curso, ni siempre prendidas). Lo llama un reloj cada minuto.
func (e *Encargado) Revisar() {
	e.mu.Lock()
	ahora := e.opt.Ahora()
	var wg sync.WaitGroup
	for _, st := range e.ofs {
		e.verCaida(st)
		if st.proc == nil || st.prendiendo != nil || st.apagando != nil || st.enUso > 0 || st.o.SiemprePrendida {
			continue
		}
		if ahora.Sub(st.ultimo) >= e.opt.Quieta {
			p, ch := st.tomar()
			wg.Add(1)
			go func() { defer wg.Done(); e.apagarTomado(st, p, ch) }()
		}
	}
	e.mu.Unlock()
	wg.Wait()
}

// Apagar apaga la oficina aunque tenga pedidos en curso (los cierra el aviso del proceso). Si se está prendiendo,
// espera a que termine y la apaga; si se está apagando, espera a que termine. Vuelve con el proceso ya terminado.
func (e *Encargado) Apagar(id string) {
	for {
		e.mu.Lock()
		st := e.ofs[id]
		if st == nil {
			e.mu.Unlock()
			return
		}
		e.verCaida(st)
		var espera <-chan struct{}
		switch {
		case st.prendiendo != nil:
			espera = st.prendiendo.hecho
		case st.apagando != nil:
			espera = st.apagando
		case st.proc != nil:
			p, ch := st.tomar()
			e.mu.Unlock()
			e.apagarTomado(st, p, ch)
			return
		default:
			e.mu.Unlock()
			return
		}
		e.mu.Unlock()
		<-espera
	}
}

// ApagarTodas cierra el edificio: desde ahí Usar da ErrEdificioCerrado, y apaga todas, a la vez, con el mismo aviso
// y la misma espera. Vuelve con todos los procesos terminados.
func (e *Encargado) ApagarTodas() {
	e.mu.Lock()
	e.cerrado = true
	ids := make([]string, 0, len(e.ofs))
	for id := range e.ofs {
		ids = append(ids, id)
	}
	e.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); e.Apagar(id) }()
	}
	wg.Wait()
}

// Estado dice si la oficina está prendida y si está marcada con problemas.
func (e *Encargado) Estado(id string) (prendida, conProblemas bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.ofs[id]
	if st == nil {
		return false, false
	}
	e.verCaida(st)
	return st.proc != nil, st.problemas
}

// Reintentar limpia las caídas y la marca de problemas: la próxima vez se vuelve a intentar prender. Si quedó un
// proceso que no murió, primero vuelve a apagarlo y esperarlo; si sigue vivo, la oficina sigue con problemas.
func (e *Encargado) Reintentar(id string) {
	e.mu.Lock()
	st := e.ofs[id]
	if st == nil {
		e.mu.Unlock()
		return
	}
	z := st.zombi
	e.mu.Unlock()
	if z != nil && e.matar(id, z) {
		return
	}
	e.mu.Lock()
	st.zombi = nil
	st.caidas, st.problemas = nil, false
	e.mu.Unlock()
}

// Actualizar le avisa al encargado que la ficha de la oficina cambió (por ejemplo «siempre prendida»): sin esto sólo
// se entera la próxima vez que se la usa. Si el encargado todavía no sabe nada de ella, no hace nada.
func (e *Encargado) Actualizar(o Oficina) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if st := e.ofs[o.ID]; st != nil {
		st.o = o
	}
}

// Mirar devuelve la dirección y el secreto de la oficina sólo si ya está prendida y lista, sin prenderla y sin
// contarla como en uso: sirve para asomarse (el semáforo del hall) sin mantenerla despierta.
func (e *Encargado) Mirar(id string) (direccion, secreto string, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.ofs[id]
	if st == nil {
		return "", "", false
	}
	e.verCaida(st)
	if st.proc == nil || st.prendiendo != nil || st.apagando != nil {
		return "", "", false
	}
	return st.proc.Direccion(), st.secreto, true
}
