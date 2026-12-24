package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/auth"
)

func pedirIndex(t *testing.T, base string) string {
	t.Helper()
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	req := httptest.NewRequest("GET", "/", nil)
	if base != "" {
		req.Header.Set(auth.HdrBase, base)
		// Con el encabezado de la portería, el pedido llegó por la portería (el Gate lo estampa).
		req = req.WithContext(auth.ConPorteria(req.Context(), "diego@x.com", false, true, "", false))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET / = %d", rec.Code)
	}
	return rec.Body.String()
}

func TestIndexConBase(t *testing.T) {
	if h := pedirIndex(t, "/o/casa"); !strings.Contains(h, `<base href="/o/casa/">`) {
		t.Errorf("falta la base de la oficina:\n%s", h[:300])
	}
}

func TestIndexSinBase(t *testing.T) {
	if h := pedirIndex(t, ""); !strings.Contains(h, `<base href="/">`) {
		t.Error("sin encabezado debería quedar <base href=\"/\">")
	}
}

// Un `cogo serve` suelto no está detrás de ninguna portería: ahí X-Cogo-Base lo escribe cualquiera, y no se le cree.
func TestIndexIgnoraLaBaseSinPorteria(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set(auth.HdrBase, "/o/casa")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if h := rec.Body.String(); !strings.Contains(h, `<base href="/">`) || strings.Contains(h, `href="/o/`) {
		t.Error("sin portería el encabezado X-Cogo-Base no vale")
	}
}

func TestIndexBaseInvalida(t *testing.T) {
	for _, malo := range []string{"/o/../x", "/o/Casa", `/o/a"><x`, "/x/casa", "/o/casa/", "/o/-a"} {
		h := pedirIndex(t, malo)
		if !strings.Contains(h, `<base href="/">`) || strings.Contains(h, `href="/o/`) {
			t.Errorf("base %q debería caer a /", malo)
		}
	}
}

func TestIndexConBaseCambiaElETag(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	et := func(base string) string {
		req := httptest.NewRequest("GET", "/", nil)
		if base != "" {
			req.Header.Set(auth.HdrBase, base)
			req = req.WithContext(auth.ConPorteria(req.Context(), "diego@x.com", false, true, "", false))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Header().Get("ETag")
	}
	if et("") == et("/o/casa") {
		t.Error("el ETag no puede ser el mismo con otra base")
	}
}

func TestAppJsSinApiAbsoluta(t *testing.T) {
	b, err := assetsFS.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, malo := range []string{`"/api/`, "`/api/"} {
		if strings.Contains(js, malo) {
			t.Errorf("app.js tiene %s: bajo /o/<id>/ iría a la raíz del edificio", malo)
		}
	}
}

// Los recursos del visor no pueden pedirse a la raíz: bajo /o/<id>/ irían a la
// portería. Las url() de un CSS se resuelven contra el CSS, no contra <base>.
func TestAssetsSinVendorAbsoluto(t *testing.T) {
	for _, f := range []string{"assets/fonts.css", "assets/index.html", "assets/app.css", "assets/escriba-ui.css"} {
		b, err := assetsFS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "/vendor/") && (strings.Contains(string(b), `"/vendor/`) || strings.Contains(string(b), `'/vendor/`) || strings.Contains(string(b), "(/vendor/")) {
			t.Errorf("%s pide /vendor/ absoluto", f)
		}
	}
}

// La oficina se reconoce por la base del documento, no por me.mode: /auth/me lo
// contesta la portería y nunca trae mode "porteria".
func TestOficinaSeReconocePorLaBase(t *testing.T) {
	b, _ := assetsFS.ReadFile("assets/app.js")
	js := string(b)
	if !strings.Contains(js, "document.baseURI") {
		t.Error("app.js debe reconocer la oficina por document.baseURI")
	}
	if strings.Contains(js, `me.mode === "porteria"`) {
		t.Error("me.mode no sirve: /auth/me lo contesta la portería")
	}
}
