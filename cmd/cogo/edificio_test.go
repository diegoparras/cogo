package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/diegoparras/cogo/internal/edificio"
)

func edificioParaMigrar(t *testing.T, admins ...string) *edificio.Edificio {
	t.Helper()
	ed, err := edificio.Abrir(edificio.Opciones{Dir: t.TempDir(), Admins: admins})
	if err != nil {
		t.Fatal(err)
	}
	return ed
}

func TestMigrarAlEdificioTomaElVaultYElPrimerAdmin(t *testing.T) {
	v := t.TempDir()
	t.Setenv("COGO_VAULT", v)
	t.Setenv("COGO_DUENO_DEL_VAULT", "")
	ed := edificioParaMigrar(t, "diego@x.com", "ana@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com", "ana@x.com"}); err != nil {
		t.Fatal(err)
	}
	o, ok := ed.Oficina("diego")
	if !ok || !o.DeLaRaiz || o.Carpeta != filepath.Clean(v) {
		t.Fatalf("oficina: %+v", o)
	}
}

func TestMigrarAlEdificioUsaElDuenoDelEntorno(t *testing.T) {
	t.Setenv("COGO_VAULT", t.TempDir())
	t.Setenv("COGO_DUENO_DEL_VAULT", "ana@x.com")
	ed := edificioParaMigrar(t, "diego@x.com", "ana@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com", "ana@x.com"}); err != nil {
		t.Fatal(err)
	}
	if o, ok := ed.Oficina("ana"); !ok || !o.DeLaRaiz {
		t.Fatalf("oficina de ana: %+v", o)
	}
}

func TestMigrarAlEdificioDuenoQueNoEsAdmin(t *testing.T) {
	t.Setenv("COGO_VAULT", t.TempDir())
	t.Setenv("COGO_DUENO_DEL_VAULT", "otro@x.com")
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err == nil {
		t.Fatal("tenía que fallar")
	}
}

func TestMigrarAlEdificioSinCarpetaNoHaceNada(t *testing.T) {
	t.Setenv("COGO_VAULT", filepath.Join(t.TempDir(), "no-existe"))
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
		t.Fatal(err)
	}
	if len(ed.Oficinas()) != 0 {
		t.Fatal("no debía migrar")
	}
}

func TestMigrarAlEdificioTokensRotosNoArranca(t *testing.T) {
	v := t.TempDir()
	if err := os.MkdirAll(filepath.Join(v, ".cogo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v, ".cogo", "tokens.json"), []byte("{roto"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COGO_VAULT", v)
	t.Setenv("COGO_DUENO_DEL_VAULT", "")
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err == nil {
		t.Fatal("con tokens.json roto no se puede seguir")
	}
	if len(ed.Oficinas()) != 0 {
		t.Fatal("quedó algo")
	}
}

func TestMigrarAlEdificioVaultQueNoEsCarpetaNoMigra(t *testing.T) {
	f := filepath.Join(t.TempDir(), "archivo")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COGO_VAULT", f)
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil || len(ed.Oficinas()) != 0 {
		t.Fatalf("err=%v oficinas=%d", err, len(ed.Oficinas()))
	}
}
