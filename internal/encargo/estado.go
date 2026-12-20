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
	MaxTitulo = 120
	MaxPedido = 20000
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

// Actor es quien hace algo. ID es `token:<n>` o `user:<correo>`.
type Actor struct {
	ID      string
	Persona bool // una persona de la oficina
	Titular bool // titular de la oficina (aprueba, libera, reasigna)
	Rol     string
	Afuera  bool
}

// Reglas son los topes y las salvaguardas que aplica la tarea 6. Acá sólo
// existen los campos y los valores por defecto del diseño.
type Reglas struct {
	TopeVueltas     int
	TopeProfundidad int
	TopeAbiertos    int
	OKSecretarias   bool
	Scrub           func(string) string
}

// ReglasPorDefecto devuelve las del diseño: 3 vueltas, 2 de profundidad,
// 10 abiertos, OK de secretarias prendido y Scrub como identidad.
func ReglasPorDefecto() Reglas {
	return Reglas{
		TopeVueltas:     3,
		TopeProfundidad: 2,
		TopeAbiertos:    10,
		OKSecretarias:   true,
		Scrub:           func(s string) string { return s },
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
