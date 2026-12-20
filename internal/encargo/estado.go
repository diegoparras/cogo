package encargo

import (
	"errors"
	"fmt"
	"time"
)

// Los estados de un encargo. Hecho y Cancelado son finales: no se reabren.
const (
	EsperaOK  = "espera_ok"
	Pedido    = "pedido"
	EnCurso   = "en_curso"
	Entregado = "entregado"
	Hecho     = "hecho"
	Cancelado = "cancelado"
)

// Los tipos de evento del archivo.
const (
	evCreado    = "creado"
	evTomado    = "tomado"
	evSoltado   = "soltado"
	evComentado = "comentado"
	evEntregado = "entregado"
	evAceptado  = "aceptado"
	evDevuelto  = "devuelto"
	evCancelado = "cancelado"
	evAprobado  = "aprobado"
	evRechazado = "rechazado"
	evLiberado  = "liberado"
	evReasignad = "reasignado"
)

// Los topes de texto.
const (
	MaxTitulo  = 120
	MaxPedido  = 20000
	MaxCampo   = 200 // para y proyecto
	MaxEnlaces = 20
	MaxEnlace  = 500
)

// Errores tipados. Se comparan con errors.Is / errors.As; el texto para el
// agente (en inglés) lo arma la herramienta y el de la web, la API.
var (
	ErrNoExiste = errors.New("encargo: no existe")
	ErrNoPuede  = errors.New("encargo: no puede hacerlo")
	ErrFinal    = errors.New("encargo: ya terminó y no se reabre")
)

// ErrYaTieneDueno: alguien lo tomó antes.
type ErrYaTieneDueno struct {
	Dueno string
	Desde time.Time
}

func (e ErrYaTieneDueno) Error() string {
	return fmt.Sprintf("encargo: ya lo tiene %s desde %s", e.Dueno, e.Desde.Format(time.RFC3339))
}

// ErrInvalido: el pedido no cumple las reglas de forma o de estado.
type ErrInvalido struct{ Motivo string }

func (e ErrInvalido) Error() string { return "encargo: " + e.Motivo }

// ErrSecreto: el texto parece tener una clave o un secreto y no se guarda. Es un ErrInvalido: la web lo muestra tal cual.
var ErrSecreto = ErrInvalido{"El texto parece tener una clave o un secreto: sacalo y probá de nuevo."}

// Actor es quien hace algo. ID es `token:<n>` o `user:<correo>`.
type Actor struct {
	ID      string
	Persona bool // una persona de la oficina
	Titular bool // titular de la oficina (aprueba, libera, reasigna)
	Rol     string
	Afuera  bool
}

// Reglas son los topes y las salvaguardas de la reina.
//
// TopeVueltas: la devolución que lleva la cuenta por encima del tope deja el
// encargo esperando OK. TopeProfundidad: el hijo cuya profundidad pasa el tope
// nace esperando OK. TopeAbiertos: los encargos sin terminar que un agente
// puede tener pedidos (las personas no tienen tope). OKDeSecretarias: lo que
// pide un agente que no es un experto de la casa nace esperando OK. Scrub
// limpia el texto antes de guardarlo; si falla, la operación falla (cerrado).
type Reglas struct {
	TopeVueltas     int
	TopeProfundidad int
	TopeAbiertos    int
	OKDeSecretarias bool
	Scrub           func(string) (string, error)
}

// ReglasPorDefecto devuelve las del diseño: 3 vueltas, 2 de profundidad,
// 10 abiertos, OK de secretarias prendido y Scrub como identidad.
func ReglasPorDefecto() Reglas {
	return Reglas{
		TopeVueltas:     3,
		TopeProfundidad: 2,
		TopeAbiertos:    10,
		OKDeSecretarias: true,
		Scrub:           func(s string) (string, error) { return s, nil },
	}
}

func esFinal(estado string) bool { return estado == Hecho || estado == Cancelado }

// llegaA dice si un `para` le llega a un agente.
func llegaA(para string, a Actor) bool {
	if a.Persona {
		return false
	}
	if para == "cualquiera" {
		return true
	}
	if para == a.ID {
		return true
	}
	return a.Rol != "" && para == "rol:"+a.Rol
}

// paraValido acepta token:<nombre>, rol:experto, rol:secretaria y cualquiera.
func paraValido(p string) bool {
	switch p {
	case "cualquiera", "rol:experto", "rol:secretaria":
		return true
	}
	const pre = "token:"
	return len(p) > len(pre) && p[:len(pre)] == pre
}
