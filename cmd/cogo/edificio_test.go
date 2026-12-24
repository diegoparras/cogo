package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// vaultDeHoy arma la carpeta de un vault de COGO como el de hoy: con su .cogo/ adentro. Un tokens.json
// (opcional) se escribe tal cual.
func vaultDeHoy(t *testing.T, tokensJSON string) string {
	t.Helper()
	v := t.TempDir()
	if err := os.MkdirAll(filepath.Join(v, ".cogo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if tokensJSON != "" {
		if err := os.WriteFile(filepath.Join(v, ".cogo", "tokens.json"), []byte(tokensJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func TestMigrarAlEdificioTomaElVaultYElPrimerAdmin(t *testing.T) {
	v := vaultDeHoy(t, "")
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
	t.Setenv("COGO_VAULT", vaultDeHoy(t, ""))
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
	t.Setenv("COGO_VAULT", vaultDeHoy(t, ""))
	t.Setenv("COGO_DUENO_DEL_VAULT", "otro@x.com")
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err == nil {
		t.Fatal("tenía que fallar")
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

// Sin la marca, un vault que no existe no se pasa por alto: en Docker es el síntoma de un volumen que no se
// montó, y arrancar así dejaba la marca puesta y las llaves afuera para siempre.
func TestMigrarAlEdificioSinMarcaYVaultInexistenteNoArranca(t *testing.T) {
	t.Setenv("COGO_VAULT", filepath.Join(t.TempDir(), "no-existe"))
	ed := edificioParaMigrar(t, "diego@x.com")
	err := migrarAlEdificio(ed, []string{"diego@x.com"})
	if err == nil || !strings.Contains(err.Error(), "no existe") || !strings.Contains(err.Error(), "COGO_VAULT=ninguno") {
		t.Fatalf("tenía que explicar qué pasó y qué hacer: %v", err)
	}
	if ed.Migrado() || len(ed.Oficinas()) != 0 {
		t.Fatal("no debía dejar marca ni oficinas")
	}
}

// El /vault anónimo y vacío que Docker pone cuando no se monta el volumen real.
func TestMigrarAlEdificioSinMarcaYVaultSinCogoNoArranca(t *testing.T) {
	t.Setenv("COGO_VAULT", t.TempDir())
	ed := edificioParaMigrar(t, "diego@x.com")
	err := migrarAlEdificio(ed, []string{"diego@x.com"})
	if err == nil || !strings.Contains(err.Error(), ".cogo") || !strings.Contains(err.Error(), "COGO_VAULT=ninguno") {
		t.Fatalf("tenía que explicar qué pasó y qué hacer: %v", err)
	}
	if ed.Migrado() || len(ed.Oficinas()) != 0 {
		t.Fatal("no debía dejar marca ni oficinas")
	}
}

func TestMigrarAlEdificioVaultQueNoEsCarpetaNoArranca(t *testing.T) {
	f := filepath.Join(t.TempDir(), "archivo")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COGO_VAULT", f)
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err == nil || ed.Migrado() {
		t.Fatalf("err=%v migrado=%v", err, ed.Migrado())
	}
}

func TestMigrarAlEdificioNingunoArrancaYEscribeLaMarca(t *testing.T) {
	t.Setenv("COGO_VAULT", "ninguno")
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
		t.Fatal(err)
	}
	if !ed.Migrado() || len(ed.Oficinas()) != 0 {
		t.Fatalf("migrado=%v oficinas=%d", ed.Migrado(), len(ed.Oficinas()))
	}
}

// Un vault con .cogo/ pero sin tokens.json (nunca tuvo llaves) se migra, sin llaves.
func TestMigrarAlEdificioVaultSinTokensMigraSinLlaves(t *testing.T) {
	t.Setenv("COGO_VAULT", vaultDeHoy(t, ""))
	t.Setenv("COGO_DUENO_DEL_VAULT", "")
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
		t.Fatal(err)
	}
	if !ed.Migrado() || len(ed.LlavesDe("diego")) != 0 {
		t.Fatalf("migrado=%v llaves=%d", ed.Migrado(), len(ed.LlavesDe("diego")))
	}
}

const tokensDeHoy = `{"tokens":[{"id":"tk_1","label":"claude","hash":"h1","created":"2026-07-01"}]}`

func TestMigrarAlEdificioVaultRealConTokensMigra(t *testing.T) {
	t.Setenv("COGO_VAULT", vaultDeHoy(t, tokensDeHoy))
	t.Setenv("COGO_DUENO_DEL_VAULT", "")
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
		t.Fatal(err)
	}
	if ls := ed.LlavesDe("diego"); len(ls) != 1 || ls[0].Nombre != "claude" {
		t.Fatalf("llaves: %+v", ls)
	}
}

// Con la marca puesta no se mira nada del vault: ni si existe, ni si tiene .cogo.
func TestMigrarAlEdificioConMarcaNoMiraElVault(t *testing.T) {
	for _, vault := range []string{filepath.Join(t.TempDir(), "no-existe"), t.TempDir(), "ninguno"} {
		t.Setenv("COGO_VAULT", vault)
		ed := edificioParaMigrar(t, "diego@x.com")
		if err := ed.MarcarSinVault(); err != nil {
			t.Fatal(err)
		}
		if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
			t.Fatalf("vault %q: con la marca no se mira: %v", vault, err)
		}
		if len(ed.Oficinas()) != 0 {
			t.Fatalf("vault %q: no debía migrar", vault)
		}
	}
}

// Con la marca puesta, si el tokens.json del vault tiene llaves que el edificio no tiene, el log lo grita en cada
// arranque: cuántas y sus ids, nunca el hash.
func TestMigrarAlEdificioConMarcaAvisaDeLlavesQueFaltan(t *testing.T) {
	v := vaultDeHoy(t, tokensDeHoy)
	t.Setenv("COGO_VAULT", v)
	ed := edificioParaMigrar(t, "diego@x.com")
	if err := ed.MarcarSinVault(); err != nil { // el primer arranque pasó sin el vault montado
		t.Fatal(err)
	}
	b := capturarLog(t)
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "ATENCIÓN") || !strings.Contains(out, "1 llave") || !strings.Contains(out, "tk_1") {
		t.Fatalf("faltó el aviso fuerte: %q", out)
	}
	if strings.Contains(out, "h1") && strings.Contains(out, `"hash"`) || strings.Contains(out, `"h1"`) {
		t.Fatalf("el aviso no puede llevar el hash: %q", out)
	}
	// Sin llaves que falten, ni una palabra.
	b2 := capturarLog(t)
	t.Setenv("COGO_VAULT", vaultDeHoy(t, ""))
	if err := migrarAlEdificio(ed, []string{"diego@x.com"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b2.String(), "ATENCIÓN") {
		t.Fatalf("no faltaba nada: %q", b2.String())
	}
}

func TestComprobarAnidadas(t *testing.T) {
	base := t.TempDir()
	vault := filepath.Join(base, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	apartado := filepath.Join(base, "edificio")
	casos := []struct {
		nombre, dir, vault string
		falla              bool
	}{
		{"apartados", apartado, vault, false},
		{"hermano con el mismo prefijo", vault + "-edificio", vault, false},
		{"el edificio adentro del vault", filepath.Join(vault, "edificio"), vault, true},
		{"el vault adentro del edificio", apartado, filepath.Join(apartado, "vault"), true},
		{"la misma carpeta", vault, vault, true},
		{"con puntos", filepath.Join(vault, "x", "..", "edificio"), vault, true},
		{"sin vault", filepath.Join(vault, "edificio"), "ninguno", false},
	}
	for _, c := range casos {
		err := comprobarAnidadas(c.dir, c.vault)
		if (err != nil) != c.falla {
			t.Errorf("%s: err=%v, falla=%v", c.nombre, err, c.falla)
		}
		if err != nil && !strings.Contains(err.Error(), "adentro") && !strings.Contains(err.Error(), "misma") {
			t.Errorf("%s: el error tiene que explicar qué pasa: %v", c.nombre, err)
		}
	}
	// Con un enlace simbólico que esconde la anidación.
	enlace := filepath.Join(base, "enlace")
	if err := os.Symlink(vault, enlace); err != nil {
		t.Logf("sin enlaces simbólicos acá: %v", err)
		return
	}
	if err := comprobarAnidadas(filepath.Join(enlace, "edificio"), vault); err == nil {
		t.Error("un enlace al vault es el vault")
	}
	if err := comprobarAnidadas(apartado, enlace); err != nil {
		t.Errorf("el enlace apunta a otro lado: %v", err)
	}
}

// De punta a punta: cogo edificio con --dir adentro del vault no arranca, y no crea la carpeta.
func TestCmdEdificioNoArrancaConCarpetasAnidadas(t *testing.T) {
	vault := vaultDeHoy(t, "")
	t.Setenv("COGO_VAULT", vault)
	t.Setenv("COGO_ADMINS", "diego@x.com")
	dir := filepath.Join(vault, "edificio")
	err := cmdEdificio([]string{"--dir", dir, "--http", "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "adentro") {
		t.Fatalf("tenía que negarse: %v", err)
	}
	if _, e := os.Stat(dir); e == nil {
		t.Fatal("no debía crear la carpeta del edificio adentro del vault")
	}
}

func TestComprobarVolumen(t *testing.T) {
	dev := func(raiz, edif uint64) func(string) (uint64, error) {
		return func(p string) (uint64, error) {
			if p == "/" {
				return raiz, nil
			}
			return edif, nil
		}
	}
	t.Run("sin la variable no se mira", func(t *testing.T) {
		t.Setenv("COGO_EDIFICIO_EXIGIR_VOLUMEN", "")
		if err := comprobarVolumen("/edificio", dev(1, 1)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("misma capa: no arranca", func(t *testing.T) {
		t.Setenv("COGO_EDIFICIO_EXIGIR_VOLUMEN", "1")
		t.Setenv("COGO_EDIFICIO_EFIMERO", "")
		err := comprobarVolumen("/edificio", dev(7, 7))
		if err == nil || !strings.Contains(err.Error(), "volumen") || !strings.Contains(err.Error(), "COGO_EDIFICIO_EFIMERO=1") {
			t.Fatalf("tenía que explicar qué pasa y cómo permitirlo: %v", err)
		}
	})
	t.Run("volumen montado: arranca", func(t *testing.T) {
		t.Setenv("COGO_EDIFICIO_EXIGIR_VOLUMEN", "1")
		t.Setenv("COGO_EDIFICIO_EFIMERO", "")
		if err := comprobarVolumen("/edificio", dev(7, 9)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("efímero a propósito: arranca", func(t *testing.T) {
		t.Setenv("COGO_EDIFICIO_EXIGIR_VOLUMEN", "1")
		t.Setenv("COGO_EDIFICIO_EFIMERO", "1")
		if err := comprobarVolumen("/edificio", dev(7, 7)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("sin forma de saberlo (otro sistema): no se mira", func(t *testing.T) {
		t.Setenv("COGO_EDIFICIO_EXIGIR_VOLUMEN", "1")
		err := comprobarVolumen("/edificio", func(string) (uint64, error) { return 0, errSinDispositivo })
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("un error de verdad frena", func(t *testing.T) {
		t.Setenv("COGO_EDIFICIO_EXIGIR_VOLUMEN", "1")
		err := comprobarVolumen("/edificio", func(string) (uint64, error) { return 0, errors.New("boom") })
		if err == nil {
			t.Fatal("tenía que fallar")
		}
	})
}
