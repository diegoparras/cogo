package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// edificioDePrueba arma dos carpetas hermanas: oficina/ y otra/ (con SECRETO).
func edificioDePrueba(t *testing.T) (base, oficina, otra string) {
	t.Helper()
	base = t.TempDir()
	oficina = filepath.Join(base, "oficina")
	otra = filepath.Join(base, "otra")
	for _, d := range []string{oficina, otra} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(oficina, "a.md"), []byte("propio\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otra, "b.md"), []byte("linea 1\nSECRETO\nlinea 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetEncierro(nil) })
	return
}

func TestEncierroEnDejaLoDeAdentro(t *testing.T) {
	_, oficina, _ := edificioDePrueba(t)
	if !EncierroEn(oficina)(filepath.Join(oficina, "a.md")) {
		t.Fatal("un archivo de la oficina debería pasar")
	}
	if !EncierroEn(oficina)(filepath.Join(oficina, "nuevo", "todavia-no-existe.md")) {
		t.Fatal("un archivo inexistente dentro de la oficina debería pasar")
	}
}

func TestEncierroEnCortaLoDeAfuera(t *testing.T) {
	base, oficina, otra := edificioDePrueba(t)
	f := EncierroEn(oficina)
	if f(filepath.Join(otra, "b.md")) {
		t.Fatal("otra/b.md no debería pasar")
	}
	if f(oficina + "/../otra/b.md") {
		t.Fatal("oficina/../otra/b.md no debería pasar")
	}
	if f(base) {
		t.Fatal("la carpeta madre no debería pasar")
	}
}

func TestEncierroSigueEnlaces(t *testing.T) {
	_, oficina, otra := edificioDePrueba(t)
	link := filepath.Join(oficina, "link")
	if err := os.Symlink(otra, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("no se puede crear el enlace en Windows:", err)
		}
		t.Fatal(err)
	}
	f := EncierroEn(oficina)
	if f(filepath.Join(link, "b.md")) {
		t.Fatal("un enlace que apunta afuera debería tratarse como afuera")
	}
	if f(filepath.Join(link, "no-existe.md")) {
		t.Fatal("un archivo inexistente tras un enlace de afuera también es afuera")
	}
}

func TestEncierroFueraVedaYPerdona(t *testing.T) {
	base, _, _ := edificioDePrueba(t)
	edificio := filepath.Join(base, "edificio")
	x := filepath.Join(edificio, "oficinas", "x")
	y := filepath.Join(edificio, "oficinas", "y")
	for _, d := range []string{x, y} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := EncierroFuera(edificio, x)
	if f(filepath.Join(y, "a.md")) {
		t.Fatal("dentro de otra oficina debería vedarse")
	}
	if !f(filepath.Join(x, "a.md")) {
		t.Fatal("dentro de la oficina propia debería perdonarse")
	}
	if !f(filepath.Join(base, "z", "a.md")) {
		t.Fatal("fuera del edificio debería pasar")
	}
}

func TestResolveRefPathEncerrado(t *testing.T) {
	_, oficina, otra := edificioDePrueba(t)
	SetEncierro(EncierroEn(oficina))

	for _, ref := range []string{
		filepath.Join(otra, "b.md") + ":1-3",
		"file://" + filepath.ToSlash(filepath.Join(otra, "b.md")),
	} {
		if st, p := resolveRefPath(ref, ""); st != EvBroken || p != "" {
			t.Errorf("%q: quería broken y camino vacío, dio %q %q", ref, st, p)
		}
	}
	if st, p := resolveRefPath("../otra/b.md", oficina); st != EvBroken || p != "" {
		t.Errorf("relativo que se escapa: quería broken y camino vacío, dio %q %q", st, p)
	}
	if st, p := resolveRefPath("a.md", oficina); st != EvResolved || p == "" {
		t.Errorf("archivo propio: quería resolved con camino, dio %q %q", st, p)
	}
}

func TestNotaQueCitaOtraOficinaNoCopiaTexto(t *testing.T) {
	_, oficina, otra := edificioDePrueba(t)
	b := filepath.Join(otra, "b.md")
	ref := b + ":2"
	n := &Note{
		ID: "n", Type: "bug", LastVerified: MustDate("2026-07-04"),
		// La línea base es la del archivo de la otra oficina, como si alguien la
		// hubiera sellado antes del encierro: así se prueba el camino que
		// copiaría texto (anclar) si el encierro no cortara antes.
		Evidence: []Evidence{{Kind: "file_read", Ref: ref, Hash: fileHash(b)}},
		Check:    Check{Test: "read it", Status: "passed"},
		Body:     "## Claim\nlo dice la otra oficina",
	}
	vault := map[string]*Note{"n": n}
	SetEncierro(EncierroEn(oficina))

	ResolveEvidence(vault, SingleRoot(oficina))
	StampEvidenceHashes(n, SingleRoot(oficina))
	_ = EvaluateVault(vault, nil, MustDate("2026-07-05"))

	e := n.Evidence[0]
	if e.Status != EvBroken {
		t.Errorf("la evidencia debería quedar broken, quedó %q", e.Status)
	}
	if e.Anchor != "" || e.AnchorAt != "" {
		t.Errorf("el ancla no debería copiar nada de la otra oficina: %q", e.Anchor)
	}
	if e.Detail != "" {
		t.Errorf("el detalle no debería traer texto ajeno: %q", e.Detail)
	}
}

func TestSeSuperponen(t *testing.T) {
	base, oficina, otra := edificioDePrueba(t)
	adentro := filepath.Join(oficina, "sub", "mas") // no existe todavía
	casos := []struct {
		a, b   string
		quiero bool
	}{
		{oficina, oficina, true},
		{oficina, filepath.Join(oficina, "."), true},
		{oficina, adentro, true},
		{adentro, oficina, true},
		{base, oficina, true},
		{oficina, otra, false},
		{oficina, oficina + "-otra", false}, // mismo prefijo de texto, carpetas distintas
	}
	for _, c := range casos {
		if got := SeSuperponen(c.a, c.b); got != c.quiero {
			t.Errorf("SeSuperponen(%q, %q) = %v, quería %v", c.a, c.b, got, c.quiero)
		}
	}
	if SeSuperponen("", oficina) || SeSuperponen(oficina, "") {
		t.Error("una ruta vacía no se superpone con nada")
	}
}

func TestSeSuperponenSigueEnlaces(t *testing.T) {
	base, oficina, otra := edificioDePrueba(t)
	enlace := filepath.Join(base, "enlace")
	if err := os.Symlink(oficina, enlace); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("no se puede crear el enlace en Windows:", err)
		}
		t.Fatal(err)
	}
	if !SeSuperponen(enlace, oficina) || !SeSuperponen(filepath.Join(enlace, "x"), oficina) {
		t.Error("un enlace a la carpeta es la misma carpeta")
	}
	if SeSuperponen(enlace, otra) {
		t.Error("el enlace apunta a la oficina, no a la otra")
	}
}
