package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"
)

// Las mejoras de la Fase 3: gastar menos sin bajar la calidad, y probarlo.
//
// # LA REGLA
//
// Ninguna mejora se queda prendida porque sí. Cada una tiene tres modos:
// apagada, experimento y encendida. En experimento, los pedidos se reparten
// entre la base (sin la mejora) y la variante (con ella), y COGO compara costo
// y señales de calidad entre los dos grupos con los mismos pedidos reales
// (ver comparar.go). Recién si el número lo justifica conviene encenderla.
//
// # LAS DOS MEJORAS
//
//   - cache: para Anthropic, marca con cache_control el system y la última
//     herramienta cuando el cliente no marcó nada. Lo leído del caché se cobra
//     mucho más barato. (OpenAI cachea solo: ahí no hay nada que hacer.)
//   - ruteo: si el dueño dijo qué modelo más barato puede reemplazar a cuál
//     (.cogo/ruteo.json) y un juez chico dice, con confianza, que el pedido es
//     simple, va al más barato. Ojo: cambiar de modelo a mitad de una
//     conversación pierde el caché de ese modelo; el experimento lo mide.

// Modo de una mejora.
type Modo string

const (
	Apagado     Modo = "apagado"
	Experimento Modo = "experimento"
	Encendido   Modo = "encendido"
)

// Nombres de las mejoras, tal como quedan en el registro.
const (
	MejoraCache = "cache"
	MejoraRuteo = "ruteo"
)

// Juez decide si un pedido es simple. ok=false es abstenerse: no se rutea.
type Juez interface {
	EsSimple(ctx context.Context, texto string) (simple bool, confianza float64, ok bool)
}

// Mejoras es la configuración viva: se lee en cada pedido, así un cambio en el
// modo deidad vale en el pedido siguiente.
type Mejoras struct {
	Modo      func(mejora string) Modo
	Ruteo     func() map[string]string // modelo → el más barato que lo puede reemplazar
	Juez      func() Juez              // el que esté elegido ahora; nil = nadie puede juzgar
	Confianza func() float64           // confianza mínima del juez para rutear (0..1)
	n         atomic.Uint64
}

// aplicadas es lo que pasó con un pedido.
type aplicadas struct {
	variante       string   // "base" o el nombre de la mejora en experimento
	elegibles      []string // mejoras en experimento que podían aplicarse a este pedido
	aplicadas      []string // mejoras que efectivamente cambiaron el pedido
	modeloOriginal string   // si el ruteo cambió el modelo
	modelo         string   // el modelo que va al proveedor
}

// creaMensaje dice si el pedido genera una respuesta del modelo (las mejoras
// solo tocan esos; un count_tokens o un listado de modelos pasa igual).
func creaMensaje(t Tipo, camino string) bool {
	camino = strings.Trim(camino, "/")
	if t == Anthropic {
		return camino == "v1/messages"
	}
	return strings.HasSuffix(camino, "chat/completions")
}

