package hall

import (
	"os"
	"strings"
	"testing"
)

// El hall arma la pantalla con textContent y nodos: nada de HTML armado a mano con lo que escribe la gente, y
// nada de los avisos del navegador (los modales son propios).
func TestHallSinInnerHTML(t *testing.T) {
	b, err := os.ReadFile("hall.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, prohibido := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "confirm(", "alert(", "prompt(", "eval("} {
		if strings.Contains(js, prohibido) {
			t.Errorf("hall.js no puede usar %s", prohibido)
		}
	}
}

// La página sólo puede cargar lo propio (CSP: nada inline) y no puede traer cosas de afuera.
func TestHallSinInlineNiCDN(t *testing.T) {
	b, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	for _, malo := range []string{" style=", "onclick=", "http://", "https://", "<script>"} {
		if strings.Contains(html, malo) {
			t.Errorf("index.html no puede tener %q", malo)
		}
	}
	css, _ := os.ReadFile("hall.css")
	if strings.Contains(string(css), "@import") || strings.Contains(string(css), "http") {
		t.Error("hall.css no puede importar nada de afuera")
	}
}
