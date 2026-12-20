package edificio

import (
	"bufio"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
)

// entrada es un renglón de auditoria.jsonl: quién hizo qué, en qué oficina y sobre quién o qué (a).
// Nunca lleva contenido de notas.
type entrada struct {
	El      string `json:"el"`
	Quien   string `json:"quien"`
	Que     string `json:"que"`
	Oficina string `json:"oficina,omitempty"`
	A       string `json:"a,omitempty"`
}

func ent(quien, que, oficina, a string) entrada {
	return entrada{Quien: quien, Que: que, Oficina: oficina, A: a}
}

// anotar agrega los renglones al final de auditoria.jsonl. Se llama con el mutex tomado.
func (e *Edificio) anotar(es ...entrada) error {
	if len(es) == 0 {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(e.dir, "auditoria.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	ts := e.ts()
	for _, x := range es {
		x.El = ts
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return f.Close()
}

// Registrar anota un renglón suelto en la auditoría, sin cambiar nada más: la portería lo usa para lo que
// rechaza (una llave que pide una herramienta fuera de su alcance). Si no se puede escribir, lo dice en el log.
func (e *Edificio) Registrar(quien, que, oficina, a string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.anotar(ent(quien, que, oficina, a)); err != nil {
		log.Printf("edificio: no se pudo anotar en la auditoría: %v", err)
	}
}

// Renglon es un renglón de la auditoría tal como se muestra en el hall.
type Renglon struct {
	El      string `json:"el"`
	Quien   string `json:"quien"`
	Que     string `json:"que"`
	Oficina string `json:"oficina,omitempty"`
	A       string `json:"a,omitempty"`
}

// Auditoria devuelve los últimos `max` renglones de auditoria.jsonl, el más nuevo primero. Un renglón que no se
// puede leer (un corte a la mitad) se salta. Sin archivo todavía, no hay nada.
//
// No toma el candado general: anotar es sólo agregar con O_APPEND, así que leer a la vez es seguro (a lo sumo
// se ve un último renglón a medio escribir, y ese se salta). Un archivo grande no frena al resto del edificio.
func (e *Edificio) Auditoria(max int) ([]Renglon, error) {
	f, err := os.Open(filepath.Join(e.dir, "auditoria.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return []Renglon{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var todos []Renglon
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var r Renglon
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		todos = append(todos, r)
		if max > 0 && len(todos) > 4*max { // no guarda de más: se queda con lo último
			todos = append(todos[:0], todos[len(todos)-max:]...)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if max > 0 && len(todos) > max {
		todos = todos[len(todos)-max:]
	}
	slices.Reverse(todos)
	if todos == nil {
		todos = []Renglon{}
	}
	return todos, nil
}
