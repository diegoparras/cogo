package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Consultar le hace una pregunta corta a un modelo con la llave del servidor,
// sin stream, y devuelve el texto y el registro de lo gastado (para anotarlo
// como cualquier otro pedido). Lo usa COGO mismo —el consenso antes de lo
// irreversible—, no un cliente.
func Consultar(ctx context.Context, up Upstream, modelo, prompt string, maxTokens int) (string, Registro, error) {
	reg := Registro{Hora: time.Now().UTC(), Upstream: up.Nombre, Modelo: modelo}
	// Los dos dialectos aceptan la misma forma mínima: modelo, tope y un
	// mensaje del usuario. Cambia el camino y la llave.
	camino := "/v1/chat/completions"
	if up.Tipo == Anthropic {
		camino = "/v1/messages"
	}
	cuerpo, _ := json.Marshal(map[string]any{"model": modelo, "max_tokens": maxTokens,
		"messages": []map[string]any{{"role": "user", "content": prompt}}})
	destino := *up.URL
	destino.Path = strings.TrimRight(up.URL.Path, "/") + camino
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, destino.String(), bytes.NewReader(cuerpo))
	if err != nil {
		return "", reg, err
	}
	req.Header.Set("Content-Type", "application/json")
	switch {
	case up.Clave == "":
	case up.Tipo == Anthropic:
		req.Header.Set("X-Api-Key", up.Clave)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+up.Clave)
	}
	inicio := time.Now()
	cli := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cli.Do(req)
	reg.LatenciaMs = time.Since(inicio).Milliseconds()
	if err != nil {
		reg.Status = http.StatusBadGateway
		return "", reg, err
	}
	defer resp.Body.Close()
	reg.Status = resp.StatusCode
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	l := nuevoLector(up.Tipo, false, &reg)
	l.Write(b)
	l.Cerrar()
	if resp.StatusCode >= 400 {
		return "", reg, fmt.Errorf("%s contestó %d", up.Nombre, resp.StatusCode)
	}
	return textoDe(up.Tipo, b), reg, nil
}

func textoDe(t Tipo, b []byte) string {
	if t == Anthropic {
		var r struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(b, &r) != nil {
			return ""
		}
		var partes []string
		for _, c := range r.Content {
			if c.Type == "text" {
				partes = append(partes, c.Text)
			}
		}
		return strings.Join(partes, "\n")
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(b, &r) != nil || len(r.Choices) == 0 {
		return ""
	}
	return r.Choices[0].Message.Content
}
