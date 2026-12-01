// Package gateway es la puerta 2 de COGO+: los pedidos a los modelos pasan por
// COGO en vez de ir directo al proveedor.
//
// # POR QUÉ
//
// Por MCP, el modelo decide si consulta a COGO. Por la puerta, todo pedido pasa
// sí o sí, y eso permite medir cuánto se gasta de verdad: el número sobre el
// que se apoya cualquier promesa de ahorro. Esta primera versión es el modo
// sombra: mide y no cambia nada (ver docs/plan-cogo-plus.md, Fase 2).
//
// # CÓMO
//
// Una herramienta apunta su dirección base a COGO —ANTHROPIC_BASE_URL a
// https://cogo/gw/anthropic, o la de OpenAI a https://cogo/gw/openai/v1— y usa
// su token de COGO como llave. COGO verifica el token (el gate de auth), lo
// cambia por la llave real del proveedor, que vive solo en el servidor (el
// llavero), y reenvía el pedido tal cual. La respuesta vuelve igual, también en
// streaming, y de paso COGO lee el uso que informa el proveedor: tokens de
// entrada, de salida, de caché, el modelo y cómo terminó.
//
// # LO QUE NO HACE
//
// No guarda el contenido de los pedidos ni de las respuestas: solo los números.
// No reenvía nunca la llave ni el token del cliente al proveedor. Y la única
// modificación que hace es pedirle a un proveedor estilo OpenAI que informe el
// uso al final de un stream (stream_options.include_usage), sin lo cual no hay
// nada que medir.
package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Tipo es el dialecto de la API del proveedor.
type Tipo string

const (
	Anthropic Tipo = "anthropic" // /v1/messages, x-api-key
	OpenAI    Tipo = "openai"    // /v1/chat/completions y compatibles, Bearer
)

// Upstream es un proveedor al que la puerta reenvía.
type Upstream struct {
	Nombre string
	URL    *url.URL
	Clave  string // la llave real; nunca sale del servidor
	Tipo   Tipo
}

// conocidos son los proveedores que COGO sabe configurar con solo la llave.
var conocidos = []struct {
	nombre, url string
	tipo        Tipo
	sinClave    bool // Ollama, local, no pide llave
}{
	{"anthropic", "https://api.anthropic.com", Anthropic, false},
	{"openai", "https://api.openai.com", OpenAI, false},
	{"xai", "https://api.x.ai", OpenAI, false},
	{"openrouter", "https://openrouter.ai/api", OpenAI, false},
	{"ollama", "http://localhost:11434", OpenAI, true},
}

// DesdeEntorno arma los proveedores con COGO_GW_<NOMBRE>_KEY y, si hace
// falta, COGO_GW_<NOMBRE>_URL. Ollama se enciende con su URL.
func DesdeEntorno(getenv func(string) string) ([]Upstream, error) {
	var out []Upstream
	for _, c := range conocidos {
		pre := "COGO_GW_" + strings.ToUpper(c.nombre) + "_"
		clave, dir := strings.TrimSpace(getenv(pre+"KEY")), strings.TrimSpace(getenv(pre+"URL"))
		if clave == "" && !(c.sinClave && dir != "") {
			continue
		}
		if dir == "" {
			dir = c.url
		}
		u, err := url.Parse(strings.TrimRight(dir, "/"))
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, fmt.Errorf("%sURL no es una dirección válida", pre)
		}
		out = append(out, Upstream{Nombre: c.nombre, URL: u, Clave: clave, Tipo: c.tipo})
	}
	return out, nil
}

// Registro es un pedido medido: solo números, nunca contenido.
type Registro struct {
	Hora           time.Time `json:"hora"`
	Quien          string    `json:"quien,omitempty"`
	Upstream       string    `json:"upstream"`
	Modelo         string    `json:"modelo,omitempty"`
	Status         int       `json:"status"`
	LatenciaMs     int64     `json:"latencia_ms"`
	Stream         bool      `json:"stream,omitempty"`
	Entrada        int64     `json:"entrada"`
	Salida         int64     `json:"salida"`
	CacheLectura   int64     `json:"cache_lectura,omitempty"`
	CacheEscritura int64     `json:"cache_escritura,omitempty"`
	Fin            string    `json:"fin,omitempty"` // stop_reason / finish_reason

	// Fase 3: en qué grupo del experimento cayó el pedido y qué le cambió.
	Variante       string   `json:"variante,omitempty"`  // "base" o la mejora
	Elegibles      []string `json:"elegibles,omitempty"` // mejoras en experimento que podían aplicarse
	Aplicadas      []string `json:"aplicadas,omitempty"` // mejoras que cambiaron el pedido
	ModeloOriginal string   `json:"modelo_original,omitempty"`
}

// Gateway es el http.Handler de /gw/<proveedor>/...
type Gateway struct {
	ups    map[string]Upstream
	anotar func(Registro)
	quien  func(*http.Request) string
	now    func() time.Time
	cli    *http.Client
	mej    *Mejoras
}

// UsarMejoras enciende las mejoras de la Fase 3 (cada una con su modo).
func (g *Gateway) UsarMejoras(m *Mejoras) { g.mej = m }

