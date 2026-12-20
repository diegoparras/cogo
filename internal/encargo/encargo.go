// Package encargo guarda los encargos: un pedido que un agente o una persona le
// hace a otro dentro de una oficina, con un solo dueño, estados, un hilo y una
// entrega.
//
// # POR QUÉ
//
// Cuando varios agentes trabajan juntos hace falta una cola con reglas, no
// notas sueltas: quién lo pidió, quién lo tiene, qué falta, qué entregó. Un
// encargo no es una nota, así que no va al journal.
//
// # CÓMO
//
// Va en `.cogo/encargos.jsonl`, un archivo que sólo se agrega, como
// `internal/decision`. El estado no se guarda: se pliega de los eventos en cada
// lectura. Todas las operaciones toman el cerrojo del Libro, recalculan el
// estado adentro y recién ahí deciden y escriben; así dos agentes que toman a
// la vez nunca quedan los dos de dueños (cada oficina es un solo proceso).
//
// El paquete es puro: no conoce el MCP, la web ni los tokens. Los topes, el OK
// de secretarias y el scrub de secretos (las reglas de la reina) se ponen con
// ConReglas.
package encargo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Mensaje es una línea del hilo.
type Mensaje struct {
	Autor  string    `json:"autor"`
	Texto  string    `json:"texto"`
	Cuando time.Time `json:"cuando"`
}

// Entrega es el resultado: texto y enlaces (un commit, un PR, una nota).
type Entrega struct {
	Resultado string   `json:"resultado"`
	Enlaces   []string `json:"enlaces,omitempty"`
}

// Evento es una línea de la historia de un encargo, tal cual quedó escrita.
type Evento struct {
	Tipo   string    `json:"tipo"`
	Quien  string    `json:"quien,omitempty"`
	Texto  string    `json:"texto,omitempty"`
	Cuando time.Time `json:"cuando"`
}

// Encargo es el estado plegado de un encargo.
type Encargo struct {
	ID       int
	Titulo   string
	Pedido   string
	Proyecto string
	De       string
	Para     string
	Dueno    string
	Padre    int
	Vueltas  int
	Estado   string
	Hilo     []Mensaje
	Entrega  *Entrega
	Creado   time.Time
	Novedad  time.Time
	Historia []Evento

	// DuenoDesde es desde cuándo lo tiene el dueño actual.
	DuenoDesde time.Time
}

// NuevoEncargo es lo que se necesita para crear uno.
type NuevoEncargo struct {
	Titulo, Pedido, Proyecto, Para string
	Padre                          int
	NecesitaOK                     bool
}

// Filtro de Listar. Que: para_mi, mios, abiertos o todos (vacío es todos).
type Filtro struct {
	Para   Actor
	Que    string
	Estado string
	Agente string
	Texto  string
}

// evento es una línea del archivo.
type evento struct {
	Tipo     string    `json:"tipo"`
	ID       int       `json:"id"`
	Quien    string    `json:"quien,omitempty"`
	Texto    string    `json:"texto,omitempty"`
	Cuando   time.Time `json:"cuando"`
	Titulo   string    `json:"titulo,omitempty"`
	Pedido   string    `json:"pedido,omitempty"`
	Proyecto string    `json:"proyecto,omitempty"`
	Para     string    `json:"para,omitempty"`
	Padre    int       `json:"padre,omitempty"`
	EsperaOK bool      `json:"espera_ok,omitempty"`
	Entrega  *Entrega  `json:"entrega,omitempty"`
}

// Libro es el archivo de encargos de una oficina.
type Libro struct {
	ruta   string
	reloj  func() time.Time
	reglas Reglas
	mu     sync.Mutex
}

// Abrir deja el libro listo sobre `<dir>/.cogo/encargos.jsonl`. `ahora` es el
// reloj (nil usa la hora real).
func Abrir(dir string, ahora func() time.Time) *Libro {
	if ahora == nil {
		ahora = func() time.Time { return time.Now().UTC() }
	}
	return &Libro{
		ruta:   filepath.Join(dir, ".cogo", "encargos.jsonl"),
		reloj:  ahora,
		reglas: ReglasPorDefecto(),
	}
}

// ConReglas cambia las reglas del libro y lo devuelve.
func (l *Libro) ConReglas(r Reglas) *Libro {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reglas = r
	return l
}

func (l *Libro) ahora() time.Time { return l.reloj() }

// ---------------------------------------------------------------- lectura

