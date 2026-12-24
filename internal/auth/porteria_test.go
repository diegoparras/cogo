package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const secretoDePrueba = "secreto-de-la-porteria"

// quienVe corre el Gate y devuelve el código y lo que la oficina ve del que llama.
func quienVe(t *testing.T, a *Auth, path string, hdr map[string]string) (int, string, bool, bool) {
	t.Helper()
	var caller string
	var ro, admin bool
	h := a.Gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, ro, admin = CallerCtx(r.Context()), ReadOnlyGranted(r), EsAdmin(r)
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest("GET", path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, caller, ro, admin
}

func TestPorteriaSinSecreto401(t *testing.T) {
	a := DetrasDePorteria(secretoDePrueba)
	for _, path := range []string{"/mcp", "/api/notes", "/", "/app.js"} {
		if c, _, _, _ := quienVe(t, a, path, nil); c != http.StatusUnauthorized {
			t.Errorf("%s sin secreto: esperaba 401, dio %d", path, c)
		}
		if c, _, _, _ := quienVe(t, a, path, map[string]string{HdrSecreto: "malo", HdrQuien: "token:x"}); c != http.StatusUnauthorized {
			t.Errorf("%s con secreto malo: esperaba 401, dio %d", path, c)
		}
	}
	if c, _, _, _ := quienVe(t, a, "/healthz", nil); c != http.StatusNoContent {
		t.Errorf("/healthz tiene que quedar abierto, dio %d", c)
	}
}

func TestPorteriaEstampa(t *testing.T) {
	a := DetrasDePorteria(secretoDePrueba)
	if !a.Enabled() || a.Mode() != "porteria" {
		t.Fatalf("enabled=%v mode=%q", a.Enabled(), a.Mode())
	}
	c, caller, ro, admin := quienVe(t, a, "/mcp", map[string]string{
		HdrSecreto: secretoDePrueba, HdrQuien: "token:sec", HdrSoloLectura: "1"})
	if c != http.StatusNoContent || caller != "token:sec" || !ro || admin {
		t.Errorf("code=%d caller=%q ro=%v admin=%v", c, caller, ro, admin)
	}
	_, caller, ro, admin = quienVe(t, a, "/api/notes", map[string]string{
		HdrSecreto: secretoDePrueba, HdrQuien: "user:ana@x", HdrTitular: "1"})
	if caller != "user:ana@x" || ro || !admin {
		t.Errorf("caller=%q ro=%v admin=%v", caller, ro, admin)
	}
}

func TestEsAdminPorteria(t *testing.T) {
	casos := []struct {
		quien   string
		titular bool
		want    bool
	}{
		{"user:x", true, true},
		{"user:x", false, false},
		{"", false, false},     // sin portería sería admin; con ella, no
		{"root", false, false}, // ídem
		{"token:t", true, true},
	}
	for _, c := range casos {
		req := httptest.NewRequest("GET", "/api/audit", nil)
		req = req.WithContext(ConPorteria(req.Context(), c.quien, false, c.titular, "", false))
		if got := EsAdmin(req); got != c.want {
			t.Errorf("%q titular=%v: esperaba %v, dio %v", c.quien, c.titular, c.want, got)
		}
	}
	// Sin portería, igual que siempre.
	req := httptest.NewRequest("GET", "/api/audit", nil)
	req = req.WithContext(ConIdentidad(req.Context(), "user:x", false))
	if !EsAdmin(req) {
		t.Error("sin portería, una sesión de persona sigue siendo admin")
	}
}

func TestPorteriaAuthMe(t *testing.T) {
	a := DetrasDePorteria(secretoDePrueba)
	mux := http.NewServeMux()
	a.RegisterRoutes(mux)
	h := a.Gate(mux)
	req := httptest.NewRequest("GET", "/auth/me", nil)
	req.Header.Set(HdrSecreto, secretoDePrueba)
	req.Header.Set(HdrQuien, "user:ana@x")
	req.Header.Set(HdrTitular, "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	want := `{"authenticated":true,"caller":"user:ana@x","enabled":true,"mode":"porteria","titular":true}`
	if got := rec.Body.String(); got != want+"\n" {
		t.Errorf("auth/me: %s", got)
	}
	// Las rutas de login no existen.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/auth/login", nil)
	req.Header.Set(HdrSecreto, secretoDePrueba)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("/auth/login: esperaba 404, dio %d", rec.Code)
	}
}

func TestPorteriaEstampaRolYAfuera(t *testing.T) {
	a := DetrasDePorteria(secretoDePrueba)
	ver := func(hdr map[string]string) (int, string, bool, bool) {
		llamado := false
		var rol string
		var af bool
		h := a.Gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			llamado = true
			rol, af = RolCtx(r.Context()), AfueraCtx(r.Context())
			w.WriteHeader(http.StatusNoContent)
		}))
		req := httptest.NewRequest("POST", "/mcp", nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rol, af, llamado
	}
	base := func(af string) map[string]string {
		return map[string]string{HdrSecreto: secretoDePrueba, HdrQuien: "token:x", HdrRol: "secretaria", HdrAfuera: af}
	}
	if c, rol, af, _ := ver(base("1")); c != http.StatusNoContent || rol != "secretaria" || !af {
		t.Errorf("con secreto: code=%d rol=%q afuera=%v", c, rol, af)
	}
	for _, v := range []string{"true", "", "0"} {
		if _, _, af, _ := ver(base(v)); af {
			t.Errorf("X-Cogo-Afuera=%q no es de afuera", v)
		}
	}
	mal := base("1")
	mal[HdrSecreto] = "malo"
	if c, _, _, llamado := ver(mal); c != http.StatusUnauthorized || llamado {
		t.Errorf("secreto malo: code=%d llamado=%v", c, llamado)
	}
}