const maxPedido = 32 << 20 // 32 MB: un pedido con imágenes, no un archivo entero

// New arma la puerta. anotar recibe cada pedido medido; quien dice qué token
// lo hizo (auth.Caller).
func New(ups []Upstream, anotar func(Registro), quien func(*http.Request) string) *Gateway {
	m := map[string]Upstream{}
	for _, u := range ups {
		m[u.Nombre] = u
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 5 * time.Minute // un modelo puede pensar un rato antes de contestar
	return &Gateway{ups: m, anotar: anotar, quien: quien, now: time.Now,
		cli: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Proveedores lista los nombres encendidos (para el visor y el asistente).
func (g *Gateway) Proveedores() []string {
	var out []string
	for _, c := range conocidos {
		if _, ok := g.ups[c.nombre]; ok {
			out = append(out, c.nombre)
		}
	}
	return out
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	resto := strings.TrimPrefix(r.URL.Path, "/gw/")
	nombre, camino, _ := strings.Cut(resto, "/")
	up, ok := g.ups[nombre]
	if !ok {
		errorJSON(w, http.StatusNotFound, "la puerta no tiene configurado el proveedor "+fmt.Sprintf("%q", nombre))
		return
	}
	cuerpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPedido))
	if err != nil {
		errorJSON(w, http.StatusRequestEntityTooLarge, "pedido demasiado grande o ilegible")
		return
	}
	var meta struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	_ = json.Unmarshal(cuerpo, &meta)
	if up.Tipo == OpenAI && meta.Stream {
		cuerpo = pedirUsoAlFinal(cuerpo)
	}
	cuerpo, ap := g.mej.aplicar(r.Context(), up.Tipo, camino, cuerpo, meta.Model)

	destino := *up.URL
	destino.Path = strings.TrimRight(up.URL.Path, "/") + "/" + camino
	destino.RawQuery = r.URL.RawQuery
	req, err := http.NewRequestWithContext(r.Context(), r.Method, destino.String(), bytes.NewReader(cuerpo))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "pedido inválido")
		return
	}
	copiarCabeceras(req.Header, r.Header)
	for _, h := range []string{"Authorization", "X-Api-Key", "Cookie", "Accept-Encoding"} {
		req.Header.Del(h) // ni el token de COGO ni nada del cliente llega al proveedor
	}
	switch {
	case up.Clave == "":
	case up.Tipo == Anthropic:
		req.Header.Set("X-Api-Key", up.Clave)
	default:
		req.Header.Set("Authorization", "Bearer "+up.Clave)
	}

	reg := Registro{Hora: g.now().UTC(), Upstream: up.Nombre, Modelo: meta.Model, Stream: meta.Stream,
		Variante: ap.variante, Elegibles: ap.elegibles, Aplicadas: ap.aplicadas, ModeloOriginal: ap.modeloOriginal}
	if ap.modelo != "" {
		reg.Modelo = ap.modelo
	}
	if g.quien != nil {
		reg.Quien = g.quien(r)
	}
	inicio := g.now()
	resp, err := g.cli.Do(req)
	if err != nil {
		reg.Status, reg.LatenciaMs = http.StatusBadGateway, g.now().Sub(inicio).Milliseconds()
		g.registrar(reg)
		errorJSON(w, http.StatusBadGateway, "no se pudo llegar al proveedor")
		return
	}
	defer resp.Body.Close()
	copiarCabeceras(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	reg.Status = resp.StatusCode

	lector := nuevoLector(up.Tipo, strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"), &reg)
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			lector.Write(buf[:n])
			if _, werr := w.Write(buf[:n]); werr != nil {
				break
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			break
		}
	}
	lector.Cerrar()
	reg.LatenciaMs = g.now().Sub(inicio).Milliseconds()
	g.registrar(reg)
}

func (g *Gateway) registrar(r Registro) {
	if g.anotar != nil {
		g.anotar(r)
	}
}

// pedirUsoAlFinal agrega stream_options.include_usage a un pedido estilo
// OpenAI con stream, si no lo traía: sin eso el proveedor no informa el uso.
// Trabaja sobre los valores crudos para no tocar nada más del pedido.
func pedirUsoAlFinal(cuerpo []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(cuerpo, &m) != nil {
		return cuerpo
	}
	var so map[string]json.RawMessage
	if raw, ok := m["stream_options"]; ok {
		if json.Unmarshal(raw, &so) != nil {
			return cuerpo
		}
		if _, ya := so["include_usage"]; ya {
			return cuerpo
		}
	} else {
		so = map[string]json.RawMessage{}
	}
	so["include_usage"] = json.RawMessage("true")
	raw, err := json.Marshal(so)
	if err != nil {
		return cuerpo
	}
	m["stream_options"] = raw
	out, err := json.Marshal(m)
	if err != nil {
		return cuerpo
	}
	return out
}

var saltoAPaso = map[string]bool{"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true,
	"Proxy-Authorization": true, "Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	"Content-Length": true, "Set-Cookie": true}

func copiarCabeceras(dst, src http.Header) {
	for k, vs := range src {
		if saltoAPaso[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}

func errorJSON(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"type": "cogo_gateway", "message": msg}})
}