// Ver devuelve un encargo.
func (l *Libro) Ver(id int) (Encargo, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	todos, err := l.plegar()
	if err != nil {
		return Encargo{}, err
	}
	e, ok := todos[id]
	if !ok {
		return Encargo{}, ErrNoExiste
	}
	return *e, nil
}

// Listar devuelve los encargos que cumplen el filtro, por número.
func (l *Libro) Listar(f Filtro) ([]Encargo, error) {
	l.mu.Lock()
	todos, err := l.plegar()
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(todos))
	for id := range todos {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	texto := strings.ToLower(strings.TrimSpace(f.Texto))
	out := []Encargo{}
	for _, id := range ids {
		e := todos[id]
		switch f.Que {
		case "para_mi":
			if e.Estado != Pedido || e.De == f.Para.ID || !llegaA(e.Para, f.Para) {
				continue
			}
		case "mios":
			if e.Dueno != f.Para.ID && e.De != f.Para.ID {
				continue
			}
		case "abiertos":
			if esFinal(e.Estado) {
				continue
			}
		}
		if f.Estado != "" && e.Estado != f.Estado {
			continue
		}
		if f.Agente != "" && e.De != f.Agente && e.Para != f.Agente && e.Dueno != f.Agente {
			continue
		}
		if texto != "" && !strings.Contains(strings.ToLower(e.Titulo+"\n"+e.Pedido), texto) {
			continue
		}
		out = append(out, *e)
	}
	return out, nil
}

// ------------------------------------------------------------- operaciones

// Crear abre un encargo. Queda pedido, o esperando OK si `NecesitaOK`, si lo
// pide un agente que no es un experto de la casa (con OKDeSecretarias) o si el
// hijo pasa el tope de profundidad.
func (l *Libro) Crear(quien Actor, n NuevoEncargo) (Encargo, error) {
	if quien.ID == "" {
		return Encargo{}, ErrInvalido{"falta quién lo pide"}
	}
	titulo, err := l.limpiar(n.Titulo)
	if err != nil {
		return Encargo{}, err
	}
	pedido, err := l.limpiar(n.Pedido)
	if err != nil {
		return Encargo{}, err
	}
	proyecto, err := l.limpiar(n.Proyecto)
	if err != nil {
		return Encargo{}, err
	}
	para := strings.TrimSpace(n.Para)
	if limpio, err := l.limpiar(para); err != nil {
		return Encargo{}, err
	} else if limpio != para {
		return Encargo{}, ErrInvalido{"el destinatario tiene algo que no se puede guardar"}
	}
	switch {
	case titulo == "":
		return Encargo{}, ErrInvalido{"el título no puede estar vacío"}
	case utf8.RuneCountInString(titulo) > MaxTitulo:
		return Encargo{}, ErrInvalido{"el título pasa de 120 caracteres"}
	case pedido == "":
		return Encargo{}, ErrInvalido{"el pedido no puede estar vacío"}
	case utf8.RuneCountInString(pedido) > MaxPedido:
		return Encargo{}, ErrInvalido{"el pedido pasa de 20.000 caracteres"}
	case !paraValido(n.Para):
		return Encargo{}, ErrInvalido{"el destinatario debe ser token:<nombre>, rol:experto, rol:secretaria o cualquiera"}
	}
	if err := campoCorto(n.Para, "el destinatario", MaxCampo); err != nil {
		return Encargo{}, err
	}
	if err := campoCorto(proyecto, "el proyecto", MaxCampo); err != nil {
		return Encargo{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	todos, err := l.plegar()
	if err != nil {
		return Encargo{}, err
	}
	r := l.reglas
	if n.Para == quien.ID {
		return Encargo{}, ErrInvalido{"nadie se encarga algo a sí mismo"}
	}
	padre := n.Padre
	switch {
	case quien.Persona:
		if padre != 0 {
			if _, ok := todos[padre]; !ok {
				return Encargo{}, ErrInvalido{"el encargo padre no existe"}
			}
		}
	case padre != 0:
		p, ok := todos[padre]
		if !ok {
			return Encargo{}, ErrInvalido{"el encargo padre no existe"}
		}
		if p.Estado != EnCurso || p.Dueno != quien.ID {
			return Encargo{}, ErrInvalido{fmt.Sprintf("el encargo padre #%d no es uno que tengas en curso", padre)}
		}
	default:
		mios := enCursoDe(todos, quien.ID)
		switch len(mios) {
		case 0:
		case 1:
			padre = mios[0]
		default:
			return Encargo{}, ErrInvalido{"tenés varios encargos en curso (" + numeros(mios) + "): indicá cuál es el padre"}
		}
	}
	if !quien.Persona && r.TopeAbiertos > 0 {
		abiertos := 0
		for _, e := range todos {
			if e.De == quien.ID && !esFinal(e.Estado) {
				abiertos++
			}
		}
		if abiertos >= r.TopeAbiertos {
			return Encargo{}, ErrInvalido{fmt.Sprintf("ya tenés %d encargos abiertos pedidos (el tope es %d): esperá a que se cierre alguno", abiertos, r.TopeAbiertos)}
		}
	}
	esperaOK := n.NecesitaOK
	if padre != 0 && profundidad(todos, padre)+1 > r.TopeProfundidad {
		esperaOK = true
	}
	if r.OKDeSecretarias && !quien.Persona && !(quien.Rol == "experto" && !quien.Afuera) {
		esperaOK = true
	}
	id := 1
	for k := range todos {
		if k >= id {
			id = k + 1
		}
	}
	ev := evento{Tipo: evCreado, ID: id, Quien: quien.ID, Titulo: titulo, Pedido: pedido,
		Proyecto: proyecto, Para: n.Para, Padre: padre, EsperaOK: esperaOK, Cuando: l.ahora()}
	if err := l.escribir(ev); err != nil {
		return Encargo{}, err
	}
	return l.releer(id)
}

// Tomar: un agente al que le llega el encargo lo toma y queda de dueño.
func (l *Libro) Tomar(quien Actor, id int) (Encargo, error) {
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if quien.Persona || quien.ID == e.De || !llegaA(e.Para, quien) {
			return evento{}, ErrNoPuede
		}
		if e.Dueno != "" {
			return evento{}, ErrYaTieneDueno{Dueno: e.Dueno, Desde: e.DuenoDesde}
		}
		if e.Estado != Pedido {
			return evento{}, ErrInvalido{"no se puede tomar: está en estado " + e.Estado}
		}
		return evento{Tipo: evTomado, Quien: quien.ID}, nil
	})
}

