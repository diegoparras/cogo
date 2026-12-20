package edificio

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sha(s string) string { return hashSecreto(s) }

// vaultConTokens arma un vault con un tokens.json como el de hoy y devuelve su carpeta.
func vaultConTokens(t *testing.T, json string) string {
	t.Helper()
	v := t.TempDir()
	if json != "" {
		if err := os.MkdirAll(filepath.Join(v, ".cogo"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(v, ".cogo", "tokens.json"), []byte(json), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func tresTokens() string {
	return `{
  "tokens": [
    {"id":"tk_1","label":"a","hash":"` + sha("cogo_uno") + `","created":"2026-07-01","last_used":"2026-07-02","expires":"2027-01-31"},
    {"id":"tk_2","label":"a","hash":"` + sha("cogo_dos") + `","created":"2026-07-03","readonly":true},
    {"id":"tk_3","label":"b","hash":"` + sha("cogo_tres") + `","created":"2026-07-04"}
  ]
}`
}

func TestMigrarCopiaLlaves(t *testing.T) {
	e, _, _ := nuevo(t)
	v := vaultConTokens(t, tresTokens())
	hecho, err := e.Migrar(v, "diego@x.com")
	if err != nil || !hecho {
		t.Fatalf("hecho=%v err=%v", hecho, err)
	}
	casos := []struct {
		secreto, nombre string
		lectura         bool
		vence, creada   string
	}{
		{"cogo_uno", "a", false, "2027-01-31", "2026-07-01"},
		{"cogo_dos", "a (2)", true, "", "2026-07-03"},
		{"cogo_tres", "b", false, "", "2026-07-04"},
	}
	for _, c := range casos {
		l, ok := e.VerificarLlave(c.secreto)
		if !ok {
			t.Fatalf("%s: el secreto original no entra", c.secreto)
		}
		if l.Nombre != c.nombre || l.SoloLectura != c.lectura || l.Vence != c.vence || l.Creada != c.creada ||
			l.Creador != "diego@x.com" || len(l.Alcance) != 0 || l.Oficina != "diego" {
			t.Errorf("%s: %+v", c.secreto, l)
		}
	}
	aud, _ := os.ReadFile(filepath.Join(e.Dir(), "auditoria.jsonl"))
	if !strings.Contains(string(aud), "desde tk_2 renombrada: a -") || !strings.Contains(string(aud), "a (2)") || !strings.Contains(string(aud), "desde tk_1") {
		t.Fatalf("la auditoría no anota origen y renombre:\n%s", aud)
	}
	if len(e.LlavesDe("diego")) != 3 {
		t.Fatalf("llaves: %+v", e.LlavesDe("diego"))
	}
	if _, ok := e.VerificarLlave("cogo_otro"); ok {
		t.Fatal("un secreto cualquiera no tiene que entrar")
	}
}

func TestMigrarVencimientoSePasaADia(t *testing.T) {
	e, r, _ := nuevo(t)
	r.t = time.Date(2027, 2, 1, 10, 0, 0, 0, time.UTC)
	v := vaultConTokens(t, `{"tokens":[{"label":"x","hash":"`+sha("s1")+`","expires":"2027-01-31T23:30:00-03:00"},{"label":"y","hash":"`+sha("s2")+`","expires":"2027-01-31"}]}`)
	if _, err := e.Migrar(v, "diego@x.com"); err != nil {
		t.Fatal(err)
	}
	// 2027-01-31 23:30 -03:00 es el 1/2 UTC: ese día todavía vale; el del 31/1 ya venció.
	if _, ok := e.VerificarLlave("s1"); !ok {
		t.Error("x vence el 2027-02-01 UTC: hoy entra")
	}
	if _, ok := e.VerificarLlave("s2"); ok {
		t.Error("y venció el 2027-01-31")
	}
}

func TestMigrarNoTocaTokens(t *testing.T) {
	e, _, _ := nuevo(t)
	v := vaultConTokens(t, tresTokens())
	ruta := filepath.Join(v, ".cogo", "tokens.json")
	antes, _ := os.ReadFile(ruta)
	infoAntes, _ := os.Stat(ruta)
	if _, err := e.Migrar(v, "diego@x.com"); err != nil {
		t.Fatal(err)
	}
	despues, _ := os.ReadFile(ruta)
	infoDespues, _ := os.Stat(ruta)
	if !bytes.Equal(antes, despues) {
		t.Fatal("tokens.json cambió")
	}
	if !infoAntes.ModTime().Equal(infoDespues.ModTime()) || infoAntes.Mode() != infoDespues.Mode() {
		t.Fatal("cambió la fecha o los permisos de tokens.json")
	}
}

func TestMigrarUnaSolaVez(t *testing.T) {
	e, _, dir := nuevo(t)
	v := vaultConTokens(t, tresTokens())
	if hecho, err := e.Migrar(v, "diego@x.com"); err != nil || !hecho {
		t.Fatalf("primera: %v %v", hecho, err)
	}
	antes := map[string][]byte{}
	for _, n := range []string{"oficinas.json", "llaves.json", "personas.json", "auditoria.jsonl"} {
		antes[n], _ = os.ReadFile(filepath.Join(dir, n))
	}
	if hecho, err := e.Migrar(v, "diego@x.com"); err != nil || hecho {
		t.Fatalf("segunda: %v %v", hecho, err)
	}
	// También con el edificio reabierto desde disco.
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if hecho, err := e2.Migrar(v, "diego@x.com"); err != nil || hecho {
		t.Fatalf("tercera: %v %v", hecho, err)
	}
	for n, b := range antes {
		d, _ := os.ReadFile(filepath.Join(dir, n))
		if !bytes.Equal(b, d) {
			t.Errorf("%s cambió", n)
		}
	}
}

func TestMigrarSinTokens(t *testing.T) {
	e, _, _ := nuevo(t)
	v := t.TempDir()
	if hecho, err := e.Migrar(v, "diego@x.com"); err != nil || !hecho {
		t.Fatalf("%v %v", hecho, err)
	}
	if _, ok := e.Oficina("diego"); !ok {
		t.Fatal("falta la oficina")
	}
	if len(e.LlavesDe("diego")) != 0 {
		t.Fatal("no debería haber llaves")
	}
}

func TestMigrarOficinaDeLaRaiz(t *testing.T) {
	e, _, dir := nuevo(t, "diego@x.com", "ana@x.com")
	v := t.TempDir()
	if _, err := e.Migrar(v, "Diego@x.com"); err != nil {
		t.Fatal(err)
	}
	o, ok := e.Oficina("diego")
	if !ok || !o.DeLaRaiz || !o.HeredaEntorno || o.Tipo != TipoPersonal || o.Carpeta != filepath.Clean(v) ||
		len(o.Miembros) != 1 || o.Miembros[0].Correo != "diego@x.com" || o.Miembros[0].Papel != PapelTitular {
		t.Fatalf("oficina: %+v", o)
	}
	// Una sola personal para el dueño; la otra admin recibe la suya normal.
	if len(e.Personas()) != 2 || len(e.Oficinas()) != 2 {
		t.Fatalf("personas %+v oficinas %+v", e.Personas(), e.Oficinas())
	}
	a, _ := e.Oficina("ana")
	if a.DeLaRaiz || a.Carpeta != filepath.Join(dir, "oficinas", "ana") || !existe(a.Carpeta) {
		t.Fatalf("ana: %+v", a)
	}
	if !e.EsPersona("diego@x.com") || !e.EsPersona("ana@x.com") {
		t.Fatal("los dos admins tienen que ser persona")
	}
	// La carpeta del vault nunca se mueve ni se borra: sacar al dueño del edificio no está permitido (es admin),
	// y cerrar una oficina de la raíz no la mueve.
	if !existe(v) {
		t.Fatal("el vault desapareció")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl")); !strings.Contains(string(b), "oficina.migrar") {
		t.Fatal("falta anotar la migración")
	}
}

func TestMigrarDuenoQueNoEsAdmin(t *testing.T) {
	e, _, dir := nuevo(t)
	if _, err := e.Migrar(t.TempDir(), "otro@x.com"); err == nil || !strings.Contains(err.Error(), "COGO_ADMINS") {
		t.Fatalf("err: %v", err)
	}
	if len(e.Oficinas()) != 0 || existe(filepath.Join(dir, "oficinas", "otro")) {
		t.Fatal("no debería haber creado nada")
	}
}

func TestMigrarTokensRotosFalla(t *testing.T) {
	for nombre, contenido := range map[string]string{
		"basura":   "{no es json",
		"vacio":    "",
		"vencebad": `{"tokens":[{"label":"x","hash":"abc","expires":"mañana"}]}`,
	} {
		t.Run(nombre, func(t *testing.T) {
			e, _, dir := nuevo(t, "diego@x.com", "ana@x.com")
			v := t.TempDir()
			if err := os.MkdirAll(filepath.Join(v, ".cogo"), 0o755); err != nil {
				t.Fatal(err)
			}
			ruta := filepath.Join(v, ".cogo", "tokens.json")
			if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
				t.Fatal(err)
			}
			if hecho, err := e.Migrar(v, "diego@x.com"); err == nil || hecho {
				t.Fatalf("tenía que fallar: %v %v", hecho, err)
			}
			if len(e.Oficinas()) != 0 || len(e.Personas()) != 0 || len(e.LlavesDe("diego")) != 0 {
				t.Fatal("quedó algo en memoria")
			}
			if existe(filepath.Join(dir, "oficinas", "ana")) {
				t.Fatal("quedó la carpeta de ana")
			}
			if b, _ := os.ReadFile(ruta); string(b) != contenido {
				t.Fatal("tokens.json cambió")
			}
			// Arreglado el archivo, la próxima vez migra.
			if err := os.WriteFile(ruta, []byte(tresTokens()), 0o600); err != nil {
				t.Fatal(err)
			}
			if hecho, err := e.Migrar(v, "diego@x.com"); err != nil || !hecho {
				t.Fatalf("reintento: %v %v", hecho, err)
			}
		})
	}
}

func TestMigrarFallaAMitadNoDejaNada(t *testing.T) {
	e, _, dir := nuevo(t, "diego@x.com", "ana@x.com")
	v := vaultConTokens(t, tresTokens())
	// Falla el guardado de personas.json, el último: ya se escribió todo lo demás.
	real := escribir
	escribir = func(ruta string, b []byte, m os.FileMode) error {
		if filepath.Base(ruta) == "personas.json" && strings.Contains(string(b), "ana@x.com") {
			return os.ErrPermission
		}
		return real(ruta, b, m)
	}
	t.Cleanup(func() { escribir = real })
	if hecho, err := e.Migrar(v, "diego@x.com"); err == nil || hecho {
		t.Fatalf("tenía que fallar: %v %v", hecho, err)
	}
	escribir = real
	if len(e.Oficinas()) != 0 || len(e.Personas()) != 0 || len(e.LlavesDe("diego")) != 0 {
		t.Fatal("quedó algo en memoria")
	}
	if existe(filepath.Join(dir, "oficinas", "ana")) {
		t.Fatal("quedó la carpeta de ana")
	}
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com", "ana@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(e2.Oficinas()) != 0 || len(e2.Personas()) != 0 {
		t.Fatal("quedó algo en disco")
	}
	if hecho, err := e.Migrar(v, "diego@x.com"); err != nil || !hecho {
		t.Fatalf("reintento: %v %v", hecho, err)
	}
}

func TestMigrarSeCompletaDespuesDeUnCorte(t *testing.T) {
	e, _, dir := nuevo(t, "diego@x.com", "ana@x.com")
	v := vaultConTokens(t, tresTokens())
	if _, err := e.Migrar(v, "diego@x.com"); err != nil {
		t.Fatal(err)
	}
	// Una llave ya revocada no tiene que resucitar.
	if err := e.RevocarLlave("diego@x.com", e.LlavesDe("diego")[2].ID); err != nil {
		t.Fatal(err)
	}
	// Corte en seco: quedaron oficinas.json y nada de lo demás, y no está la marca.
	for _, n := range []string{"llaves.json", "personas.json", "migrado.json"} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com", "ana@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if hecho, err := e2.Migrar(v, "diego@x.com"); err != nil || !hecho {
		t.Fatalf("completar: %v %v", hecho, err)
	}
	if n := len(e2.LlavesDe("diego")); n != 3 {
		t.Fatalf("llaves: %d", n)
	}
	for _, l := range e2.LlavesDe("diego") {
		if strings.Contains(l.Nombre, "(3)") || strings.Count(l.Nombre, "(") > 1 {
			t.Fatalf("nombre de más: %q", l.Nombre)
		}
	}
	if len(e2.Personas()) != 2 || len(e2.Oficinas()) != 2 {
		t.Fatalf("personas %+v oficinas %+v", e2.Personas(), e2.Oficinas())
	}
	if p := e2.Personas(); p[0].Oficina != "diego" && p[1].Oficina != "diego" {
		t.Fatalf("diego sin su oficina: %+v", p)
	}
	foto, _ := os.ReadFile(filepath.Join(dir, "llaves.json"))
	if hecho, err := e2.Migrar(v, "diego@x.com"); err != nil || hecho {
		t.Fatalf("segunda pasada: %v %v", hecho, err)
	}
	if d, _ := os.ReadFile(filepath.Join(dir, "llaves.json")); !bytes.Equal(foto, d) {
		t.Fatal("la segunda pasada cambió las llaves")
	}
}

func TestMigrarCorteSinOficinaDeLaRaizFalla(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com") // el edificio ya tiene cosas, sin marca y sin oficina de la raíz
	_ = dir
	if hecho, err := e.Migrar(t.TempDir(), "diego@x.com"); err == nil || hecho {
		t.Fatalf("tenía que fallar: %v %v", hecho, err)
	}
}

func TestMigrarConMarcaNoMigraAunqueEsteVacio(t *testing.T) {
	e, _, dir := nuevo(t)
	if err := os.WriteFile(filepath.Join(dir, "migrado.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hecho, err := e.Migrar(t.TempDir(), "diego@x.com"); err != nil || hecho {
		t.Fatalf("%v %v", hecho, err)
	}
	if len(e.Oficinas()) != 0 {
		t.Fatal("migró con la marca puesta")
	}
}

func TestMigrarDuenoSinArroba(t *testing.T) {
	e, _, _ := nuevo(t, "diego")
	if _, err := e.Migrar(t.TempDir(), "diego"); err == nil || !strings.Contains(err.Error(), "correo") {
		t.Fatalf("err: %v", err)
	}
}

func TestMigradoDiceSiEstaLaMarca(t *testing.T) {
	e, _, _ := nuevo(t)
	if e.Migrado() {
		t.Fatal("sin marca no está migrado")
	}
	if _, err := e.Migrar(vaultConTokens(t, tresTokens()), "diego@x.com"); err != nil {
		t.Fatal(err)
	}
	if !e.Migrado() {
		t.Fatal("con la marca ya está migrado")
	}
}

// Una instalación nueva sin vault (COGO_VAULT=ninguno): no hay nada que migrar, y se deja la marca para que no
// se intente más (ni se migre por error un vault que aparezca después).
func TestMarcarSinVaultEscribeLaMarcaYNoMigraNada(t *testing.T) {
	e, _, dir := nuevo(t)
	if err := e.MarcarSinVault(); err != nil {
		t.Fatal(err)
	}
	if !e.Migrado() {
		t.Fatal("tenía que quedar la marca")
	}
	if _, err := os.Stat(filepath.Join(dir, marcaMigrado)); err != nil {
		t.Fatal(err)
	}
	if len(e.Oficinas()) != 0 {
		t.Fatal("no debía migrar nada")
	}
	if hecho, err := e.Migrar(vaultConTokens(t, tresTokens()), "diego@x.com"); err != nil || hecho {
		t.Fatalf("con la marca no se migra: hecho=%v err=%v", hecho, err)
	}
}

func TestLlavesDeHoyQueFaltanDevuelveLosIdsSinHash(t *testing.T) {
	e, _, _ := nuevo(t)
	v := vaultConTokens(t, tresTokens())
	if _, err := e.Migrar(v, "diego@x.com"); err != nil {
		t.Fatal(err)
	}
	if f, err := e.LlavesDeHoyQueFaltan(v); err != nil || len(f) != 0 {
		t.Fatalf("recién migrado no falta ninguna: %v %v", f, err)
	}
	// Alguien suma una llave a tokens.json después de la marca (por ejemplo, un `serve` que quedó andando).
	nuevoJSON := strings.Replace(tresTokens(), `"tokens": [`, `"tokens": [
    {"id":"tk_9","label":"tarde","hash":"`+sha("cogo_nueve")+`","created":"2026-12-01"},
    {"id":"tk_8","label":"sin hash","hash":"","created":"2026-12-01"},`, 1)
	if err := os.WriteFile(filepath.Join(v, ".cogo", "tokens.json"), []byte(nuevoJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := e.LlavesDeHoyQueFaltan(v)
	if err != nil || len(f) != 1 || f[0] != "tk_9" {
		t.Fatalf("faltaba tk_9 (la de sin hash no cuenta): %v %v", f, err)
	}
	for _, id := range f {
		if strings.Contains(id, sha("cogo_nueve")) {
			t.Fatal("nunca el hash")
		}
	}
}

func TestLlavesDeHoyQueFaltanConUnaRevocadaNoLaCuenta(t *testing.T) {
	e, _, _ := nuevo(t)
	v := vaultConTokens(t, tresTokens())
	if _, err := e.Migrar(v, "diego@x.com"); err != nil {
		t.Fatal(err)
	}
	for _, l := range e.LlavesDe("diego") {
		if err := e.RevocarLlave("diego@x.com", l.ID); err != nil {
			t.Fatal(err)
		}
	}
	if f, _ := e.LlavesDeHoyQueFaltan(v); len(f) != 0 {
		t.Fatalf("una revocada se revocó a propósito, no «falta»: %v", f)
	}
}
