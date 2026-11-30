package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// proveedor de mentira: guarda lo que recibió y contesta lo que se le pida.
type falso struct {
	mu      sync.Mutex
	cabs    http.Header
	cuerpo  []byte
	camino  string
	respond func(w http.ResponseWriter)
}

func (f *falso) servidor(t *testing.T) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.cabs, f.camino = r.Header.Clone(), r.URL.Path
		f.cuerpo, _ = io.ReadAll(r.Body)
		f.mu.Unlock()
		f.respond(w)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func armar(t *testing.T, tipo Tipo, f *falso) (*httptest.Server, *[]Registro) {
	up, _ := url.Parse(f.servidor(t).URL)
	var regs []Registro
	var mu sync.Mutex
	g := New([]Upstream{{Nombre: "prov", URL: up, Clave: "llave-real-del-proveedor", Tipo: tipo}},
		func(r Registro) { mu.Lock(); regs = append(regs, r); mu.Unlock() },
		func(*http.Request) string { return "token:Claude Code" })
	ts := httptest.NewServer(g)
	t.Cleanup(ts.Close)
	return ts, &regs
}

// Anthropic sin stream: la llave del cliente (el token de COGO) no llega al
// proveedor; llega la real. La respuesta vuelve igual y el uso queda medido.
func TestAnthropicSinStream(t *testing.T) {
	f := &falso{respond: func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"model":"claude-opus-5-5","stop_reason":"end_turn","usage":{"input_tokens":120,"output_tokens":30,"cache_read_input_tokens":900,"cache_creation_input_tokens":50}}`)
	}}
	ts, regs := armar(t, Anthropic, f)
	req, _ := http.NewRequest("POST", ts.URL+"/gw/prov/v1/messages?beta=true", strings.NewReader(`{"model":"claude-opus-5-5","max_tokens":10,"messages":[]}`))
	req.Header.Set("Authorization", "Bearer cogo_token_del_cliente")
	req.Header.Set("X-Api-Key", "cogo_token_del_cliente")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "end_turn") {
		t.Fatalf("la respuesta vuelve igual: %d %s", resp.StatusCode, body)
	}
	if f.cabs.Get("X-Api-Key") != "llave-real-del-proveedor" || f.cabs.Get("Authorization") != "" {
		t.Fatalf("al proveedor le llega la llave real y nada del cliente: %v", f.cabs)
	}
	if f.cabs.Get("Anthropic-Version") != "2023-06-01" || f.camino != "/v1/messages" {
		t.Fatalf("lo demás pasa igual: %s %v", f.camino, f.cabs)
	}
	r := (*regs)[0]
	if r.Modelo != "claude-opus-5-5" || r.Entrada != 120 || r.Salida != 30 || r.CacheLectura != 900 || r.CacheEscritura != 50 || r.Fin != "end_turn" || r.Quien != "token:Claude Code" {
		t.Fatalf("registro: %+v", r)
	}
}

// Anthropic con stream: los eventos pasan tal cual y el uso se arma del
// message_start y el último message_delta.
func TestAnthropicConStream(t *testing.T) {
	eventos := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-sonnet-5-5\",\"usage\":{\"input_tokens\":200,\"cache_read_input_tokens\":5000,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hola\"}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":45}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	f := &falso{respond: func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, parte := range strings.SplitAfter(eventos, "\n\n") {
			io.WriteString(w, parte)
			w.(http.Flusher).Flush()
		}
	}}
	ts, regs := armar(t, Anthropic, f)
	resp, err := http.Post(ts.URL+"/gw/prov/v1/messages", "application/json", strings.NewReader(`{"model":"claude-sonnet-5-5","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != eventos {
		t.Fatal("el stream llega intacto")
	}
	r := (*regs)[0]
	if !r.Stream || r.Entrada != 200 || r.Salida != 45 || r.CacheLectura != 5000 || r.Fin != "tool_use" {
		t.Fatalf("registro del stream: %+v", r)
	}
}

