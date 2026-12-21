package web

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func appJS(t *testing.T) string {
	t.Helper()
	b, err := assetsFS.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// La regla de Diego para toda tabla: filas por página con 10, 25, 50, Todas y Personalizado (1 a 1000), 25 por
// defecto, el rango a la vista, la elección recordada por tabla y la página 1 al filtrar.
func TestPaginadorReglaDeDiego(t *testing.T) {
	js := appJS(t)
	i := strings.Index(js, "function paginador(")
	if i < 0 {
		t.Fatal("no está paginador")
	}
	loc := regexp.MustCompile(`\n\}\r?\n`).FindStringIndex(js[i:])
	if loc == nil {
		t.Fatal("no se encontró el final de paginador")
	}
	cuerpo := js[i : i+loc[0]]
	if !strings.Contains(js, "function paginador(st, total, onChange, clave)") {
		t.Error("paginador tiene que recibir la clave de la tabla")
	}
	for _, quiero := range []string{"Filas por página", "Todas", "Personalizado", "1000", "FILAS_OPCIONES", "FILAS_POR_DEFECTO"} {
		if !strings.Contains(js, quiero) {
			t.Errorf("a app.js le falta %q", quiero)
		}
	}
	if !regexp.MustCompile(`FILAS_OPCIONES\s*=\s*\[10,\s*25,\s*50\]`).MatchString(js) {
		t.Error("las opciones tienen que ser 10, 25 y 50 (más Todas y Personalizado)")
	}
	if !regexp.MustCompile(`FILAS_POR_DEFECTO\s*=\s*25\b`).MatchString(js) {
		t.Error("el valor por defecto es 25")
	}
	if strings.Contains(cuerpo, "100 por página") {
		t.Error("el 100 ya no es una opción")
	}
	if !strings.Contains(js, `"cogo.filas."`) {
		t.Error("la elección se recuerda en localStorage como cogo.filas.<clave>")
	}
	if !strings.Contains(cuerpo, `" de " + total`) {
		t.Error("el rango a la vista («26–50 de 690») no está en el paginador")
	}
	if !strings.Contains(js, `paginador(st, r.total, () => recargar(false), "vault")`) {
		t.Error("el Vault le pasa clave \"vault\"")
	}
	if !strings.Contains(js, `filasGuardadas("vault")`) {
		t.Error("el Vault arranca con lo que se recordó")
	}
}

// Lo que escribe un agente (títulos, pedidos, hilos) se pinta siempre como texto: la sección de encargos del
// visor no arma HTML con datos y no usa los diálogos del navegador.
func TestEncargosSinInnerHTML(t *testing.T) {
	js := appJS(t)
	ini := strings.Index(js, "// ---------- encargos ----------")
	fin := strings.Index(js, "// ---------- fin de encargos ----------")
	if ini < 0 || fin < ini {
		t.Fatal("la sección de encargos tiene que estar entre sus dos marcas")
	}
	sec := js[ini:fin]
	if len(sec) < 3000 {
		t.Fatalf("la sección de encargos es sospechosamente corta (%d)", len(sec))
	}
	for _, malo := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "createContextualFragment", "eval(", "new Function"} {
		if strings.Contains(sec, malo) {
			t.Errorf("encargos usa %s", malo)
		}
	}
	for _, malo := range []string{"alert(", "confirm(", "prompt("} {
		if regexp.MustCompile(`(^|[^A-Za-z.])` + regexp.QuoteMeta(malo)).MatchString(sec) {
			t.Errorf("encargos usa %s del navegador: hay modales propios", malo)
		}
	}
	if strings.Contains(sec, `"/api/`) || strings.Contains(sec, "`/api/") {
		t.Error("encargos pide /api con barra inicial")
	}
}

// Quién soy dentro de la oficina (caller y titular) lo contesta el /auth/me de la oficina, el relativo: el absoluto
// es el de la portería y no trae ni caller ni titular.
func TestEncargosPideElAuthMeDeLaOficina(t *testing.T) {
	js := appJS(t)
	ini := strings.Index(js, "// ---------- encargos ----------")
	fin := strings.Index(js, "// ---------- fin de encargos ----------")
	if ini < 0 || fin < ini {
		t.Fatal("faltan las marcas de la sección de encargos")
	}
	sec := js[ini:fin]
	if !strings.Contains(sec, `api("auth/me")`) {
		t.Error("encargos tiene que pedir el auth/me relativo de la oficina")
	}
	if strings.Contains(sec, `"/auth/me"`) {
		t.Error("encargos no puede usar el /auth/me absoluto: es el de la portería")
	}
	if strings.Contains(sec, "state.me.") || strings.Contains(sec, "state.me &&") {
		t.Error("encargos tiene que leer state.meOficina, no state.me")
	}
}

func TestEncargosEnElVisor(t *testing.T) {
	js := appJS(t)
	b, _ := assetsFS.ReadFile("assets/index.html")
	if !strings.Contains(string(b), `data-view="encargos"`) {
		t.Error("falta la pestaña Encargos en el index")
	}
	for _, quiero := range []string{"ENOFICINA", "renderEncargos", "encargos?agente", "api/encargos", "edificio/api/oficinas/"} {
		if !strings.Contains(js, quiero) {
			t.Errorf("a app.js le falta %q", quiero)
		}
	}
}

// node --check del JS del visor (si node está; en el docker de Go no está y se salta: se corre aparte con node:22).
func TestAppJSSintaxis(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sin node: se chequea con docker node:22")
	}
	if out, err := exec.Command(node, "--check", "assets/app.js").CombinedOutput(); err != nil {
		t.Errorf("node --check assets/app.js: %v\n%s", err, out)
	}
}

// Detalles de la pantalla de Encargos: horas de 24 h, el vínculo al hall no abre la fila y el chip de espera dice «OK» sin «tu» a quien no es titular.
func TestEncargosDetallesDeLaPantalla(t *testing.T) {
	js := appJS(t)
	ini := strings.Index(js, "// ---------- encargos ----------")
	fin := strings.Index(js, "// ---------- fin de encargos ----------")
	sec := js[ini:fin]
	for _, quiero := range []string{`hourCycle: "h23"`, `"Espera OK"`, "Que espere el OK de una titular antes de empezar", `ev.stopPropagation()); // dentro de una fila`} {
		if !strings.Contains(sec, quiero) {
			t.Errorf("falta en la pantalla de encargos: %s", quiero)
		}
	}
	if strings.Contains(sec, "Que espere mi OK") {
		t.Error("el texto viejo de la casilla sigue")
	}
}

// #encargos?id=N: el visor lee el número (sólo un entero positivo), lo abre con la misma función que una fila y,
// si el encargo no existe, no abre nada. No hay navegador en las pruebas: se chequea que el camino esté y que la
// validación del número no deje pasar otra cosa.
func TestVisorAbreEncargoPorId(t *testing.T) {
	js := appJS(t)
	for _, quiero := range []string{`q.get("id")`, `/^[1-9][0-9]{0,15}$/`, "ENC_ABRIR_ID", "datos.encargos.some(e => e.id === abrir)"} {
		if !strings.Contains(js, quiero) {
			t.Errorf("a app.js le falta %q", quiero)
		}
	}
}
