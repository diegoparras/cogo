package web

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/auth"
)

func pedirIndexCSP(t *testing.T, porteria bool) string {
	t.Helper()
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	req := httptest.NewRequest("GET", "/", nil)
	if porteria {
		req.Header.Set(auth.HdrBase, "/o/casa")
		req = req.WithContext(auth.ConPorteria(req.Context(), "diego@x.com", false, true, "", false))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Header().Get("Content-Security-Policy")
}

// El hash de cada <script> en línea del index.html embebido tiene que estar en la política: si alguien cambia
// ese script, el hash cambia con él; si la política no lo acompañara, el visor dejaría de andar sin avisar.
func TestVisorCSPLlevaElHashDelScriptDelTema(t *testing.T) {
	b, err := assetsFS.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(html, -1)
	if len(scripts) != 1 {
		t.Fatalf("el visor tiene que tener un solo <script> en línea (el del tema), hay %d: si agregás otro, revisá la CSP", len(scripts))
	}
	suma := sha256.Sum256([]byte(scripts[0][1]))
	hash := "'sha256-" + base64.StdEncoding.EncodeToString(suma[:]) + "'"
	for _, porteria := range []bool{false, true} {
		csp := pedirIndexCSP(t, porteria)
		for _, quiero := range []string{
			"default-src 'self'", "script-src 'self' " + hash, "style-src 'self' 'unsafe-inline'",
			"img-src 'self' data: blob:", "connect-src 'self'", "base-uri 'self'", "frame-ancestors 'none'",
		} {
			if !strings.Contains(csp, quiero) {
				t.Errorf("porteria=%v: a la CSP le falta %q: %s", porteria, quiero, csp)
			}
		}
		if strings.Contains(csp, "script-src 'self' 'unsafe-inline'") || strings.Contains(csp, "unsafe-eval") {
			t.Errorf("la CSP no puede dejar scripts en línea sin hash ni eval: %s", csp)
		}
	}
}

func TestVisorCSPSoloEnElHTML(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/app.js", nil))
	if rec.Header().Get("Content-Security-Policy") != "" {
		t.Error("la política va en el documento, no en cada asset")
	}
}

// Lo que la CSP rompería si existiera: manejadores en línea, eval, new Function, javascript: y recursos de otro
// origen. Si esta prueba falla, o se arregla el visor o se toca la política a propósito.
func TestVisorCompatibleConLaCSP(t *testing.T) {
	for _, f := range []string{"assets/index.html", "assets/app.js", "assets/graph.js"} {
		b, err := assetsFS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, malo := range []*regexp.Regexp{
			regexp.MustCompile(`(?i)<[a-z][^>]*\s+on[a-z]+\s*=`),                                                   // <x onclick=…>, también en HTML armado desde JS
			regexp.MustCompile(`(?i)\\?["']\s*on(click|load|error|change|input|submit|mouse[a-z]+|key[a-z]+)\s*=`), // atributo escrito dentro de una cadena
			regexp.MustCompile(`\beval\s*\(`),
			regexp.MustCompile(`new\s+Function\s*\(`),
			regexp.MustCompile(`(?i)javascript:`),
			regexp.MustCompile(`setTimeout\s*\(\s*["'` + "`" + `]`),
			regexp.MustCompile(`setInterval\s*\(\s*["'` + "`" + `]`),
		} {
			if m := malo.FindString(src); m != "" {
				t.Errorf("%s: %q no anda con la CSP del visor", f, m)
			}
		}
	}
	for _, f := range []string{"assets/index.html", "assets/app.css", "assets/escriba-ui.css", "assets/fonts.css"} {
		b, _ := assetsFS.ReadFile(f)
		for _, m := range regexp.MustCompile(`(?:src|href)=["']https?://|url\(\s*["']?https?://|@import\s+(?:url\()?["']?https?://`).FindAllString(string(b), -1) {
			t.Errorf("%s pide un recurso de otro origen (%q): la CSP lo bloquea", f, m)
		}
	}
}