// Soltar: el dueño lo deja y vuelve a pedido.
func (l *Libro) Soltar(quien Actor, id int) (Encargo, error) {
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if e.Dueno == "" || e.Dueno != quien.ID {
			return evento{}, ErrNoPuede
		}
		if e.Estado != EnCurso {
			return evento{}, ErrInvalido{"sólo se suelta lo que está en curso"}
		}
		return evento{Tipo: evSoltado, Quien: quien.ID}, nil
	})
}

// Comentar: quien lo pidió, el dueño y las personas de la oficina.
func (l *Libro) Comentar(quien Actor, id int, texto string) (Encargo, error) {
	texto, err := l.limpiar(texto)
	if err != nil {
		return Encargo{}, err
	}
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !quien.Persona && quien.ID != e.De && (e.Dueno == "" || quien.ID != e.Dueno) {
			return evento{}, ErrNoPuede
		}
		if err := textoValido(texto, "el comentario"); err != nil {
			return evento{}, err
		}
		return evento{Tipo: evComentado, Quien: quien.ID, Texto: texto}, nil
	})
}

// Entregar: el dueño entrega el resultado.
func (l *Libro) Entregar(quien Actor, id int, ent Entrega) (Encargo, error) {
	if quien.ID == "" {
		return Encargo{}, ErrInvalido{"falta quién entrega"}
	}
	resultado, err := l.limpiar(ent.Resultado)
	if err != nil {
		return Encargo{}, err
	}
	ent.Resultado = resultado
	if len(ent.Enlaces) > MaxEnlaces {
		return Encargo{}, ErrInvalido{fmt.Sprintf("hay más de %d enlaces", MaxEnlaces)}
	}
	enlaces := make([]string, 0, len(ent.Enlaces))
	for _, en := range ent.Enlaces {
		en, err := l.limpiar(en)
		if err != nil {
			return Encargo{}, err
		}
		if err := campoCorto(en, "el enlace", MaxEnlace); err != nil {
			return Encargo{}, err
		}
		enlaces = append(enlaces, en)
	}
	ent.Enlaces = enlaces
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if e.Dueno == "" || e.Dueno != quien.ID {
			return evento{}, ErrNoPuede
		}
		if e.Estado != EnCurso {
			return evento{}, ErrInvalido{"sólo se entrega lo que está en curso"}
		}
		if err := textoValido(ent.Resultado, "el resultado"); err != nil {
			return evento{}, err
		}
		copia := Entrega{Resultado: ent.Resultado, Enlaces: append([]string(nil), ent.Enlaces...)}
		return evento{Tipo: evEntregado, Quien: quien.ID, Entrega: &copia}, nil
	})
}

