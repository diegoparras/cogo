package huella

import (
	"log"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/confidence"
)

// Opciones es lo que cambia el juicio según quién pregunta y cómo está ajustada la oficina.
type Opciones struct {
	Afuera           bool // la llave es de afuera de la casa: nunca llega a verde
	VentanaDias      int  // cuánto dura fresco lo que dijo un tercero
	DiasSinConsultar int  // 0 apaga la latencia
}

// Estado es lo que COGO dice de una huella. De una que no conoce, sólo el id.
type Estado struct {
	ID         string `json:"id"`
	Conocida   bool   `json:"conocida"`
	Color      string `json:"color,omitempty"`
	Razon      string `json:"razon,omitempty"`
	Latente    *bool  `json:"latente,omitempty"`    // puntero para que un false conocido se vea
	Consultada string `json:"consultada,omitempty"` // la consulta anterior a esta, RFC3339
}

func dias(desde, hasta time.Time) int { return int(hasta.Sub(desde) / (24 * time.Hour)) }

func antiguedad(m marca, ahora time.Time) int {
	f, _ := time.Parse(time.DateOnly, m.fecha) // la forma se validó al anotarla
	return dias(f, ahora)
}

// juzgar devuelve el color y la razón. Gana el primer caso que se cumple.
func juzgar(m marca, p comprobada, hay bool, o Opciones, ahora time.Time) (color, razon string) {
	persona := m.origen == "human" || m.juicio == "confirmada"
	// Un "no existe" de antes del último cambio ya no pinta: se espera la respuesta nueva.
	if hay && !p.Existe && p.Cuando.Before(m.cambiada) {
		hay = false
	}
	var e confidence.Estado
	switch {
	case m.juicio == "contradicha":
		e, razon = confidence.Refuted, "contradicha"
	case hay && !p.Existe:
		e, razon = confidence.Contradicted, "prueba_rota"
	case persona && hay && p.DeLaPersona && !o.Afuera:
		e, razon = confidence.ClaimedPassed, "comprobada"
	case persona && !hay:
		e, razon = confidence.CheckDeclared, "sin_chequear"
	case persona && !p.DeLaPersona:
		e, razon = confidence.Asserted, "prueba_ajena"
	case persona:
		e, razon = confidence.CheckDeclared, "llave_de_afuera"
	case m.origen == "tercero" && antiguedad(m, ahora) <= o.VentanaDias:
		e, razon = confidence.Asserted, "de_tercero"
	case m.origen == "tercero":
		e, razon = confidence.Stale, "vencida"
	default:
		return "ungraded", "sin_confirmar"
	}
	return e.Color(), razon
}

// latente: lo que no dijo ni juzgó la persona, viejo y que nadie pregunta. Se cuenta desde la última consulta o, si nunca la
// hubo, desde que COGO la conoció.
func latente(m marca, consultada time.Time, o Opciones, ahora time.Time) bool {
	if m.origen == "human" || m.juicio != "" || o.DiasSinConsultar <= 0 {
		return false
	}
	if consultada.IsZero() {
		consultada = m.conocida
	}
	return antiguedad(m, ahora) > 2*o.VentanaDias && dias(consultada, ahora) >= o.DiasSinConsultar
}

func (l *Libro) prueba(quien string, m marca) (comprobada, bool) {
	p, hay := l.uso.Pruebas[quien][strings.TrimPrefix(m.prueba, prefijoPrueba)]
	return p, hay
}

// Estados contesta por cada id, en el mismo orden, y anota la consulta.
func (l *Libro) Estados(quien string, ids []string, o Opciones) ([]Estado, error) {
	if len(ids) < 1 || len(ids) > MaxPorLlamada {
		return nil, errCuantas
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ponerseAlDia(); err != nil {
		return nil, err
	}
	ahora := l.ahora().UTC()
	out := make([]Estado, len(ids))
	for i, id := range ids {
		out[i] = Estado{ID: id}
		m, ok := l.marcas[quien][id]
		if !ok {
			continue
		}
		consultada := l.uso.Consultas[quien][id]
		p, hay := l.prueba(quien, m)
		late := latente(m, consultada, o, ahora)
		out[i].Conocida, out[i].Latente = true, &late
		out[i].Color, out[i].Razon = juzgar(m, p, hay, o, ahora)
		if !consultada.IsZero() {
			out[i].Consultada = consultada.UTC().Format(time.RFC3339)
		}
	}
	// Se anota al final: un id repetido en la misma llamada no se consulta a sí mismo.
	for _, e := range out {
		if !e.Conocida {
			continue
		}
		if l.uso.Consultas[quien] == nil {
			l.uso.Consultas[quien] = map[string]time.Time{}
		}
		l.uso.Consultas[quien][e.ID] = ahora
		l.usoPend = true
	}
	if err := l.guardarUso(); err != nil {
		log.Printf("huella: no se pudieron guardar las consultas: %v", err)
	}
	return out, nil
}

// Cuenta son las huellas de una llave, por color.
type Cuenta struct {
	Total    int `json:"total"`
	Verde    int `json:"verde"`
	Amarillo int `json:"amarillo"`
	Rojo     int `json:"rojo"`
	SinColor int `json:"sin_color"`
}

// Resumen cuenta las huellas de cada llave. `afuera` dice qué llaves son de afuera de la casa (nil: ninguna). No
// cuenta como consulta.
func (l *Libro) Resumen(afuera func(quien string) bool) map[string]Cuenta {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ponerseAlDia(); err != nil {
		log.Printf("huella: %v", err)
	}
	ahora := l.ahora().UTC()
	out := map[string]Cuenta{}
	for quien, marcas := range l.marcas {
		// La ventana no cambia ningún color: sólo la razón.
		o := Opciones{Afuera: afuera != nil && afuera(quien)}
		var c Cuenta
		for _, m := range marcas {
			p, hay := l.prueba(quien, m)
			color, _ := juzgar(m, p, hay, o, ahora)
			c.Total++
			switch color {
			case "green":
				c.Verde++
			case "yellow":
				c.Amarillo++
			case "red":
				c.Rojo++
			default:
				c.SinColor++
			}
		}
		if c.Total > 0 {
			out[quien] = c
		}
	}
	return out
}