// OpenAI con stream: la puerta pide el uso al final (si no venía), y lo mide.
func TestOpenAIConStreamPideElUso(t *testing.T) {
	f := &falso{respond: func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"model\":\"gpt-6\",\"choices\":[{\"delta\":{\"content\":\"hola\"},\"finish_reason\":null}]}\n\n")
		io.WriteString(w, "data: {\"model\":\"gpt-6\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		io.WriteString(w, "data: {\"model\":\"gpt-6\",\"choices\":[],\"usage\":{\"prompt_tokens\":80,\"completion_tokens\":12,\"prompt_tokens_details\":{\"cached_tokens\":64}}}\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}}
	ts, regs := armar(t, OpenAI, f)
	resp, err := http.Post(ts.URL+"/gw/prov/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"gpt-6","stream":true,"seed":12345678901234567,"messages":[{"role":"user","content":"hola"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	var enviado map[string]json.RawMessage
	json.Unmarshal(f.cuerpo, &enviado)
	if string(enviado["stream_options"]) != `{"include_usage":true}` || string(enviado["seed"]) != "12345678901234567" {
		t.Fatalf("pide el uso y no toca lo demás: %s", f.cuerpo)
	}
	if f.cabs.Get("Authorization") != "Bearer llave-real-del-proveedor" {
		t.Fatal("OpenAI recibe la llave real como Bearer")
	}
	r := (*regs)[0]
	if r.Modelo != "gpt-6" || r.Entrada != 80 || r.Salida != 12 || r.CacheLectura != 64 || r.Fin != "stop" {
		t.Fatalf("registro: %+v", r)
	}
}

func TestProveedorDesconocido(t *testing.T) {
	g := New(nil, nil, nil)
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest("POST", "/gw/nadie/v1/messages", strings.NewReader("{}")))
	if rec.Code != 404 {
		t.Fatalf("un proveedor no configurado da 404: %d", rec.Code)
	}
}

func TestDesdeEntorno(t *testing.T) {
	env := map[string]string{"COGO_GW_ANTHROPIC_KEY": "a", "COGO_GW_OLLAMA_URL": "http://ollama:11434", "COGO_GW_OPENAI_URL": "https://x.ejemplo"}
	ups, err := DesdeEntorno(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	nombres := []string{}
	for _, u := range ups {
		nombres = append(nombres, u.Nombre)
	}
	if strings.Join(nombres, ",") != "anthropic,ollama" {
		t.Fatalf("se encienden Anthropic (con llave) y Ollama (con URL); OpenAI sin llave no: %v", nombres)
	}
}

// El almacén guarda solo números y resume con los precios que haya.
func TestAlmacenYResumen(t *testing.T) {
	a := AbrirAlmacen(t.TempDir())
	ahora := time.Now().UTC()
	a.Anotar(Registro{Hora: ahora, Quien: "token:A", Modelo: "claude-opus-5-5", Status: 200, Entrada: 1_000_000, Salida: 100_000})
	a.Anotar(Registro{Hora: ahora, Quien: "token:B", Modelo: "llama3", Status: 500})
	a.Anotar(Registro{Hora: ahora.AddDate(0, 0, -10), Modelo: "viejo", Status: 200})
	regs := a.Leer(ahora.AddDate(0, 0, -7))
	if len(regs) != 2 {
		t.Fatalf("solo los de la última semana: %d", len(regs))
	}
	res := Resumir(regs, map[string]Precio{"claude-opus": {Entrada: 5, Salida: 25}}, ahora.AddDate(0, 0, -7))
	if res.Total.Pedidos != 2 || res.Total.Errores != 1 {
		t.Fatalf("totales: %+v", res.Total)
	}
	if res.Total.CostoUSD < 7.49 || res.Total.CostoUSD > 7.51 {
		t.Fatalf("costo: 1M entrada a 5 + 100k salida a 25 = 7,5: %v", res.Total.CostoUSD)
	}
	if len(res.SinPrecio) != 1 || res.SinPrecio[0] != "llama3" {
		t.Fatalf("avisa qué modelos no tienen precio: %v", res.SinPrecio)
	}
}