// Aceptar: quien lo pidió o una persona da por bueno lo entregado.
func (l *Libro) Aceptar(quien Actor, id int) (Encargo, error) {
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !puedeJuzgar(quien, e) {
			return evento{}, ErrNoPuede
		}
		if e.Estado != Entregado {
			return evento{}, ErrInvalido{"sólo se acepta lo que está entregado"}
		}
		return evento{Tipo: evAceptado, Quien: quien.ID}, nil
	})
}

// Devolver: vuelve a en curso con el mismo dueño y una vuelta más.
func (l *Libro) Devolver(quien Actor, id int, motivo string) (Encargo, error) {
	motivo, err := l.limpiar(motivo)
	if err != nil {
		return Encargo{}, err
	}
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !puedeJuzgar(quien, e) {
			return evento{}, ErrNoPuede
		}
		if e.Estado != Entregado {
			return evento{}, ErrInvalido{"sólo se devuelve lo que está entregado"}
		}
		if err := textoValido(motivo, "el motivo"); err != nil {
			return evento{}, err
		}
		// La devolución que pasa el tope de vueltas espera el OK del titular.
		pasa := e.Vueltas+1 > l.reglas.TopeVueltas
		return evento{Tipo: evDevuelto, Quien: quien.ID, Texto: motivo, EsperaOK: pasa}, nil
	})
}

// Cancelar: desde cualquier estado que no sea final.
func (l *Libro) Cancelar(quien Actor, id int, motivo string) (Encargo, error) {
	motivo, err := l.limpiar(motivo)
	if err != nil {
		return Encargo{}, err
	}
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !puedeJuzgar(quien, e) {
			return evento{}, ErrNoPuede
		}
		if err := textoValido(motivo, "el motivo"); err != nil {
			return evento{}, err
		}
		return evento{Tipo: evCancelado, Quien: quien.ID, Texto: motivo}, nil
	})
}

// Aprobar (titular): lo deja donde iba. Sin dueño pasa a pedido; con dueño
// (esperaba por un tope) vuelve a en curso. Las vueltas no se reinician.
func (l *Libro) Aprobar(quien Actor, id int) (Encargo, error) {
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !quien.Titular {
			return evento{}, ErrNoPuede
		}
		if e.Estado != EsperaOK {
			return evento{}, ErrInvalido{"no está esperando OK"}
		}
		return evento{Tipo: evAprobado, Quien: quien.ID}, nil
	})
}

// Rechazar (titular): lo que esperaba OK pasa a cancelado.
func (l *Libro) Rechazar(quien Actor, id int, motivo string) (Encargo, error) {
	motivo, err := l.limpiar(motivo)
	if err != nil {
		return Encargo{}, err
	}
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !quien.Titular {
			return evento{}, ErrNoPuede
		}
		if e.Estado != EsperaOK {
			return evento{}, ErrInvalido{"no está esperando OK"}
		}
		if err := textoValido(motivo, "el motivo"); err != nil {
			return evento{}, err
		}
		return evento{Tipo: evRechazado, Quien: quien.ID, Texto: motivo}, nil
	})
}

// Liberar (titular): saca al dueño y lo deja pedido.
func (l *Libro) Liberar(quien Actor, id int) (Encargo, error) {
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !quien.Titular {
			return evento{}, ErrNoPuede
		}
		if e.Dueno == "" || (e.Estado != EnCurso && e.Estado != Entregado) {
			return evento{}, ErrInvalido{"no tiene dueño que liberar"}
		}
		return evento{Tipo: evLiberado, Quien: quien.ID}, nil
	})
}

