package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func muestraTokedex(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tokedex-catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Del catálogo salen solo los proveedores a los que llega la puerta, con su
// precio, su fuente y su benchmark al mismo nivel de esfuerzo.
func TestLeerCatalogoTokedex(t *testing.T) {
	ms, err := LeerCatalogoTokedex(muestraTokedex(t))
	if err != nil {
		t.Fatal(err)
	}
	por := map[string]ModeloTokedex{}
	for _, m := range ms {
		por[m.Proveedor+"/"+m.Modelo] = m
	}
	if len(por) != 7 {
		t.Fatalf("7 modelos de anthropic, openai y xai; Bedrock no: %v", por)
	}
	opus := por["anthropic/claude-opus-5-5"]
	if opus.Precio.Entrada != 4 || opus.Precio.Salida != 20 || opus.Precio.CacheLectura != 0.2 || opus.Precio.Fuente != FuenteTokedex || opus.Precio.Revisado == "" {
		t.Fatalf("precio con fuente y fecha: %+v", opus.Precio)
	}
	if opus.Bench == nil || opus.Bench.Variante != "high" || opus.Bench.Inteligencia != 51.8 {
		t.Fatalf("el benchmark al mismo nivel de esfuerzo (high): %+v", opus.Bench)
	}
	if por["openai/gpt-6.1-sol"].Bench == nil {
		t.Fatal("gpt-6.1-sol se une con aa-release:gpt-6-1-sol")
	}
	if por["xai/grok-4.5"].Bench != nil {
		t.Fatal("sin benchmark publicado, no se inventa")
	}
	if _, err := LeerCatalogoTokedex([]byte(`{"endpoints":[]}`)); err == nil {
		t.Fatal("un catálogo sin precios es un error")
	}
	malo := `{"endpoints":[{"endpointId":"anthropic-messages--x","prices":{"input":"-1","output":"5"}}]}`
	if ms, _ := LeerCatalogoTokedex([]byte(malo)); len(ms) != 0 {
		t.Fatal("un precio negativo no entra")
	}
}

// Importar agrega y actualiza lo de Tokedex, y no toca lo cargado a mano.
func TestImportarPreciosRespetaLoManual(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".cogo"), 0o700)
	manual := map[string]Precio{
		"claude-opus-5-5": {Entrada: 3, Salida: 15},                                      // a mano: se respeta
		"gpt-6-luna":      {Entrada: 9, Salida: 9, Fuente: FuenteTokedex, Revisado: "x"}, // viejo de Tokedex: se actualiza
	}
	b, _ := json.Marshal(manual)
	os.WriteFile(filepath.Join(dir, ".cogo", "precios.json"), b, 0o600)

	imp, err := ImportarPrecios(dir, muestraTokedex(t))
	if err != nil {
		t.Fatal(err)
	}
	if imp.Agregados != 5 || imp.Actualizados != 1 || len(imp.Respetados) != 1 || imp.Respetados[0] != "claude-opus-5-5" {
		t.Fatalf("5 nuevos, 1 actualizado, 1 respetado: %+v", imp)
	}
	p := LeerPrecios(dir)
	if p["claude-opus-5-5"].Entrada != 3 || p["gpt-6-luna"].Entrada != 0.1 || p["claude-haiku-5-5"].Fuente != FuenteTokedex {
		t.Fatalf("precios después: %+v", p)
	}
	if imp2, _ := ImportarPrecios(dir, muestraTokedex(t)); imp2.Iguales != 6 || imp2.Agregados != 0 {
		t.Fatalf("traerlos de nuevo no cambia nada: %+v", imp2)
	}
	if len(CatalogoGuardado(dir)) != 7 {
		t.Fatal("el catálogo queda guardado para las sugerencias")
	}
}

// Las sugerencias: mismo proveedor, más barato por tarea, al menos la mitad
// del índice; las más inteligentes primero.
func TestSugerirRuteo(t *testing.T) {
	ms, _ := LeerCatalogoTokedex(muestraTokedex(t))
	ss := Sugerir(ms, []string{"claude-opus-5-5-20261101", "gpt-6-sol", "grok-4.5", "desconocido"}, map[string]string{"gpt-6-sol": "gpt-6-luna"})
	if len(ss) != 2 {
		t.Fatalf("opus y gpt-6-sol tienen candidatos; grok no tiene benchmark: %+v", ss)
	}
	opus := ss[0]
	if opus.Proveedor != "anthropic" || len(opus.Candidatos) != 0 && opus.Candidatos[0].Modelo == "claude-opus-5" {
		t.Fatalf("opus-5 cuesta más por tarea: no es candidato: %+v", opus)
	}
	var sol Sugerencia
	for _, s := range ss {
		if s.Modelo == "gpt-6-sol" {
			sol = s
		}
	}
	if sol.YaRuteado != "gpt-6-luna" || len(sol.Candidatos) == 0 || sol.Candidatos[0].Modelo != "gpt-6.1-sol" || sol.Candidatos[0].Ahorro <= 0.5 {
		t.Fatalf("gpt-6-sol: gpt-6.1-sol primero (más inteligente y más barato), y dice qué ruteo ya tiene: %+v", sol)
	}
	if !sol.Candidatos[0].Mejor {
		t.Fatal("gpt-6.1-sol es más inteligente y más barato que gpt-6-sol: se marca")
	}
	for _, c := range sol.Candidatos {
		if c.Inteligencia < sol.Inteligencia/2 {
			t.Fatalf("nada por debajo de la mitad del índice: %+v", c)
		}
	}
}

func TestPonerRuteo(t *testing.T) {
	dir := t.TempDir()
	if err := PonerRuteo(dir, "gpt-6-sol", "gpt-6.1-sol"); err != nil {
		t.Fatal(err)
	}
	if LeerRuteo(dir)()["gpt-6-sol"] != "gpt-6.1-sol" {
		t.Fatal("queda la regla")
	}
	PonerRuteo(dir, "gpt-6-sol", "")
	b, _ := os.ReadFile(filepath.Join(dir, ".cogo", "ruteo.json"))
	if strings.Contains(string(b), "gpt-6-sol") {
		t.Fatal("y se quita")
	}
	if PonerRuteo(dir, "x", "x") == nil {
		t.Fatal("un modelo a sí mismo no es una regla")
	}
}
