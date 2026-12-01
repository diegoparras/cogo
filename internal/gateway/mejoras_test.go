package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type juezFijo struct {
	simple bool
	conf   float64
	ok     bool
	visto  string
}

func (j *juezFijo) EsSimple(_ context.Context, texto string) (bool, float64, bool) {
	j.visto = texto
	return j.simple, j.conf, j.ok
}

func modos(m map[string]Modo) func(string) Modo {
	return func(x string) Modo {
		if v, ok := m[x]; ok {
			return v
		}
		return Apagado
	}
}

const pedidoAnthropic = `{"model":"claude-opus-5-5","max_tokens":10,"system":"Sos un asistente.","tools":[{"name":"a"},{"name":"b"}],"messages":[{"role":"user","content":"hola"},{"role":"assistant","content":"qué tal"},{"role":"user","content":[{"type":"text","text":"renombrá x a y"}]}]}`

// El caché marca el system y la última herramienta, y no pisa lo que el
// cliente ya marcó.
func TestMarcarCache(t *testing.T) {
	out, ok := marcarCache([]byte(pedidoAnthropic))
	if !ok {
		t.Fatal("un pedido sin marcas se marca")
	}
	var p struct {
		System []map[string]any `json:"system"`
		Tools  []map[string]any `json:"tools"`
		Model  string           `json:"model"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.System) != 1 || p.System[0]["text"] != "Sos un asistente." || p.System[0]["cache_control"] == nil {
		t.Fatalf("el system de texto pasa a un bloque marcado: %+v", p.System)
	}
	if p.Tools[0]["cache_control"] != nil || p.Tools[1]["cache_control"] == nil || p.Model != "claude-opus-5-5" {
		t.Fatalf("solo la última herramienta, y el resto igual: %+v", p.Tools)
	}
	ya := strings.Replace(pedidoAnthropic, `{"name":"b"}`, `{"name":"b","cache_control":{"type":"ephemeral"}}`, 1)
	if out, ok := marcarCache([]byte(ya)); ok || string(out) != ya {
		t.Fatal("si el cliente ya marcó, no se toca nada")
	}
	if _, ok := marcarCache([]byte(`{"model":"x","messages":[]}`)); ok {
		t.Fatal("sin system ni herramientas no hay nada que marcar")
	}
}

// En experimento, los pedidos se reparten por turnos entre base y la mejora;
// solo la variante cambia el pedido.
func TestExperimentoReparte(t *testing.T) {
	m := &Mejoras{Modo: modos(map[string]Modo{MejoraCache: Experimento})}
	cuenta := map[string]int{}
	for i := 0; i < 10; i++ {
		out, a := m.aplicar(context.Background(), Anthropic, "v1/messages", []byte(pedidoAnthropic), "claude-opus-5-5")
		cuenta[a.variante]++
		if len(a.elegibles) != 1 || a.elegibles[0] != MejoraCache {
			t.Fatalf("el caché es elegible: %+v", a)
		}
		cambio := string(out) != pedidoAnthropic
		if cambio != (a.variante == MejoraCache) || cambio != (len(a.aplicadas) == 1) {
			t.Fatalf("solo la variante cambia el pedido: %+v", a)
		}
	}
	if cuenta["base"] != 5 || cuenta[MejoraCache] != 5 {
		t.Fatalf("mitad y mitad: %v", cuenta)
	}
	// OpenAI no tiene caché que marcar, y un count_tokens no se toca.
	if _, a := m.aplicar(context.Background(), OpenAI, "v1/chat/completions", []byte(`{}`), "gpt"); len(a.elegibles) != 0 {
		t.Fatalf("en OpenAI no aplica: %+v", a)
	}
	if out, a := m.aplicar(context.Background(), Anthropic, "v1/messages/count_tokens", []byte(pedidoAnthropic), "x"); a.variante != "" || string(out) != pedidoAnthropic {
		t.Fatal("un pedido que no genera respuesta pasa igual")
	}
	// Apagado: nada.
	m.Modo = modos(nil)
	if out, a := m.aplicar(context.Background(), Anthropic, "v1/messages", []byte(pedidoAnthropic), "x"); a.variante != "base" || len(a.elegibles) != 0 || string(out) != pedidoAnthropic {
		t.Fatal("apagado no toca nada")
	}
}

// El ruteo cambia el modelo solo si hay destino, el juez dice simple y está
// por encima del umbral. Si duda o se abstiene, va el modelo pedido.
func TestRuteo(t *testing.T) {
	j := &juezFijo{simple: true, conf: 0.9, ok: true}
	m := &Mejoras{
		Modo:      modos(map[string]Modo{MejoraRuteo: Encendido}),
		Ruteo:     func() map[string]string { return map[string]string{"claude-opus-5-5": "claude-haiku-5-5"} },
		Juez:      func() Juez { return j },
		Confianza: func() float64 { return 0.8 },
	}
	out, a := m.aplicar(context.Background(), Anthropic, "v1/messages", []byte(pedidoAnthropic), "claude-opus-5-5")
	if !strings.Contains(string(out), `"model":"claude-haiku-5-5"`) || a.modeloOriginal != "claude-opus-5-5" || a.aplicadas[0] != MejoraRuteo {
		t.Fatalf("simple y seguro: al barato: %s %+v", out, a)
	}
	if j.visto != "renombrá x a y" {
		t.Fatalf("el juez ve solo el último mensaje del usuario: %q", j.visto)
	}
	for _, caso := range []juezFijo{{simple: true, conf: 0.7, ok: true}, {simple: false, conf: 0.99, ok: true}, {ok: false}} {
		*j = caso
		if out, a := m.aplicar(context.Background(), Anthropic, "v1/messages", []byte(pedidoAnthropic), "claude-opus-5-5"); string(out) != pedidoAnthropic || len(a.aplicadas) != 0 {
			t.Fatalf("%+v: va el modelo pedido", caso)
		}
	}
	// Sin destino para ese modelo, o sin juez, ni siquiera es elegible.
	m.Modo = modos(map[string]Modo{MejoraRuteo: Experimento})
	if _, a := m.aplicar(context.Background(), Anthropic, "v1/messages", []byte(pedidoAnthropic), "otro-modelo"); len(a.elegibles) != 0 {
		t.Fatal("sin destino no es elegible")
	}
	m.Juez = func() Juez { return nil }
	if _, a := m.aplicar(context.Background(), Anthropic, "v1/messages", []byte(pedidoAnthropic), "claude-opus-5-5"); len(a.elegibles) != 0 {
		t.Fatal("sin juez no es elegible")
	}
}

// De punta a punta: el proveedor recibe el modelo barato y el registro dice
// qué pasó.
func TestRuteoPorLaPuerta(t *testing.T) {
	f := &falso{respond: func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"model":"claude-haiku-5-5","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
	}}
	up, _ := url.Parse(f.servidor(t).URL)
	var mu sync.Mutex
	var regs []Registro
	g := New([]Upstream{{Nombre: "prov", URL: up, Clave: "k", Tipo: Anthropic}},
		func(r Registro) { mu.Lock(); regs = append(regs, r); mu.Unlock() }, nil)
	g.UsarMejoras(&Mejoras{
		Modo:  modos(map[string]Modo{MejoraRuteo: Encendido}),
		Ruteo: func() map[string]string { return map[string]string{"claude-opus-5-5": "claude-haiku-5-5"} },
		Juez:  func() Juez { return &juezFijo{simple: true, conf: 0.95, ok: true} },
	})
	ts := httptest.NewServer(g)
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/gw/prov/v1/messages", "application/json", strings.NewReader(pedidoAnthropic))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	f.mu.Lock()
	recibido := string(f.cuerpo)
	f.mu.Unlock()
	if !strings.Contains(recibido, `"model":"claude-haiku-5-5"`) {
		t.Fatalf("al proveedor le llega el modelo barato: %s", recibido)
	}
	var r Registro
	for i := 0; i < 50; i++ {
		mu.Lock()
		if len(regs) > 0 {
			r = regs[0]
		}
		mu.Unlock()
		if r.Upstream != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.ModeloOriginal != "claude-opus-5-5" || r.Modelo != "claude-haiku-5-5" || len(r.Aplicadas) != 1 {
		t.Fatalf("el registro dice qué pidió y qué se usó: %+v", r)
	}
}

func TestLeerVeredicto(t *testing.T) {
	casos := map[string][3]any{
		"simple 0.9":        {true, 0.9, true},
		"complex 0.75\n":    {false, 0.75, true},
		"**simple** 1":      {true, 1.0, true},
		"unclear 0.5":       {false, 0.0, false},
		"simple":            {false, 0.0, false},
		"simple muy seguro": {false, 0.0, false},
		"simple 7":          {false, 0.0, false},
	}
	for in, want := range casos {
		s, c, ok := leerVeredicto(in)
		if s != want[0] || c != want[1] || ok != want[2] {
			t.Errorf("%q: %v %v %v", in, s, c, ok)
		}
	}
}

func TestLeerRuteo(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".cogo"), 0o700)
	os.WriteFile(filepath.Join(dir, ".cogo", "ruteo.json"), []byte(`{"claude-opus-5-5":"claude-haiku-5-5","gpt-6":"gpt-6"}`), 0o600)
	m := LeerRuteo(dir)()
	if m["claude-opus-5-5"] != "claude-haiku-5-5" || m["gpt-6"] != "" {
		t.Fatalf("lee el mapa y descarta rutear a sí mismo: %v", m)
	}
	if LeerRuteo(t.TempDir())() != nil {
		t.Fatal("sin archivo, sin ruteo")
	}
}

// La comparación: sin datos suficientes no opina; con datos, el veredicto
// sigue al costo y a las señales de calidad.
func TestComparar(t *testing.T) {
	precios := map[string]Precio{"claude": {Entrada: 3, Salida: 15, CacheLectura: 0.3, CacheEscritura: 3.75}}
	arma := func(n int, variante string, entrada, cache int64, error, corte int) []Registro {
		var out []Registro
		for i := 0; i < n; i++ {
			r := Registro{Modelo: "claude-opus-5-5", Status: 200, Entrada: entrada, CacheLectura: cache, Salida: 100,
				Variante: variante, Elegibles: []string{MejoraCache}}
			if variante == MejoraCache {
				r.Aplicadas = []string{MejoraCache}
			}
			if i < error {
				r.Status = 500
			}
			if i < corte {
				r.Fin = "max_tokens"
			}
			out = append(out, r)
		}
		return out
	}
	poco := append(arma(10, "base", 10000, 0, 0, 0), arma(10, MejoraCache, 1000, 9000, 0, 0)...)
	if c := Comparar(poco, precios); len(c) != 1 || c[0].Ahorro != nil || !strings.HasPrefix(c[0].Veredicto, "faltan datos") {
		t.Fatalf("con 10 por grupo no opina: %+v", c)
	}
	bien := append(arma(40, "base", 10000, 0, 0, 0), arma(40, MejoraCache, 1000, 9000, 0, 0)...)
	c := Comparar(bien, precios)[0]
	if c.Ahorro == nil || *c.Ahorro < 0.5 || !c.CalidadOK || !strings.HasPrefix(c.Veredicto, "conviene") || c.Variante.DelCache < 0.89 {
		t.Fatalf("más caché, mismo resultado: conviene: %+v", c)
	}
	peor := append(arma(40, "base", 10000, 0, 0, 0), arma(40, MejoraCache, 1000, 9000, 0, 5)...)
	if c := Comparar(peor, precios)[0]; c.CalidadOK || !strings.HasPrefix(c.Veredicto, "no conviene") {
		t.Fatalf("más respuestas cortadas: no conviene aunque ahorre: %+v", c)
	}
	sinPrecio := append(arma(40, "base", 10000, 0, 0, 0), arma(40, MejoraCache, 1000, 9000, 0, 0)...)
	if c := Comparar(sinPrecio, nil)[0]; c.Ahorro != nil || !strings.Contains(c.Veredicto, "precios") {
		t.Fatalf("sin precios no inventa dólares: %+v", c)
	}
	if len(Comparar(arma(5, "", 1, 0, 0, 0)[:0], precios)) != 0 {
		t.Fatal("sin experimentos, no hay comparación")
	}
}
