package huella

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFuentes(t *testing.T) {
	dir := t.TempDir()
	if m, err := Fuentes(dir); err != nil || len(m) != 0 {
		t.Fatalf("vacío: %v %v", m, err)
	}
	a := Fuente{Direccion: "https://memoria.ejemplo.test/huellas", Token: "tk-a"}
	for llave, f := range map[string]Fuente{"a": a, "b": {Direccion: "https://otra.ejemplo.test", Token: "tk-b"}} {
		if err := PonerFuente(dir, llave, f); err != nil {
			t.Fatal(err)
		}
	}
	if m, err := Fuentes(dir); err != nil || len(m) != 2 || m["a"] != a {
		t.Fatalf("leídas %v %v", m, err)
	}
	st, err := os.Stat(filepath.Join(dir, ".cogo", "huellas-fuentes.json"))
	if err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("permisos %v %v", st.Mode(), err)
	}
	if err := SacarFuente(dir, "a"); err != nil {
		t.Fatal(err)
	}
	if m, _ := Fuentes(dir); len(m) != 1 || m["b"].Token != "tk-b" {
		t.Fatalf("quedaron %v", m)
	}
}

func TestFuenteConDireccionMala(t *testing.T) {
	dir := t.TempDir()
	malas := []string{
		"", "memoria.ejemplo.test", "http://memoria.ejemplo.test", "ftp://memoria.ejemplo.test", "https://",
		"https://usuario:clave@memoria.ejemplo.test", "https://memoria.ejemplo.test/?k=secreto",
		"https://memoria.ejemplo.test/?", "https://memoria.ejemplo.test/#a", "https://memoria.ejemplo.test/%zz",
	}
	for _, d := range malas {
		err := PonerFuente(dir, "a", Fuente{Direccion: d, Token: "tk-secreto"})
		if err == nil {
			t.Errorf("%q: pasó", d)
		} else if d != "" && strings.Contains(err.Error(), "ejemplo") || strings.Contains(err.Error(), "secreto") {
			t.Errorf("el error repite lo que llegó: %v", err)
		}
	}
	for _, tk := range []string{"", "con espacio", "con\nrenglón"} {
		if PonerFuente(dir, "a", Fuente{Direccion: "https://memoria.ejemplo.test", Token: tk}) == nil {
			t.Errorf("token %q: pasó", tk)
		}
	}
	t.Setenv("COGO_HUELLAS_LOCAL", "1")
	if err := PonerFuente(dir, "a", Fuente{Direccion: "http://127.0.0.1:9/h", Token: "tk"}); err != nil {
		t.Errorf("http local en pruebas: %v", err)
	}
}

func TestFuentesRotasNoSePisan(t *testing.T) {
	dir := t.TempDir()
	ruta := filepath.Join(dir, ".cogo", "huellas-fuentes.json")
	os.MkdirAll(filepath.Dir(ruta), 0o755)
	os.WriteFile(ruta, []byte("{"), 0o600)
	if PonerFuente(dir, "a", Fuente{Direccion: "https://memoria.ejemplo.test", Token: "tk"}) == nil {
		t.Fatal("pisó un archivo que no entendió")
	}
}
