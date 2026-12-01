package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/accion"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/gateway"
)

func TestLeerOpinion(t *testing.T) {
	casos := []struct {
		in             string
		objeta, ok     bool
		razonContenida string
	}{
		{"OK", false, true, ""},
		{"ok.", false, true, ""},
		{"**OK**", false, true, ""},
		{"OBJECT: the backup note is from last year", true, true, "backup note"},
		{"object - staging is shared with QA today\nmore text", true, true, "shared with QA"},
		{"I think it is fine", false, false, ""},
		{"", false, false, ""},
	}
	for _, c := range casos {
		obj, razon, ok := leerOpinion(c.in)
		if obj != c.objeta || ok != c.ok || !strings.Contains(razon, c.razonContenida) {
			t.Errorf("%q → %v %q %v", c.in, obj, razon, ok)
		}
	}
}

// Dos proveedores falsos: uno estilo OpenAI y uno estilo Anthropic, cada uno
// con lo que se le pida contestar.
func proveedoresFalsos(t *testing.T, openai, anthropic string) (*atomic.Int32, func()) {
	t.Helper()
	var llamadas atomic.Int32
	oa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llamadas.Add(1)
		io.WriteString(w, `{"model":"gpt-x","choices":[{"message":{"content":`+openai+`},"finish_reason":"stop"}],"usage":{"prompt_tokens":200,"completion_tokens":3}}`)
	}))
	an := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llamadas.Add(1)
		io.WriteString(w, `{"model":"claude-x","content":[{"type":"text","text":`+anthropic+`}],"stop_reason":"end_turn","usage":{"input_tokens":210,"output_tokens":9}}`)
	}))
	uo, _ := url.Parse(oa.URL)
	ua, _ := url.Parse(an.URL)
	antes := proveedoresDeConsenso
	proveedoresDeConsenso = func() ([]gateway.Upstream, error) {
		return []gateway.Upstream{{Nombre: "openai", URL: uo, Clave: "k", Tipo: gateway.OpenAI}, {Nombre: "anthropic", URL: ua, Clave: "k", Tipo: gateway.Anthropic}}, nil
	}
	return &llamadas, func() { proveedoresDeConsenso = antes; oa.Close(); an.Close() }
}

func conConsenso(t *testing.T, modelos string) {
	t.Helper()
	pars.Poner("consenso.activo", true, "test")
	pars.Poner("consenso.modelos", modelos, "test")
	t.Cleanup(func() {
		pars.Restaurar("consenso.activo", "test")
		pars.Restaurar("consenso.modelos", "test")
	})
}

func vaultDeConsenso() map[string]*core.Note {
	return map[string]*core.Note{"backup": {ID: "backup", Body: "## Claim\nStaging has a verified backup from today."}}
}

func TestElConsensoSoloFrena(t *testing.T) {
	d := &deps{dir: t.TempDir()}
	autoriza := accion.Veredicto{Autoriza: true, Clase: string(accion.Irreversible), Porque: "verified"}

	// Apagado: no se consulta a nadie.
	llamadas, cerrar := proveedoresFalsos(t, `"OK"`, `"OK"`)
	if v, txt := aplicarConsenso(context.Background(), d, autoriza, "drop the staging db", vaultDeConsenso(), []string{"backup"}); !v.Autoriza || txt != "" || llamadas.Load() != 0 {
		t.Fatal("apagado, nada cambia y no se gasta")
	}
	cerrar()

	// Todos de acuerdo: nada cambia (el acuerdo no suma respaldo).
	conConsenso(t, "openai:gpt-x, anthropic:claude-x, xai:grok (no está encendido)")
	llamadas, cerrar = proveedoresFalsos(t, `"OK"`, `"OK."`)
	v, txt := aplicarConsenso(context.Background(), d, autoriza, "drop the staging db", vaultDeConsenso(), []string{"backup"})
	if !v.Autoriza || !strings.Contains(txt, "2 agree, 0 object") || llamadas.Load() != 2 {
		t.Fatalf("de acuerdo: sigue autorizado: %v %q %d", v.Autoriza, txt, llamadas.Load())
	}
	cerrar()

	// Uno objeta: pasa a la persona, con la razón.
	_, cerrar = proveedoresFalsos(t, `"OK"`, `"OBJECT: QA is using staging today"`)
	v, txt = aplicarConsenso(context.Background(), d, autoriza, "drop the staging db", vaultDeConsenso(), []string{"backup"})
	if v.Autoriza || !strings.Contains(v.Porque, "QA is using staging today") || !strings.Contains(txt, "1 object") {
		t.Fatalf("una objeción frena: %+v %q", v, txt)
	}
	cerrar()

	// Uno contesta cualquier cosa: se abstiene, no frena.
	_, cerrar = proveedoresFalsos(t, `"OK"`, `"Well, it depends."`)
	if v, txt := aplicarConsenso(context.Background(), d, autoriza, "drop the staging db", vaultDeConsenso(), nil); !v.Autoriza || !strings.Contains(txt, "1 abstained") {
		t.Fatalf("una respuesta rara es abstenerse: %v %q", v.Autoriza, txt)
	}
	cerrar()

	// Lo que COGO no autorizaba no se consulta: el consenso no puede subir.
	llamadas, cerrar = proveedoresFalsos(t, `"OK"`, `"OK"`)
	no := autoriza
	no.Autoriza = false
	if v, _ := aplicarConsenso(context.Background(), d, no, "drop the staging db", vaultDeConsenso(), nil); v.Autoriza || llamadas.Load() != 0 {
		t.Fatal("lo no autorizado sigue no autorizado, sin gastar")
	}
	// Ni lo que no es irreversible.
	rev := autoriza
	rev.Clase = string(accion.Reversible)
	if _, txt := aplicarConsenso(context.Background(), d, rev, "edit a file", vaultDeConsenso(), nil); txt != "" || llamadas.Load() != 0 {
		t.Fatal("solo lo irreversible")
	}
	// Con un secreto en el texto, no sale a ningún modelo.
	if v, txt := aplicarConsenso(context.Background(), d, autoriza, "run deploy with AKIAIOSFODNN7EXAMPLE as key", vaultDeConsenso(), nil); !v.Autoriza || !strings.Contains(txt, "secret") || llamadas.Load() != 0 {
		t.Fatalf("con un secreto no se consulta: %q %d", txt, llamadas.Load())
	}
	cerrar()

	// Lo que costó la segunda opinión queda medido a nombre de COGO.
	regs := gateway.AbrirAlmacen(d.dir)
	var n int
	for _, r := range regs.Leer(autorizaDesde()) {
		if r.Quien == "cogo:consenso" {
			n++
		}
	}
	if n != 6 {
		t.Fatalf("las seis consultas quedan en Gasto: %d", n)
	}
}

func autorizaDesde() time.Time { return time.Now().Add(-time.Hour) }
