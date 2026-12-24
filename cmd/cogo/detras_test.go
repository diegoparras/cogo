package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/core"
)

const secretoDetras = "secreto-de-prueba"

// handlerDetras arma el handler como cmdServe, detrás de la portería.
func handlerDetras(t *testing.T, dir string, op opcionesServe) http.Handler {
	t.Helper()
	op.Porteria, op.Secreto = true, secretoDetras
	t.Cleanup(func() { core.SetEncierro(nil) })
	h, _, err := armarHandler(dir, "127.0.0.1:0", newMCPServerCon(dir, opcionesMCP{}), op)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func pedirDetras(h http.Handler, method, path, body string, titular bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(auth.HdrSecreto, secretoDetras)
	req.Header.Set(auth.HdrQuien, "user:ana@x")
	if titular {
		req.Header.Set(auth.HdrTitular, "1")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDetrasMiembroNoBorra(t *testing.T) {
	h := handlerDetras(t, t.TempDir(), opcionesServe{})
	for _, path := range []string{"/api/delete?id=x", "/api/mandate"} {
		if c := pedirDetras(h, "POST", path, "{}", false).Code; c != http.StatusForbidden {
			t.Errorf("miembro en %s: esperaba 403, dio %d", path, c)
		}
		if c := pedirDetras(h, "POST", path, "{}", true).Code; c == http.StatusForbidden || c == http.StatusUnauthorized {
			t.Errorf("titular en %s: no debería frenarse, dio %d", path, c)
		}
	}
}

func TestDetrasSinPanelDeLlaves(t *testing.T) {
	h := handlerDetras(t, t.TempDir(), opcionesServe{})
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if c := pedirDetras(h, m, "/api/tokens", "{}", true).Code; c != http.StatusNotFound {
			t.Errorf("%s /api/tokens: esperaba 404, dio %d", m, c)
		}
	}
}

func TestDetrasRaizDeEvidenciaAfuera(t *testing.T) {
	dir, afuera := t.TempDir(), t.TempDir()
	h := handlerDetras(t, dir, opcionesServe{Confinar: true})
	if c := pedirDetras(h, "POST", "/api/evidence-roots", `{"default":"`+jsonPath(afuera)+`"}`, true).Code; c != http.StatusBadRequest {
		t.Errorf("raíz afuera: esperaba 400, dio %d", c)
	}
	if c := pedirDetras(h, "POST", "/api/evidence-roots", `{"projects":{"p":"`+jsonPath(afuera)+`"}}`, true).Code; c != http.StatusBadRequest {
		t.Errorf("raíz de proyecto afuera: esperaba 400, dio %d", c)
	}
	if c := pedirDetras(h, "POST", "/api/evidence-roots", `{"default":"`+jsonPath(dir)+`"}`, true).Code; c != http.StatusOK {
		t.Errorf("raíz adentro: esperaba 200, dio %d", c)
	}
}

func jsonPath(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }

func TestDetrasSoloLoopback(t *testing.T) {
	if err := checkLoopbackDetras(":8080"); err == nil {
		t.Error(":8080 tiene que dar error")
	}
	if err := checkLoopbackDetras("0.0.0.0:8080"); err == nil {
		t.Error("0.0.0.0 tiene que dar error")
	}
	if err := checkLoopbackDetras("127.0.0.1:0"); err != nil {
		t.Errorf("127.0.0.1:0: %v", err)
	}
	// Y el armado lo hace cumplir.
	dir := t.TempDir()
	_, _, err := armarHandler(dir, ":8080", newMCPServerCon(dir, opcionesMCP{}), opcionesServe{Porteria: true, Secreto: secretoDetras})
	if err == nil {
		t.Error("armarHandler con :8080 detrás de la portería tiene que fallar")
	}
}

func TestDetrasSinSecretoNoArranca(t *testing.T) {
	err := opcionesServe{Porteria: true}.validar("127.0.0.1:0")
	if err == nil || !strings.Contains(err.Error(), "COGO_PORTERIA_SECRETO") {
		t.Errorf("tiene que explicar la variable, dio %v", err)
	}
}

func TestDetrasVedar(t *testing.T) {
	dir, vedada := t.TempDir(), t.TempDir()
	h := handlerDetras(t, dir, opcionesServe{Vedar: vedada})
	if c := pedirDetras(h, "POST", "/api/evidence-roots", `{"default":"`+jsonPath(vedada)+`"}`, true).Code; c != http.StatusBadRequest {
		t.Errorf("raíz en lo vedado: esperaba 400, dio %d", c)
	}
}

func TestDetrasSinSecreto401(t *testing.T) {
	h := handlerDetras(t, t.TempDir(), opcionesServe{})
	req := httptest.NewRequest("GET", "/api/notes", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("esperaba 401, dio %d", rec.Code)
	}
}

// Sin la opción, el serve suelto se comporta como siempre.
func TestServeSueltoIgual(t *testing.T) {
	t.Setenv("COGO_MCP_TOKEN", "")
	t.Setenv("AUTH_MODE", "")
	dir := t.TempDir()
	h, authn, err := armarHandler(dir, "127.0.0.1:0", newMCPServerCon(dir, opcionesMCP{}), opcionesServe{})
	if err != nil {
		t.Fatal(err)
	}
	if authn.Enabled() {
		t.Fatal("sin token ni OIDC, la auth está apagada")
	}
	req := httptest.NewRequest("POST", "/api/delete?id=nada", nil)
	req = req.WithContext(auth.ConIdentidad(req.Context(), "user:ana@x", false))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound { // llega al handler: la nota no existe
		t.Errorf("/api/delete de una persona: esperaba 404 (llega al handler), dio %d", rec.Code)
	}
	// El panel de llaves sigue ahí.
	req = httptest.NewRequest("GET", "/api/tokens", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("/api/tokens suelto: esperaba 200, dio %d", rec.Code)
	}
	// Y --confinar sin portería es un error.
	if err := (opcionesServe{Confinar: true}).validar(""); err == nil {
		t.Error("--confinar sin --detras-de-porteria tiene que dar error")
	}
}

// La purga es irreversible: de titulares. Restaurar queda abierto a los miembros.
func TestDetrasPurgaEsDeTitulares(t *testing.T) {
	h := handlerDetras(t, t.TempDir(), opcionesServe{})
	if c := pedirDetras(h, "POST", "/api/trash?action=purge&id=x", "", false).Code; c != http.StatusForbidden {
		t.Errorf("miembro purgando: esperaba 403, dio %d", c)
	}
	if c := pedirDetras(h, "POST", "/api/trash?action=purge&id=x", "", true).Code; c == http.StatusForbidden || c == http.StatusUnauthorized {
		t.Errorf("titular purgando: no debería frenarse, dio %d", c)
	}
	if c := pedirDetras(h, "POST", "/api/trash?action=restore&id=x", "", false).Code; c == http.StatusForbidden {
		t.Errorf("miembro restaurando: no debería dar 403")
	}
}
