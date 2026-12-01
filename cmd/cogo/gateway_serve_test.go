package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/gateway"
	"github.com/diegoparras/cogo/internal/jev"
	"github.com/diegoparras/cogo/internal/llm"
	"github.com/diegoparras/cogo/internal/tokens"
)

// La puerta con el gate de verdad: sin token de COGO no pasa; con el token en
// x-api-key (como lo manda una herramienta estilo Anthropic) pasa, al
// proveedor le llega la llave real y el gasto queda medido a nombre del token.
func TestLaPuertaPideTokenYMide(t *testing.T) {
	var llaveVista string
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llaveVista = r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"model":"claude-opus-5-5","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer prov.Close()
	t.Setenv("COGO_GW_ANTHROPIC_KEY", "sk-real")
	t.Setenv("COGO_GW_ANTHROPIC_URL", prov.URL)
	t.Setenv("COGO_MCP_TOKEN", "raiz")
	t.Setenv("AUTH_MODE", "")

	dir := t.TempDir()
	store := tokens.Open(dir)
	tok, _, _ := store.Create("Claude Code", "", false, "2026-11-30")
	authn, _ := auth.FromEnv(context.Background())
	authn.SetVerifierConPerfil(verificadorConAudiencia(store, nil))
	puerta, alm, err := configurarPuerta(dir, "127.0.0.1:0", authn)
	if err != nil || puerta == nil {
		t.Fatalf("la puerta se enciende con una llave de proveedor: %v", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/gw/", puerta)
	ts := httptest.NewServer(authn.Gate(mux))
	defer ts.Close()

	resp, _ := http.Post(ts.URL+"/gw/anthropic/v1/messages", "application/json", strings.NewReader(`{"model":"x"}`))
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("sin token de COGO no pasa: %d", resp.StatusCode)
	}

	req, _ := http.NewRequest("POST", ts.URL+"/gw/anthropic/v1/messages", strings.NewReader(`{"model":"claude-opus-5-5"}`))
	req.Header.Set("X-Api-Key", tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || llaveVista != "sk-real" {
		t.Fatalf("pasa, y al proveedor le llega la llave real: %d %q", resp.StatusCode, llaveVista)
	}
	// El registro se escribe apenas después de que la respuesta terminó de
	// llegar: se espera un momento en vez de leerlo en el mismo instante.
	var res gateway.Resumen
	for i := 0; i < 50; i++ {
		b, _ := json.Marshal(resumenDeGasto(dir, alm)(7))
		res = gateway.Resumen{}
		json.Unmarshal(b, &res)
		if res.Total.Pedidos > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if res.Total.Pedidos != 1 || res.Total.Entrada != 10 || res.PorQuien["token:Claude Code"].Pedidos != 1 {
		t.Fatalf("el gasto queda medido a nombre del token: %+v", res)
	}
}

// La puerta gasta llaves: fuera de loopback y sin auth, no se enciende.
func TestLaPuertaNoQuedaAbierta(t *testing.T) {
	t.Setenv("COGO_GW_OPENAI_KEY", "sk-real")
	t.Setenv("COGO_MCP_TOKEN", "")
	t.Setenv("AUTH_MODE", "")
	authn, _ := auth.FromEnv(context.Background())
	if _, _, err := configurarPuerta(t.TempDir(), ":8080", authn); err == nil {
		t.Fatal("sin auth y fuera de loopback, la puerta no arranca")
	}
	if p, _, err := configurarPuerta(t.TempDir(), "127.0.0.1:8080", authn); err != nil || p == nil {
		t.Fatalf("en loopback sí: %v", err)
	}
}

type modeloFalso struct{ resp string }

func (modeloFalso) Available() bool { return true }
func (modeloFalso) Name() string    { return "falso" }
func (m modeloFalso) Complete(context.Context, string) (string, error) {
	return m.resp, nil
}

// El modo deidad manda: los modos de cada mejora y quién juzga se leen de los
// parámetros en cada pedido.
func TestMejorasDeLaPuertaSiguenAlModoDeidad(t *testing.T) {
	var respuesta string
	jevSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuesta)
	}))
	defer jevSrv.Close()
	t.Setenv("COGO_JEV_API_KEY", "")
	sinJev := jev.FromEnv()
	conJev := jev.FromEnv()
	conJev.URL, conJev.Clave = jevSrv.URL, "k"
	t.Cleanup(func() {
		for _, k := range []string{"puerta.cache", "puerta.juez"} {
			pars.Restaurar(k, "test")
		}
	})

	m := mejorasDeLaPuerta(t.TempDir(), sinJev, llm.Noop{})
	if m.Modo("cache") != gateway.Apagado || m.Juez() != nil {
		t.Fatal("de fábrica: todo apagado y sin juez")
	}
	pars.Poner("puerta.cache", "experimento", "test")
	if m.Modo("cache") != gateway.Experimento {
		t.Fatal("un cambio en el modo deidad vale en el pedido siguiente")
	}

	m = mejorasDeLaPuerta(t.TempDir(), sinJev, modeloFalso{"simple 0.9"})
	if s, c, ok := m.Juez().EsSimple(context.Background(), "x"); !s || c != 0.9 || !ok {
		t.Fatal("en auto, sin Jev, juzga el modelo chico")
	}

	m = mejorasDeLaPuerta(t.TempDir(), conJev, modeloFalso{"complex 0.9"})
	respuesta = `{"model":"jev","answers":{"q":{"type":"choice","choice":"simple","probabilities":{"simple":0.93,"complex":0.07}}}}`
	if s, c, ok := m.Juez().EsSimple(context.Background(), "renombrá x"); !s || c != 0.93 || !ok {
		t.Fatalf("en auto, Jev va primero: %v %v %v", s, c, ok)
	}
	respuesta = `{"model":"jev","answers":{"q":{"type":"choice","choice":"unclear","confidence":0.99}}}`
	if _, _, ok := m.Juez().EsSimple(context.Background(), "ok"); ok {
		t.Fatal("si Jev duda, se abstiene")
	}
	pars.Poner("puerta.juez", "modelo", "test")
	if s, _, ok := m.Juez().EsSimple(context.Background(), "x"); s || !ok {
		t.Fatal("elegido modelo: juzga el modelo aunque haya Jev")
	}
}
