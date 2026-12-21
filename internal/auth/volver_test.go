package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestRutaDeVuelta(t *testing.T) {
	buenas := []string{"/o/ana/", "/o/ana", "/o/ab-12/?x=1", "/edificio", "/edificio/", "/edificio/api/x"}
	for _, s := range buenas {
		if got, ok := RutaDeVuelta(s); !ok || got != s {
			t.Errorf("%q tendría que valer: %q %v", s, got, ok)
		}
	}
	malas := []string{"", "//evil.example", "//o/ana/", "https://evil.example/o/ana/", "/", "/x", "/o/", "/o/A/", "/o//evil",
		"/o/ana/\\evil", "/o/ana/\nSet-Cookie: x", "/o/ana/#encargos", "/edificiox", "o/ana/", "/o/ana/ x", "/\\evil.example"}
	for _, s := range malas {
		if got, ok := RutaDeVuelta(s); ok {
			t.Errorf("%q no tendría que valer, dio %q", s, got)
		}
	}
}

func TestBaseDeOficina(t *testing.T) {
	for _, s := range []string{"/o/ana", "/o/ab-12"} {
		if !BaseDeOficina(s) {
			t.Errorf("%q tendría que valer", s)
		}
	}
	for _, s := range []string{"", "/", "//evil.example", "/x", "/o/ana/", "/o/ana/x", "/o/A", "/o/a", "https://x/o/ana"} {
		if BaseDeOficina(s) {
			t.Errorf("%q no tendría que valer", s)
		}
	}
}

func authConLogin() *Auth {
	a := federated()
	a.oauth2 = oauth2.Config{ClientID: "c", RedirectURL: "https://x/auth/callback",
		Endpoint: oauth2.Endpoint{AuthURL: "https://lockatus.example/authorize"}}
	return a
}

func TestLoginVuelveAlLugarPedido(t *testing.T) {
	a := authConLogin()
	w := httptest.NewRecorder()
	a.handleLogin(w, httptest.NewRequest(http.MethodGet, "/auth/login?volver="+url.QueryEscape("/o/ana/?a=1"), nil))
	u, _ := url.Parse(w.Header().Get("Location"))
	state := u.Query().Get("state")
	if state == "" {
		t.Fatalf("sin state: %q", w.Header().Get("Location"))
	}
	if got := a.flows[state].volver; got != "/o/ana/?a=1" {
		t.Errorf("no guardó a dónde volver: %q", got)
	}
	// Una vuelta peligrosa no se guarda.
	w = httptest.NewRecorder()
	a.handleLogin(w, httptest.NewRequest(http.MethodGet, "/auth/login?volver="+url.QueryEscape("//evil.example"), nil))
	u, _ = url.Parse(w.Header().Get("Location"))
	if got := a.flows[u.Query().Get("state")].volver; got != "" {
		t.Errorf("guardó una vuelta peligrosa: %q", got)
	}
}

func TestIniciarVuelveONoALaRaiz(t *testing.T) {
	a := federated()
	w := httptest.NewRecorder()
	a.iniciarA(w, httptest.NewRequest(http.MethodGet, "/auth/callback", nil), claims{Email: "ana@x"}, "/o/ana/")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/o/ana/" {
		t.Errorf("tendría que volver a /o/ana/: %d %q", w.Code, w.Header().Get("Location"))
	}
	w = httptest.NewRecorder()
	a.iniciarA(w, httptest.NewRequest(http.MethodGet, "/auth/callback", nil), claims{Email: "ana@x"}, "//evil.example")
	if w.Header().Get("Location") != "/" {
		t.Errorf("una vuelta peligrosa tiene que caer en /: %q", w.Header().Get("Location"))
	}
	_ = time.Second
}
