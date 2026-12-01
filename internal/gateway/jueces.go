package gateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Los jueces del ruteo y el mapa de modelos.
//
// El juez contesta una sola pregunta cerrada: ¿este pedido lo resuelve bien un
// modelo más chico? Solo ve el último mensaje del usuario, recortado. Si duda,
// tarda o falla, se abstiene y el pedido va al modelo que pidió la herramienta:
// el error siempre cae del lado caro, nunca del lado de la calidad.

// PreguntaRuteo es la pregunta, igual para todos los jueces.
const PreguntaRuteo = "Decide whether a smaller, cheaper model would answer `request` as well as a frontier model. `request` is the latest user message sent to a coding or chat assistant."

// CriteriosRuteo son las opciones, con abstención.
var CriteriosRuteo = map[string]any{
	"simple":  map[string]any{"what": "Short, well-defined tasks: a lookup, a rename, a format change, a one-line fix, a factual question, a summary of given text.", "not_for": "Anything that needs planning across files, debugging an unknown cause, or design judgment."},
	"complex": map[string]any{"what": "Multi-step reasoning, architecture or design decisions, debugging without a known cause, changes across several files, security-sensitive work.", "not_for": "Trivial edits that only look long."},
	"unclear": map[string]any{"what": "The message does not say enough to tell (for example, it only says 'continue' or 'ok').", "not_for": "Cases that fit simple or complex."},
}

// JuezModelo usa un modelo chico (Ollama u otro compatible con OpenAI) a través
// de una función que completa un prompt.
type JuezModelo struct {
	Completar func(ctx context.Context, prompt string) (string, error)
}

func (j JuezModelo) EsSimple(ctx context.Context, texto string) (bool, float64, bool) {
	if j.Completar == nil || strings.TrimSpace(texto) == "" {
		return false, 0, false
	}
	prompt := PreguntaRuteo + "\n\nReply with exactly one line: the word simple, complex or unclear, a space, and your confidence between 0 and 1. Example: simple 0.9\n\n<request>\n" + texto + "\n</request>"
	out, err := j.Completar(ctx, prompt)
	if err != nil {
		return false, 0, false
	}
	return leerVeredicto(out)
}

// leerVeredicto entiende "simple 0.9". Cualquier otra cosa es abstenerse.
func leerVeredicto(s string) (bool, float64, bool) {
	campos := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	if len(campos) < 2 {
		return false, 0, false
	}
	conf, err := strconv.ParseFloat(strings.TrimRight(campos[1], ".,;"), 64)
	if err != nil || conf < 0 || conf > 1 {
		return false, 0, false
	}
	switch strings.Trim(campos[0], ".,:;*`") {
	case "simple":
		return true, conf, true
	case "complex":
		return false, conf, true
	}
	return false, 0, false
}

// LeerRuteo devuelve una función que lee .cogo/ruteo.json —{"modelo-caro":
// "modelo-barato"}— y lo relee cada pocos segundos, así un cambio vale sin
// reiniciar. Sin archivo, el ruteo no tiene a dónde mandar nada.
func LeerRuteo(vault string) func() map[string]string {
	ruta := filepath.Join(vault, ".cogo", "ruteo.json")
	var mu sync.Mutex
	var cache map[string]string
	var leido time.Time
	return func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(leido) < 5*time.Second {
			return cache
		}
		leido, cache = time.Now(), nil
		b, err := os.ReadFile(ruta)
		if err != nil {
			return nil
		}
		var m map[string]string
		if json.Unmarshal(b, &m) == nil {
			for k, v := range m {
				if k == v || strings.TrimSpace(v) == "" {
					delete(m, k) // rutear un modelo a sí mismo no es una mejora
				}
			}
			cache = m
		}
		return cache
	}
}