func (m *Mejoras) aplicar(ctx context.Context, t Tipo, camino string, cuerpo []byte, modelo string) ([]byte, aplicadas) {
	var a aplicadas
	if m == nil || !creaMensaje(t, camino) {
		return cuerpo, a
	}
	modo := func(x string) Modo {
		if m.Modo == nil {
			return Apagado
		}
		return m.Modo(x)
	}
	// Qué mejoras pueden tocar este pedido.
	puede := map[string]bool{
		MejoraCache: t == Anthropic,
		MejoraRuteo: false,
	}
	var juez Juez
	if m.Ruteo != nil && m.Ruteo()[modelo] != "" && m.Juez != nil {
		juez = m.Juez()
		puede[MejoraRuteo] = juez != nil
	}
	for _, x := range []string{MejoraCache, MejoraRuteo} {
		if puede[x] && modo(x) == Experimento {
			a.elegibles = append(a.elegibles, x)
		}
	}
	// Reparto: base y cada mejora en experimento, por turnos.
	a.variante = "base"
	if len(a.elegibles) > 0 {
		brazos := append([]string{"base"}, a.elegibles...)
		a.variante = brazos[m.n.Add(1)%uint64(len(brazos))]
	}
	usar := func(x string) bool { return puede[x] && (modo(x) == Encendido || a.variante == x) }

	if usar(MejoraCache) {
		if nuevo, ok := marcarCache(cuerpo); ok {
			cuerpo = nuevo
			a.aplicadas = append(a.aplicadas, MejoraCache)
		}
	}
	if usar(MejoraRuteo) {
		destino := m.Ruteo()[modelo]
		jctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		simple, conf, ok := juez.EsSimple(jctx, ultimoTextoDelUsuario(t, cuerpo))
		cancel()
		umbral := 0.8
		if m.Confianza != nil {
			umbral = m.Confianza()
		}
		if ok && simple && conf >= umbral {
			if nuevo, ok := cambiarModelo(cuerpo, destino); ok {
				cuerpo = nuevo
				a.aplicadas = append(a.aplicadas, MejoraRuteo)
				a.modeloOriginal, a.modelo = modelo, destino
			}
		}
	}
	return cuerpo, a
}

// marcarCache pone cache_control en el último bloque del system y en la última
// herramienta, si el pedido no traía ninguna marca. Trabaja sobre los valores
// crudos para no tocar nada más.
func marcarCache(cuerpo []byte) ([]byte, bool) {
	if bytes.Contains(cuerpo, []byte(`"cache_control"`)) {
		return cuerpo, false // el cliente ya decide qué cachear: no se pisa
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(cuerpo, &m) != nil {
		return cuerpo, false
	}
	marca := json.RawMessage(`{"type":"ephemeral"}`)
	cambio := false
	if raw, ok := m["system"]; ok {
		var texto string
		var bloques []map[string]json.RawMessage
		switch {
		case json.Unmarshal(raw, &texto) == nil && texto != "":
			b, _ := json.Marshal([]map[string]any{{"type": "text", "text": texto, "cache_control": marca}})
			m["system"], cambio = b, true
		case json.Unmarshal(raw, &bloques) == nil && len(bloques) > 0:
			bloques[len(bloques)-1]["cache_control"] = marca
			b, _ := json.Marshal(bloques)
			m["system"], cambio = b, true
		}
	}
	if raw, ok := m["tools"]; ok {
		var tools []map[string]json.RawMessage
		if json.Unmarshal(raw, &tools) == nil && len(tools) > 0 {
			tools[len(tools)-1]["cache_control"] = marca
			b, _ := json.Marshal(tools)
			m["tools"], cambio = b, true
		}
	}
	if !cambio {
		return cuerpo, false
	}
	out, err := json.Marshal(m)
	if err != nil {
		return cuerpo, false
	}
	return out, true
}

func cambiarModelo(cuerpo []byte, modelo string) ([]byte, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(cuerpo, &m) != nil {
		return cuerpo, false
	}
	b, _ := json.Marshal(modelo)
	m["model"] = b
	out, err := json.Marshal(m)
	return out, err == nil
}

// ultimoTextoDelUsuario saca el texto del último mensaje del usuario (string o
// bloques de texto), recortado: es lo único que ve el juez.
func ultimoTextoDelUsuario(_ Tipo, cuerpo []byte) string {
	var p struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(cuerpo, &p) != nil {
		return ""
	}
	for i := len(p.Messages) - 1; i >= 0; i-- {
		if p.Messages[i].Role != "user" {
			continue
		}
		var s string
		if json.Unmarshal(p.Messages[i].Content, &s) == nil {
			return recortar(s, 4000)
		}
		var bloques []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(p.Messages[i].Content, &bloques) == nil {
			var partes []string
			for _, b := range bloques {
				if b.Type == "text" && b.Text != "" {
					partes = append(partes, b.Text)
				}
			}
			if len(partes) > 0 {
				return recortar(strings.Join(partes, "\n"), 4000)
			}
		}
	}
	return ""
}

func recortar(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:]) // lo último es lo que se está pidiendo
}
