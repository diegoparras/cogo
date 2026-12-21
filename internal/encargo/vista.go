package encargo

import "time"

// Vista es un encargo tal como se lo muestra a un cliente (la web de las personas y el `structuredContent` de la
// herramienta MCP): un solo lugar, para que los dos digan lo mismo.
type Vista struct {
	ID         int            `json:"id"`
	Titulo     string         `json:"titulo"`
	Pedido     string         `json:"pedido,omitempty"`
	Proyecto   string         `json:"proyecto"`
	De         string         `json:"de"`
	Para       string         `json:"para"`
	Dueno      string         `json:"dueno"`
	DuenoDesde *time.Time     `json:"dueno_desde,omitempty"`
	Padre      int            `json:"padre"`
	Vueltas    int            `json:"vueltas"`
	Estado     string         `json:"estado"`
	Creado     time.Time      `json:"creado"`
	Novedad    time.Time      `json:"novedad"`
	Hilo       []VistaMensaje `json:"hilo,omitempty"`
	Entrega    *Entrega       `json:"entrega,omitempty"`
	Historia   []VistaEvento  `json:"historia,omitempty"`
	// Enlace es el camino del visor a este encargo (por ejemplo /o/ab12/#encargos?id=14). Lo pone quien sabe la base
	// del pedido; vacío, no viaja.
	Enlace string `json:"enlace,omitempty"`
}

type VistaMensaje struct {
	Autor  string    `json:"autor"`
	Texto  string    `json:"texto"`
	Cuando time.Time `json:"cuando"`
}

type VistaEvento struct {
	Tipo   string    `json:"tipo"`
	Quien  string    `json:"quien"`
	Texto  string    `json:"texto,omitempty"`
	Cuando time.Time `json:"cuando"`
}

// AVista arma la vista de un encargo. En la lista (`entero` false) van sólo los datos de la fila: sin pedido,
// hilo, entrega ni historia.
func AVista(e Encargo, entero bool) Vista {
	o := Vista{ID: e.ID, Titulo: e.Titulo, Proyecto: e.Proyecto, De: e.De, Para: e.Para, Dueno: e.Dueno,
		Padre: e.Padre, Vueltas: e.Vueltas, Estado: e.Estado, Creado: e.Creado, Novedad: e.Novedad}
	if !e.DuenoDesde.IsZero() {
		t := e.DuenoDesde
		o.DuenoDesde = &t
	}
	if entero {
		o.Pedido = e.Pedido
		o.Entrega = e.Entrega
		o.Hilo = make([]VistaMensaje, 0, len(e.Hilo))
		for _, m := range e.Hilo {
			o.Hilo = append(o.Hilo, VistaMensaje{Autor: m.Autor, Texto: m.Texto, Cuando: m.Cuando})
		}
		o.Historia = make([]VistaEvento, 0, len(e.Historia))
		for _, ev := range e.Historia {
			o.Historia = append(o.Historia, VistaEvento{Tipo: ev.Tipo, Quien: ev.Quien, Texto: ev.Texto, Cuando: ev.Cuando})
		}
	}
	return o
}
