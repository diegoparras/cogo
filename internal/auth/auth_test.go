package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// federated builds an enabled Auth without going through OIDC discovery — enough
// to exercise the gate and the session cookie offline (no Lockatus needed).
func federated() *Auth {
	return &Auth{enabled: true, federated: true, secret: []byte("test-secret"), flows: map[string]flow{}}
}

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

func serve(a *Auth, req *http.Request) int {
	rec := httptest.NewRecorder()
	a.Gate(ok).ServeHTTP(rec, req)
	return rec.Code
}

func TestSessionCookieRoundTrip(t *testing.T) {
	a := federated()
	w := httptest.NewRecorder()
	a.setSession(w, session{Email: "x@y.com", Name: "X", Exp: time.Now().Add(time.Hour).UnixMilli()})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
	}
	s := a.session(req)
	if s == nil || s.Email != "x@y.com" {
		t.Fatalf("session did not round-trip: %+v", s)
	}

	// A tampered cookie must be rejected.
	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: cookieName, Value: "forged.signature"})
	if a.session(bad) != nil {
		t.Error("forged cookie accepted")
	}
}

func TestGate(t *testing.T) {
	// Standalone gates nothing.
	if code := serve(Disabled(), httptest.NewRequest(http.MethodGet, "/api/notes", nil)); code != http.StatusOK {
		t.Errorf("standalone should pass /api, got %d", code)
	}

	a := federated()
	// Federated + no session: /api and /mcp are blocked...
	if code := serve(a, httptest.NewRequest(http.MethodGet, "/api/notes", nil)); code != http.StatusUnauthorized {
		t.Errorf("federated unauth /api should 401, got %d", code)
	}
	if code := serve(a, httptest.NewRequest(http.MethodGet, "/mcp", nil)); code != http.StatusUnauthorized {
		t.Errorf("federated unauth /mcp should 401, got %d", code)
	}
	// ...but static assets and the login screen stay open.
	if code := serve(a, httptest.NewRequest(http.MethodGet, "/app.js", nil)); code != http.StatusOK {
		t.Errorf("static asset should stay open, got %d", code)
	}

	// Federated + valid session: /api passes.
	w := httptest.NewRecorder()
	a.setSession(w, session{Email: "x", Exp: time.Now().Add(time.Hour).UnixMilli()})
	req := httptest.NewRequest(http.MethodGet, "/api/notes", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
	}
	if code := serve(a, req); code != http.StatusOK {
		t.Errorf("authed /api should pass, got %d", code)
	}
}

func TestTokenGate(t *testing.T) {
	a := &Auth{enabled: true, token: "s3cret"}

	// No / wrong Bearer -> 401 on protected paths.
	if code := serve(a, httptest.NewRequest(http.MethodGet, "/mcp", nil)); code != http.StatusUnauthorized {
		t.Errorf("token mode, no bearer, /mcp should 401, got %d", code)
	}
	wrong := httptest.NewRequest(http.MethodGet, "/api/notes", nil)
	wrong.Header.Set("Authorization", "Bearer nope")
	if code := serve(a, wrong); code != http.StatusUnauthorized {
		t.Errorf("wrong bearer should 401, got %d", code)
	}

	// Correct Bearer -> passes.
	good := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	good.Header.Set("Authorization", "Bearer s3cret")
	if code := serve(a, good); code != http.StatusOK {
		t.Errorf("correct bearer should pass, got %d", code)
	}

	// Static assets stay open even in token mode.
	if code := serve(a, httptest.NewRequest(http.MethodGet, "/app.js", nil)); code != http.StatusOK {
		t.Errorf("static asset should stay open, got %d", code)
	}
}

func TestIssuedTokenVerifier(t *testing.T) {
	a := &Auth{enabled: true, token: "root"}
	a.SetVerifier(func(secret string) (string, bool, bool) {
		switch secret {
		case "rw-token":
			return "CI", false, true // full scope
		case "ro-token":
			return "reader", true, true // read-only
		}
		return "", false, false
	})

	rw := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	rw.Header.Set("Authorization", "Bearer rw-token")
	if caller, ro, ok := a.authorize(rw); !ok || ro || caller != "token:CI" {
		t.Errorf("rw-token should authorize full as token:CI: caller=%q ok=%v readonly=%v", caller, ok, ro)
	}

	roReq := httptest.NewRequest(http.MethodGet, "/api/notes", nil)
	roReq.Header.Set("Authorization", "Bearer ro-token")
	if _, ro, ok := a.authorize(roReq); !ok || !ro {
		t.Errorf("ro-token should authorize read-only: ok=%v readonly=%v", ok, ro)
	}

	root := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	root.Header.Set("Authorization", "Bearer root")
	if caller, _, ok := a.authorize(root); !ok || caller != "root" {
		t.Errorf("root token should authorize as root, got caller=%q ok=%v", caller, ok)
	}

	bad := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	bad.Header.Set("Authorization", "Bearer nope")
	if _, _, ok := a.authorize(bad); ok {
		t.Error("unknown token must not authorize")
	}
}

func TestSetPermitido(t *testing.T) {
	a := federated()
	lista := map[string]bool{"ana@x": true}
	a.SetPermitido(func(c string) bool { return lista[c] })

	// Al volver de Lockatus: un correo fuera de la lista no recibe sesión y se le dice por qué.
	w := httptest.NewRecorder()
	a.iniciar(w, httptest.NewRequest(http.MethodGet, "/auth/callback", nil), claims{Email: "intruso@x"})
	if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Fatalf("un correo no permitido no tiene que recibir sesión: %d, %d cookies", w.Code, len(w.Result().Cookies()))
	}
	if !strings.Contains(w.Body.String(), "Esta cuenta no tiene acceso a este edificio.") {
		t.Errorf("falta el motivo: %q", w.Body.String())
	}

	// Un correo de la lista entra.
	w = httptest.NewRecorder()
	a.iniciar(w, httptest.NewRequest(http.MethodGet, "/auth/callback", nil), claims{Email: "ana@x"})
	cookies := w.Result().Cookies()
	if w.Code != http.StatusFound || len(cookies) == 0 {
		t.Fatalf("un correo permitido tiene que entrar: %d", w.Code)
	}
	pedido := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/api/notes", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		return req
	}
	if code := serve(a, pedido()); code != http.StatusOK {
		t.Fatalf("la sesión de un permitido tiene que pasar, dio %d", code)
	}
	if c, ok := a.Sesion(pedido()); !ok || c != "ana@x" {
		t.Errorf("Sesion: %q %v", c, ok)
	}

	// En cada pedido: si el correo deja de estar permitido, la sesión ya no entra.
	delete(lista, "ana@x")
	if code := serve(a, pedido()); code != http.StatusUnauthorized {
		t.Errorf("sesión de un correo sacado: esperaba 401, dio %d", code)
	}
	if _, ok := a.Sesion(pedido()); ok {
		t.Error("Sesion tiene que ser falsa para un correo sacado")
	}
}

func TestSinSetPermitidoTodoIgual(t *testing.T) {
	a := federated()
	w := httptest.NewRecorder()
	a.iniciar(w, httptest.NewRequest(http.MethodGet, "/auth/callback", nil), claims{Email: "cualquiera@x"})
	if w.Code != http.StatusFound || len(w.Result().Cookies()) == 0 {
		t.Fatalf("sin filtro entra cualquiera: %d", w.Code)
	}
}