// Reasignar (titular): cambia el `para`, sin dueño y pedido.
func (l *Libro) Reasignar(quien Actor, id int, para string) (Encargo, error) {
	return l.mutar(id, quien, func(e *Encargo) (evento, error) {
		if esFinal(e.Estado) {
			return evento{}, ErrFinal
		}
		if !quien.Titular {
			return evento{}, ErrNoPuede
		}
		if quien.ID == "" {
			return evento{}, ErrInvalido{"falta quién reasigna"}
		}
		if !paraValido(para) {
			return evento{}, ErrInvalido{"el destinatario debe ser token:<nombre>, rol:experto, rol:secretaria o cualquiera"}
		}
		if err := campoCorto(para, "el destinatario", MaxCampo); err != nil {
			return evento{}, err
		}
		if para == e.De {
			return evento{}, ErrInvalido{"nadie se encarga algo a sí mismo"}
		}
		return evento{Tipo: evReasignad, Quien: quien.ID, Para: para}, nil
	})
}

// ---------------------------------------------------------------- por dentro

// limpiar recorta un texto y lo pasa por el scrub de las reglas. Si el scrub
// falla, falla la operación: ante la duda, no se guarda.
func (l *Libro) limpiar(s string) (string, error) {
	l.mu.Lock()
	scrub := l.reglas.Scrub
	l.mu.Unlock()
	s = strings.TrimSpace(s)
	if scrub == nil {
		return s, nil
	}
	out, err := scrub(s)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// campoCorto vale para los nombres y enlaces: un máximo de caracteres y nada
// de caracteres de control.
func campoCorto(s, que string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return ErrInvalido{fmt.Sprintf("%s pasa de %d caracteres", que, max)}
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return ErrInvalido{que + " tiene caracteres de control"}
		}
	}
	return nil
}

