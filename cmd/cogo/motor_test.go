package main

import (
	"os"
	"path/filepath"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/diegoparras/cogo/internal/afuera"
	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/confidence"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/journal"
	"github.com/diegoparras/cogo/internal/motor"
)

// estadoDeUnCheck siembra una nota con un check afirmado por emisor y devuelve su estado con los penalizados que
// calcula el motor de COGO para ese vault (la calibración viene apagada por defecto).
func estadoDeUnCheck(t *testing.T, dir, emisor, attested string) confidence.Estado {
	t.Helper()
	hoy := core.NewDate(2026, 9, 8)
	n := &core.Note{ID: "pool", Type: "architecture", Author: "diego", LastVerified: hoy,
		Evidence: []core.Evidence{{Kind: "command_output", Ref: "k6.log:1"}},
		Check:    core.Check{Test: "k6 p95 < 400ms", Status: "not_run"}}
	vault := map[string]*core.Note{"pool": n}
	j, err := journal.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Sembrar(j, vault, core.EvaluateVaultCore(vault, nil, hoy)); err != nil {
		t.Fatal(err)
	}
	antes := *n
	n.Check.Status, n.Check.Attested, n.Check.AttestedBy = "passed", attested, emisor
	n.LastVerified = hoy
	if err := journal.RegistrarCambio(j, &antes, n); err != nil {
		t.Fatal(err)
	}
	evs, _ := j.All()
	final, _ := motor.EstadosCon(vault, nil, hoy, evs, motor.Opciones{Penalizados: emisoresPenalizados(dir, evs)})
	return final["pool"]
}

func TestLoDeAfueraQuedaAmarillo(t *testing.T) {
	dir := t.TempDir()
	if err := afuera.Anotar(dir, "token:visita", true); err != nil {
		t.Fatal(err)
	}
	if got := estadoDeUnCheck(t, dir, "token:visita", core.AttestDeclared); got != confidence.CheckDeclared {
		t.Fatalf("lo que declara un emisor de afuera tiene que quedar en check_declared, es %s", got)
	}
}

func TestLoMismoDeLaCasaLlegaAVerde(t *testing.T) {
	dir := t.TempDir()
	if err := afuera.Anotar(dir, "token:visita", true); err != nil {
		t.Fatal(err)
	}
	// Otro emisor, que no es de afuera, conserva lo que declara.
	if got := estadoDeUnCheck(t, dir, "token:casera", core.AttestDeclared); got != confidence.ClaimedPassed {
		t.Fatalf("un emisor de la casa no se toca: esperaba claimed_passed, es %s", got)
	}
	// Y si la llave deja de ser de afuera, vuelve a valer.
	if err := afuera.Anotar(dir, "token:visita", false); err != nil {
		t.Fatal(err)
	}
	if got := estadoDeUnCheck(t, dir, "token:visita", core.AttestDeclared); got != confidence.ClaimedPassed {
		t.Fatalf("sacada de la lista: esperaba claimed_passed, es %s", got)
	}
}

func TestCheckDelRunnerNoCambia(t *testing.T) {
	dir := t.TempDir()
	conLista := estadoDeUnCheck(t, dir, "token:visita", core.AttestExecuted)
	if err := afuera.Anotar(dir, "token:visita", true); err != nil {
		t.Fatal(err)
	}
	if got := estadoDeUnCheck(t, dir, "token:visita", core.AttestExecuted); got != conLista {
		t.Fatalf("un check ejecutado por el runner no depende de quién lo pidió: antes %s, ahora %s", conLista, got)
	}
}

func TestEmisoresPenalizadosSinNadaEsVacio(t *testing.T) {
	if got := emisoresPenalizados(t.TempDir(), nil); len(got) != 0 {
		t.Fatalf("sin lista y con la calibración apagada no hay penalizados: %v", got)
	}
}

// El middleware de la oficina anota a las llaves y sólo a ellas.
func TestAnotarAfueraSoloDeLlaves(t *testing.T) {
	dir := t.TempDir()
	h := anotarAfuera(dir)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	pedir := func(quien string, afuera bool) {
		req := httptest.NewRequest("POST", "/mcp", nil)
		req = req.WithContext(auth.ConPorteria(req.Context(), quien, false, false, "", afuera))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("el pedido tiene que seguir: %d", rec.Code)
		}
	}
	pedir("token:visita", true)
	pedir("user:ana@x.com", true)
	pedir("root", true)
	e := afuera.Emisores(dir)
	if !e["token:visita"] || len(e) != 1 {
		t.Fatalf("sólo la llave se anota: %v", e)
	}
	pedir("token:visita", false)
	if len(afuera.Emisores(dir)) != 0 {
		t.Fatalf("la llave dejó de ser de afuera: %v", afuera.Emisores(dir))
	}
}

// Cableado como lo arma serve.go: la portería (el Gate) va afuera y anotarAfuera adentro. Aunque la lista no se pueda
// escribir, el emisor de afuera sigue penalizado.
func TestAnotarAfueraDetrasDeLaPorteriaFallaCerrado(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".cogo"), []byte("no soy una carpeta"), 0o644); err != nil {
		t.Fatal(err)
	}
	llego := false
	var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { llego = true; w.WriteHeader(http.StatusNoContent) })
	h = anotarAfuera(dir)(h)
	h = auth.DetrasDePorteria(secretoDetras).Gate(h)
	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set(auth.HdrSecreto, secretoDetras)
	req.Header.Set(auth.HdrQuien, "token:visita")
	req.Header.Set(auth.HdrAfuera, "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !llego || rec.Code != http.StatusNoContent {
		t.Fatalf("el pedido sigue aunque no se pueda escribir: %d", rec.Code)
	}
	if !emisoresPenalizados(dir, nil)["token:visita"] {
		t.Fatal("la llave de afuera tiene que seguir penalizada aunque no se pudo escribir la lista")
	}
}
