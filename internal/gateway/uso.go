package gateway

import (
	"bytes"
	"encoding/json"
)

// El lector del uso: mira la respuesta mientras pasa hacia el cliente y saca lo
// que el proveedor informa —tokens, modelo, cómo terminó— sin guardar nada más.

type lector interface {
	Write(p []byte)
	Cerrar()
}

const maxJSON = 4 << 20 // una respuesta sin stream más grande no se mide (pasa igual)

func nuevoLector(t Tipo, sse bool, r *Registro) lector {
	if sse {
		return &lectorSSE{tipo: t, reg: r}
	}
	return &lectorJSON{tipo: t, reg: r}
}

// --- respuesta entera (sin stream) ---

type lectorJSON struct {
	tipo Tipo
	reg  *Registro
	buf  bytes.Buffer
	gran bool
}

func (l *lectorJSON) Write(p []byte) {
	if l.gran {
		return
	}
	if l.buf.Len()+len(p) > maxJSON {
		l.gran = true
		l.buf.Reset()
		return
	}
	l.buf.Write(p)
}

func (l *lectorJSON) Cerrar() {
	if l.gran {
		return
	}
	if l.tipo == Anthropic {
		usoAnthropic(l.buf.Bytes(), l.reg)
	} else {
		usoOpenAI(l.buf.Bytes(), l.reg)
	}
}

// --- streaming (server-sent events) ---

type lectorSSE struct {
	tipo  Tipo
	reg   *Registro
	resto []byte
}

func (l *lectorSSE) Write(p []byte) {
	l.resto = append(l.resto, p...)
	for {
		i := bytes.IndexByte(l.resto, '\n')
		if i < 0 {
			if len(l.resto) > maxJSON { // una línea absurda: se descarta
				l.resto = l.resto[:0]
			}
			return
		}
		linea := bytes.TrimRight(l.resto[:i], "\r")
		l.resto = l.resto[i+1:]
		l.linea(linea)
	}
}

func (l *lectorSSE) Cerrar() {
	if len(l.resto) > 0 {
		l.linea(bytes.TrimRight(l.resto, "\r"))
	}
}

func (l *lectorSSE) linea(b []byte) {
	datos, ok := bytes.CutPrefix(b, []byte("data:"))
	if !ok {
		return
	}
	datos = bytes.TrimSpace(datos)
	if len(datos) == 0 || bytes.Equal(datos, []byte("[DONE]")) {
		return
	}
	if l.tipo == Anthropic {
		eventoAnthropic(datos, l.reg)
	} else {
		usoOpenAI(datos, l.reg) // cada chunk tiene la misma forma; el uso viene en el último
	}
}

// --- Anthropic ---

type usoAnth struct {
	Input         *int64 `json:"input_tokens"`
	Output        *int64 `json:"output_tokens"`
	CacheCreation *int64 `json:"cache_creation_input_tokens"`
	CacheRead     *int64 `json:"cache_read_input_tokens"`
}

func (u usoAnth) volcar(r *Registro) {
	if u.Input != nil {
		r.Entrada = *u.Input
	}
	if u.Output != nil {
		r.Salida = *u.Output // en el stream es acumulado: el último gana
	}
	if u.CacheCreation != nil {
		r.CacheEscritura = *u.CacheCreation
	}
	if u.CacheRead != nil {
		r.CacheLectura = *u.CacheRead
	}
}

func usoAnthropic(b []byte, r *Registro) {
	var m struct {
		Model      string  `json:"model"`
		StopReason string  `json:"stop_reason"`
		Usage      usoAnth `json:"usage"`
	}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	if m.Model != "" {
		r.Modelo = m.Model
	}
	r.Fin = m.StopReason
	m.Usage.volcar(r)
}

func eventoAnthropic(b []byte, r *Registro) {
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Model string  `json:"model"`
			Usage usoAnth `json:"usage"`
		} `json:"message"`
		Delta struct {
			StopReason string `json:"stop_reason"`
		} `json:"delta"`
		Usage usoAnth `json:"usage"`
	}
	if json.Unmarshal(b, &e) != nil {
		return
	}
	switch e.Type {
	case "message_start":
		if e.Message.Model != "" {
			r.Modelo = e.Message.Model
		}
		e.Message.Usage.volcar(r)
	case "message_delta":
		if e.Delta.StopReason != "" {
			r.Fin = e.Delta.StopReason
		}
		e.Usage.volcar(r)
	}
}

// --- OpenAI y compatibles ---

func usoOpenAI(b []byte, r *Registro) {
	var m struct {
		Model   string `json:"model"`
		Choices []struct {
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
			Detalles   *struct {
				Cached int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	if m.Model != "" {
		r.Modelo = m.Model
	}
	for _, c := range m.Choices {
		if c.FinishReason != nil && *c.FinishReason != "" {
			r.Fin = *c.FinishReason
		}
	}
	if m.Usage != nil {
		r.Entrada, r.Salida = m.Usage.Prompt, m.Usage.Completion
		if m.Usage.Detalles != nil {
			r.CacheLectura = m.Usage.Detalles.Cached
		}
	}
}