// enCursoDe devuelve los números de los encargos en curso de un dueño.
func enCursoDe(todos map[int]*Encargo, dueno string) []int {
	var ids []int
	for id, e := range todos {
		if e.Estado == EnCurso && e.Dueno == dueno {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	return ids
}

func numeros(ids []int) string {
	p := make([]string, len(ids))
	for i, id := range ids {
		p[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(p, ", ")
}

// profundidad: sin padre es 0; un hijo, la del padre más uno.
func profundidad(todos map[int]*Encargo, id int) int {
	d := 0
	for i := 0; i < 1000; i++ { // el tope corta cualquier ciclo raro
		e, ok := todos[id]
		if !ok || e.Padre == 0 {
			return d
		}
		d++
		id = e.Padre
	}
	return d
}

func puedeJuzgar(quien Actor, e *Encargo) bool { return quien.Persona || quien.ID == e.De }

func textoValido(s, que string) error {
	if s == "" {
		return ErrInvalido{que + " no puede estar vacío"}
	}
	if utf8.RuneCountInString(s) > MaxPedido {
		return ErrInvalido{que + " pasa de 20.000 caracteres"}
	}
	return nil
}

// mutar toma el cerrojo, recalcula el estado, deja que `decidir` mire y, si da
// un evento, lo escribe con el id y la hora.
func (l *Libro) mutar(id int, quien Actor, decidir func(*Encargo) (evento, error)) (Encargo, error) {
	if quien.ID == "" {
		return Encargo{}, ErrInvalido{"falta quién lo hace"}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	todos, err := l.plegar()
	if err != nil {
		return Encargo{}, err
	}
	e, ok := todos[id]
	if !ok {
		return Encargo{}, ErrNoExiste
	}
	ev, err := decidir(e)
	if err != nil {
		return Encargo{}, err
	}
	ev.ID, ev.Cuando = id, l.ahora()
	if err := l.escribir(ev); err != nil {
		return Encargo{}, err
	}
	return l.releer(id)
}

// releer devuelve el encargo recién escrito. Va con el cerrojo tomado.
func (l *Libro) releer(id int) (Encargo, error) {
	todos, err := l.plegar()
	if err != nil {
		return Encargo{}, err
	}
	e, ok := todos[id]
	if !ok {
		return Encargo{}, ErrNoExiste
	}
	return *e, nil
}

// agregar escribe un evento tomando el cerrojo (lo usan las pruebas).
func (l *Libro) agregar(ev evento) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.escribir(ev)
}

// escribir agrega una línea. Si el archivo quedó cortado sin salto de línea,
// empieza por uno, para no pegarse al renglón roto. Va con el cerrojo tomado.
func (l *Libro) escribir(ev evento) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.ruta), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.ruta, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	linea := append(b, '\n')
	if st.Size() > 0 {
		ult := make([]byte, 1)
		if _, err := f.ReadAt(ult, st.Size()-1); err != nil {
			return err
		}
		if ult[0] != '\n' {
			linea = append([]byte{'\n'}, linea...)
		}
	}
	if _, err := f.WriteAt(linea, st.Size()); err != nil {
		return err
	}
	return nil
}

// leer devuelve los eventos; el renglón que no se puede leer se salta. Va con
// el cerrojo tomado.
func (l *Libro) leer() ([]evento, error) {
	b, err := os.ReadFile(l.ruta)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []evento
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var ev evento
		if json.Unmarshal([]byte(ln), &ev) == nil && ev.ID > 0 {
			out = append(out, ev)
		}
	}
	return out, nil
}

// plegar arma el estado de todos los encargos. Va con el cerrojo tomado.
func (l *Libro) plegar() (map[int]*Encargo, error) {
	evs, err := l.leer()
	if err != nil {
		return nil, err
	}
	out := map[int]*Encargo{}
	for _, ev := range evs {
		e := out[ev.ID]
		if ev.Tipo == evCreado {
			if e != nil {
				continue // un id repetido no pisa al primero
			}
			estado := Pedido
			if ev.EsperaOK {
				estado = EsperaOK
			}
			e = &Encargo{ID: ev.ID, Titulo: ev.Titulo, Pedido: ev.Pedido, Proyecto: ev.Proyecto,
				De: ev.Quien, Para: ev.Para, Padre: ev.Padre, Estado: estado, Creado: ev.Cuando}
			out[ev.ID] = e
		} else if e == nil || esFinal(e.Estado) {
			continue // sin encargo, o ya terminó: lo que llega después no cuenta
		} else {
			aplicar(e, ev)
		}
		e.Novedad = ev.Cuando
		e.Historia = append(e.Historia, Evento{Tipo: ev.Tipo, Quien: ev.Quien, Texto: ev.Texto, Cuando: ev.Cuando})
	}
	return out, nil
}

func aplicar(e *Encargo, ev evento) {
	switch ev.Tipo {
	case evTomado:
		e.Dueno, e.DuenoDesde, e.Estado = ev.Quien, ev.Cuando, EnCurso
	case evSoltado, evLiberado:
		e.Dueno, e.DuenoDesde, e.Estado, e.Entrega = "", time.Time{}, Pedido, nil
	case evComentado:
		e.Hilo = append(e.Hilo, Mensaje{Autor: ev.Quien, Texto: ev.Texto, Cuando: ev.Cuando})
	case evEntregado:
		e.Estado, e.Entrega = Entregado, ev.Entrega
	case evAceptado:
		e.Estado = Hecho
	case evDevuelto:
		e.Vueltas++
		e.Hilo = append(e.Hilo, Mensaje{Autor: ev.Quien, Texto: ev.Texto, Cuando: ev.Cuando})
		if ev.EsperaOK {
			e.Estado = EsperaOK
		} else {
			e.Estado = EnCurso
		}
	case evCancelado, evRechazado:
		e.Estado = Cancelado
		e.Hilo = append(e.Hilo, Mensaje{Autor: ev.Quien, Texto: ev.Texto, Cuando: ev.Cuando})
	case evAprobado:
		if e.Dueno != "" {
			e.Estado = EnCurso
		} else {
			e.Estado = Pedido
		}
	case evReasignad:
		esperaba := e.Estado == EsperaOK // lo que esperaba OK sigue esperándolo: reasignar no lo aprueba
		e.Para, e.Dueno, e.DuenoDesde, e.Estado, e.Entrega = ev.Para, "", time.Time{}, Pedido, nil
		if esperaba {
			e.Estado = EsperaOK
		}
	}
}

// ---------------------------------------------------------------- un libro por carpeta

var (
	compartidosMu sync.Mutex
	compartidos   = map[string]*Libro{}
)

// Compartido devuelve el Libro de una carpeta: el mismo para la misma carpeta. La oficina es un solo proceso y el
// cerrojo del Libro es lo que evita que dos que toman a la vez queden los dos de dueños; si la herramienta MCP y
// la API de las personas abrieran cada una el suyo, tendrían dos cerrojos. `ahora` sólo cuenta la primera vez.
func Compartido(dir string, ahora func() time.Time) *Libro {
	clave := filepath.Clean(dir)
	if abs, err := filepath.Abs(clave); err == nil {
		clave = abs
	}
	compartidosMu.Lock()
	defer compartidosMu.Unlock()
	l, ok := compartidos[clave]
	if !ok {
		l = Abrir(dir, ahora)
		compartidos[clave] = l
	}
	return l
}
