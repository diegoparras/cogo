package edificio

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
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
