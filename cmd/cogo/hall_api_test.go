package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/edificio"
)

// api hace un pedido a /edificio/api como persona (o sin nadie, si persona está vacía). Manda JSON, como el hall.
func (e *edificioDePrueba) api(metodo, ruta, cuerpo, persona string) *httptest.ResponseRecorder {
	cab := []string{"Content-Type", "application/json"}
	if persona != "" {
		cab = append(cab, "X-Prueba-Persona", persona)
	}
	return e.pedido(metodo, "/edificio/api/"+ruta, cuerpo, cab...)
}

// apiRaiz hace un pedido con la llave raíz.
func (e *edificioDePrueba) apiRaiz(metodo, ruta, cuerpo string) *httptest.ResponseRecorder {
	return e.pedido(metodo, "/edificio/api/"+ruta, cuerpo, "Content-Type", "application/json", "Authorization", "Bearer "+e.raiz)
}

func quiero(t *testing.T, rec *httptest.ResponseRecorder, code int) {
	t.Helper()
	if rec.Code != code {
		t.Fatalf("esperaba %d, dio %d: %s", code, rec.Code, rec.Body.String())
	}
}

func decodificar(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("la respuesta no es JSON: %v: %s", err, rec.Body.String())
	}
}

func hashDe(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func nombresDeOficinas(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var yo struct {
		Oficinas []struct{ ID, Nombre string } `json:"oficinas"`
	}
	decodificar(t, rec, &yo)
	var ids []string
	for _, o := range yo.Oficinas {
		ids = append(ids, o.ID)
	}
	return ids
}

func TestYoMuestraSoloLoSuyo(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	e.agregar(t, "luis@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa de Ana", "bea@x.com")
	// Una compartida de Ana donde Bea sólo está invitada: Bea ve la invitación, no la oficina.
	pend, err := e.ed.AbrirCompartida("ana@x.com", "Pendiente")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ed.Invitar("ana@x.com", pend.ID, "bea@x.com"); err != nil {
		t.Fatal(err)
	}

	rec := e.api("GET", "yo", "", "bea@x.com")
	quiero(t, rec, 200)
	ids := nombresDeOficinas(t, rec)
	if strings.Join(ids, ",") != "bea,"+casa {
		t.Fatalf("Bea tiene su oficina y la Casa, nada más: %v", ids)
	}
	var yo struct {
		Correo       string `json:"correo"`
		Admin        bool   `json:"admin"`
		Invitaciones []struct{ Oficina, Nombre string }
		AvisoRaiz    bool `json:"aviso_raiz"`
	}
	decodificar(t, rec, &yo)
	if yo.Correo != "bea@x.com" || yo.Admin || yo.AvisoRaiz {
		t.Errorf("yo: %+v", yo)
	}
	if len(yo.Invitaciones) != 1 || yo.Invitaciones[0].Oficina != pend.ID {
		t.Errorf("invitaciones: %+v", yo.Invitaciones)
	}
	// Luis no tiene nada que ver con las oficinas de Ana y Bea: no se enteran ni por el nombre.
	rec = e.api("GET", "yo", "", "luis@x.com")
	quiero(t, rec, 200)
	if cuerpo := rec.Body.String(); strings.Contains(cuerpo, "Casa de Ana") || strings.Contains(cuerpo, "Pendiente") || strings.Contains(cuerpo, "bea@x.com") {
		t.Errorf("Luis no tiene que ver lo de otros: %s", cuerpo)
	}
	// Sin sesión, nada.
	quiero(t, e.api("GET", "yo", "", ""), 401)
}

func TestAvisoDeLaRaizSoloParaSuDueno(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	var yo struct {
		AvisoRaiz bool `json:"aviso_raiz"`
	}
	rec := e.api("GET", "yo", "", "diego@x.com")
	quiero(t, rec, 200)
	decodificar(t, rec, &yo)
	if !yo.AvisoRaiz {
		t.Error("Diego es titular de la oficina que la raíz todavía abre: el hall se lo tiene que avisar")
	}
	rec = e.api("GET", "yo", "", "ana@x.com")
	decodificar(t, rec, &yo)
	if yo.AvisoRaiz {
		t.Error("Ana no")
	}
}

func TestMiembroNoVeLlavesAjenasNiRevoca(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	e.agregar(t, "luis@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "bea@x.com")
	_, deAna, err := e.ed.CrearLlave("ana@x.com", casa, "claude-ana", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	rec := e.api("POST", "oficinas/"+casa+"/llaves", `{"nombre":"claude-bea"}`, "bea@x.com")
	quiero(t, rec, 201)

	var lista struct {
		Llaves []struct {
			ID, Nombre   string
			PuedeRevocar bool `json:"puede_revocar"`
		}
		Todas bool
	}
	rec = e.api("GET", "oficinas/"+casa+"/llaves", "", "bea@x.com")
	quiero(t, rec, 200)
	decodificar(t, rec, &lista)
	if len(lista.Llaves) != 1 || lista.Llaves[0].Nombre != "claude-bea" || !lista.Llaves[0].PuedeRevocar || lista.Todas {
		t.Fatalf("Bea sólo ve la suya: %+v", lista)
	}
	if strings.Contains(rec.Body.String(), "claude-ana") {
		t.Fatal("la llave de Ana no se nombra ni de casualidad")
	}
	rec = e.api("GET", "oficinas/"+casa+"/llaves", "", "ana@x.com")
	quiero(t, rec, 200)
	decodificar(t, rec, &lista)
	if len(lista.Llaves) != 2 || !lista.Todas {
		t.Fatalf("la titular ve todas: %+v", lista)
	}

	// Bea no revoca la de Ana: 403, y la llave sigue viva.
	quiero(t, e.api("POST", "llaves/"+deAna.ID+"/revocar", `{}`, "bea@x.com"), 403)
	for _, l := range e.ed.LlavesDe(casa) {
		if l.ID == deAna.ID && l.RevocadaEl != "" {
			t.Fatal("la llave de Ana no tenía que revocarse")
		}
	}
	// Luis no tiene papel ahí: ni sabe que la llave existe.
	quiero(t, e.api("POST", "llaves/"+deAna.ID+"/revocar", `{}`, "luis@x.com"), 404)
	quiero(t, e.api("GET", "oficinas/"+casa+"/llaves", "", "luis@x.com"), 404)
	// Bea revoca la suya; la titular también puede revocar cualquiera.
	quiero(t, e.api("POST", "llaves/"+lista.Llaves[1].ID+"/revocar", `{}`, "bea@x.com"), 200)
	quiero(t, e.api("POST", "llaves/"+deAna.ID+"/revocar", `{}`, "ana@x.com"), 200)
}

func TestSecretoUnaSolaVez(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	rec := e.api("POST", "oficinas/"+casa+"/llaves", `{"nombre":"claude","vence":"2027-01-31","solo_lectura":true,"alcance":["recall"]}`, "ana@x.com")
	quiero(t, rec, 201)
	var creada struct {
		Secreto string
		Llave   struct {
			ID, Nombre  string
			SoloLectura bool `json:"solo_lectura"`
			Alcance     []string
		}
	}
	decodificar(t, rec, &creada)
	if !strings.HasPrefix(creada.Secreto, "cogo_") || creada.Llave.Nombre != "claude" || !creada.Llave.SoloLectura || len(creada.Llave.Alcance) != 1 {
		t.Fatalf("creada: %+v", creada)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("el secreto no se cachea")
	}
	// La llave nueva entra de verdad por /mcp con ese secreto.
	if r := vio(t, e.pedido("POST", "/mcp", llamada("recall"), "Authorization", "Bearer "+creada.Secreto)); r.Oficina != casa {
		t.Errorf("la llave tiene que entrar a su oficina: %+v", r)
	}

	// Ninguna lectura posterior vuelve a traer el secreto ni su hash.
	for _, ruta := range []string{"oficinas/" + casa + "/llaves", "oficinas/" + casa, "yo", "admin/auditoria"} {
		for _, quien := range []string{"ana@x.com", adminTest} {
			rec := e.api("GET", ruta, "", quien)
			cuerpo := rec.Body.String()
			if strings.Contains(cuerpo, creada.Secreto) || strings.Contains(cuerpo, hashDe(creada.Secreto)) || strings.Contains(cuerpo, `"hash"`) {
				t.Errorf("%s como %s trae el secreto o su hash: %s", ruta, quien, cuerpo)
			}
		}
	}
	// Ni la auditoría en disco ni los archivos del edificio lo guardan en claro.
	for _, f := range []string{"auditoria.jsonl", "llaves.json"} {
		b, err := os.ReadFile(filepath.Join(e.dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), creada.Secreto) {
			t.Errorf("%s guarda el secreto en claro", f)
		}
	}
}

func TestRaizNoCreaLlaves(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	for _, ruta := range []string{"oficinas/" + casa + "/llaves", "oficinas/diego/llaves", "oficinas/x/llaves"} {
		quiero(t, e.apiRaiz("POST", ruta, `{"nombre":"mala"}`), 403)
	}
	quiero(t, e.apiRaiz("POST", "oficinas", `{"nombre":"Mía"}`), 403)
	quiero(t, e.apiRaiz("GET", "oficinas/diego/llaves", ""), 403)
	if len(e.ed.LlavesDe(casa)) != 0 || len(e.ed.LlavesDe("diego")) != 0 {
		t.Fatal("la raíz no tenía que crear nada")
	}
	// Lo de quien administra sí.
	quiero(t, e.apiRaiz("GET", "personas", ""), 200)
	quiero(t, e.apiRaiz("GET", "admin/oficinas", ""), 200)
	quiero(t, e.apiRaiz("GET", "admin/vinculos", ""), 200)
	quiero(t, e.apiRaiz("GET", "admin/auditoria", ""), 200)
	quiero(t, e.apiRaiz("GET", "admin/cerradas", ""), 200)
	quiero(t, e.apiRaiz("POST", "personas", `{"correo":"nueva@x.com","nombre":"Nueva"}`), 201)
	quiero(t, e.apiRaiz("POST", "oficinas/"+casa+"/siempre-prendida", `{"si":true}`), 200)
	quiero(t, e.apiRaiz("POST", "oficinas/"+casa+"/reintentar", `{}`), 200)
	// Una credencial inventada no es la raíz.
	quiero(t, e.pedido("GET", "/edificio/api/personas", "", "Authorization", "Bearer otra-cosa"), 401)
}

func TestLlaveNoEntraAlHall(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "claude", edificio.OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	for _, ruta := range []string{"yo", "personas", "oficinas/" + casa, "admin/oficinas"} {
		rec := e.pedido("GET", "/edificio/api/"+ruta, "", "Authorization", "Bearer "+secreto)
		quiero(t, rec, 403)
		if !strings.Contains(rec.Body.String(), "/mcp") {
			t.Errorf("%s: tiene que explicar que las llaves sólo entran por /mcp: %s", ruta, rec.Body.String())
		}
	}
	quiero(t, e.pedido("POST", "/edificio/api/oficinas", `{"nombre":"x"}`, "Authorization", "Bearer "+secreto, "Content-Type", "application/json"), 403)
}

func TestNoAdminNoVePersonas(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	for _, ruta := range []string{"personas", "admin/oficinas", "admin/vinculos", "admin/auditoria", "admin/cerradas"} {
		quiero(t, e.api("GET", ruta, "", "ana@x.com"), 403)
	}
	quiero(t, e.api("POST", "personas", `{"correo":"otra@x.com"}`, "ana@x.com"), 403)
	quiero(t, e.api("DELETE", "personas/diego@x.com", "", "ana@x.com"), 403)
	if len(e.ed.Personas()) != 2 {
		t.Fatalf("no se tenía que tocar a nadie: %v", e.ed.Personas())
	}
	for _, ruta := range []string{"personas", "admin/oficinas", "admin/vinculos", "admin/auditoria", "admin/cerradas"} {
		quiero(t, e.api("GET", ruta, "", adminTest), 200)
	}
}

func TestCerrarYReabrirPorApi(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	rec := e.api("POST", "oficinas", `{"nombre":"Casa"}`, "ana@x.com")
	quiero(t, rec, 201)
	var of struct{ ID string }
	decodificar(t, rec, &of)
	if of.ID != "casa" {
		t.Fatalf("id: %q", of.ID)
	}
	quiero(t, e.api("POST", "oficinas/casa/invitar", `{"correo":"bea@x.com"}`, "ana@x.com"), 200)
	quiero(t, e.api("POST", "oficinas/casa/responder", `{"acepta":true}`, "bea@x.com"), 200)

	// Una miembro no cierra; una titular sí.
	quiero(t, e.api("POST", "oficinas/casa/cerrar", `{}`, "bea@x.com"), 403)
	rec = e.api("POST", "oficinas/casa/cerrar", `{}`, "ana@x.com")
	quiero(t, rec, 200)
	if !strings.Contains(rec.Body.String(), `"cerrada":true`) {
		t.Fatalf("era la única titular: se tenía que cerrar: %s", rec.Body.String())
	}
	if ids := nombresDeOficinas(t, e.api("GET", "yo", "", "ana@x.com")); strings.Contains(strings.Join(ids, ","), "casa") {
		t.Errorf("cerrada no aparece entre las oficinas: %v", ids)
	}
	var yo struct {
		Cerradas []struct {
			ID        string
			SeBorraEl string `json:"se_borra_el"`
		}
	}
	rec = e.api("GET", "yo", "", "ana@x.com")
	decodificar(t, rec, &yo)
	if len(yo.Cerradas) != 1 || yo.Cerradas[0].ID != "casa" || yo.Cerradas[0].SeBorraEl == "" {
		t.Fatalf("Ana la puede reabrir y tiene que ver cuándo se borra: %+v", yo.Cerradas)
	}
	// Ya cerrada, no se ve por dentro.
	quiero(t, e.api("GET", "oficinas/casa", "", "ana@x.com"), 404)
	// Bea no era titular: para ella no existe.
	quiero(t, e.api("POST", "oficinas/casa/reabrir", `{}`, "bea@x.com"), 404)
	quiero(t, e.api("POST", "oficinas/casa/reabrir", `{}`, "ana@x.com"), 200)
	if ids := nombresDeOficinas(t, e.api("GET", "yo", "", "ana@x.com")); !strings.Contains(strings.Join(ids, ","), "casa") {
		t.Errorf("reabierta vuelve: %v", ids)
	}
	// La personal no se cierra.
	rec = e.api("POST", "oficinas/ana/cerrar", `{}`, "ana@x.com")
	quiero(t, rec, 409)
	if !strings.Contains(rec.Body.String(), "personal") {
		t.Errorf("tiene que explicar por qué: %s", rec.Body.String())
	}
}

func TestSinPapelEs404(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	for _, quien := range []string{"bea@x.com", adminTest} {
		quiero(t, e.api("GET", "oficinas/"+casa, "", quien), 404)
		quiero(t, e.api("GET", "oficinas/"+casa+"/vinculos", "", quien), 404)
		quiero(t, e.api("GET", "oficinas/"+casa+"/llaves", "", quien), 404)
		quiero(t, e.api("PATCH", "oficinas/"+casa, `{"nombre":"mía"}`, quien), 404)
		quiero(t, e.api("POST", "oficinas/"+casa+"/invitar", `{"correo":"ana@x.com"}`, quien), 404)
		quiero(t, e.api("POST", "oficinas/"+casa+"/cerrar", `{}`, quien), 404)
	}
	quiero(t, e.api("GET", "oficinas/no-existe", "", "ana@x.com"), 404)
	quiero(t, e.api("GET", "oficinas/Mala..Id", "", "ana@x.com"), 404)
	// Pero quien administra sí prende «siempre prendida» sin estar adentro.
	quiero(t, e.api("POST", "oficinas/"+casa+"/siempre-prendida", `{"si":true}`, adminTest), 200)
	// Una persona de afuera, no: para ella la oficina no existe.
	quiero(t, e.api("POST", "oficinas/"+casa+"/siempre-prendida", `{"si":true}`, "bea@x.com"), 404)
}

func TestLoQuePuedeUnaTitularNoLoPuedeUnMiembro(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	e.agregar(t, "luis@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "bea@x.com")
	otra := e.compartida(t, "luis@x.com", "Taller", "")
	base := "oficinas/" + casa + "/"
	for _, c := range []struct{ metodo, ruta, cuerpo string }{
		{"POST", "invitar", `{"correo":"luis@x.com"}`},
		{"POST", "papel", `{"correo":"bea@x.com","papel":"titular"}`},
		{"POST", "sacar", `{"correo":"bea@x.com"}`},
		{"POST", "siempre-prendida", `{"si":true}`},
		{"POST", "reintentar", `{}`},
		{"POST", "vinculos", `{"hacia":"` + otra + `"}`},
	} {
		if rec := e.api(c.metodo, base+c.ruta, c.cuerpo, "bea@x.com"); rec.Code != 403 {
			t.Errorf("%s: un miembro no puede, y dio %d: %s", c.ruta, rec.Code, rec.Body.String())
		}
	}
	quiero(t, e.api("PATCH", "oficinas/"+casa, `{"nombre":"Otra"}`, "bea@x.com"), 403)
	quiero(t, e.api("POST", base+"invitar", `{"correo":"luis@x.com"}`, "ana@x.com"), 200)
	quiero(t, e.api("POST", base+"papel", `{"correo":"bea@x.com","papel":"titular"}`, "ana@x.com"), 200)
	quiero(t, e.api("PATCH", "oficinas/"+casa, `{"nombre":"Casa grande"}`, "ana@x.com"), 200)
	if o, _ := e.ed.Oficina(casa); o.Nombre != "Casa grande" {
		t.Errorf("nombre: %q", o.Nombre)
	}
	// Un miembro ve los vínculos de su oficina pero no puede responder ni cortar.
	v, err := e.ed.ProponerVinculo("luis@x.com", otra, casa)
	if err != nil {
		t.Fatal(err)
	}
	quiero(t, e.api("POST", "vinculos/"+v.ID+"/responder", `{"acepta":true}`, "luis@x.com"), 403)
	quiero(t, e.api("POST", "vinculos/"+v.ID+"/responder", `{"acepta":true}`, "ana@x.com"), 200)
	var lista struct {
		Vinculos []struct {
			ID, Estado   string
			PuedeCortar  bool                    `json:"puede_cortar"`
			PropuestoPor struct{ Correo string } `json:"propuesto_por"`
		}
	}
	rec := e.api("GET", base+"vinculos", "", "ana@x.com")
	quiero(t, rec, 200)
	decodificar(t, rec, &lista)
	if len(lista.Vinculos) != 1 || lista.Vinculos[0].Estado != "activo" || !lista.Vinculos[0].PuedeCortar {
		t.Fatalf("vínculos: %+v", lista)
	}
	quiero(t, e.api("POST", "vinculos/"+v.ID+"/cortar", `{}`, "ana@x.com"), 200)
	// Una persona ajena al vínculo no se entera.
	e.agregar(t, "ceci@x.com")
	quiero(t, e.api("POST", "vinculos/"+v.ID+"/cortar", `{}`, "ceci@x.com"), 404)
}

func TestEscrituraExigeJSONYMismoOrigen(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	pedido := func(cab ...string) int {
		cab = append([]string{"X-Prueba-Persona", "ana@x.com"}, cab...)
		return e.pedido("POST", "/edificio/api/oficinas", `{"nombre":"Casa"}`, cab...).Code
	}
	if c := pedido("Content-Type", "text/plain"); c != http.StatusUnsupportedMediaType {
		t.Errorf("texto plano: %d", c)
	}
	if c := pedido(); c != http.StatusUnsupportedMediaType {
		t.Errorf("sin tipo: %d", c)
	}
	if c := pedido("Content-Type", "application/json", "Origin", "https://malo.example"); c != http.StatusForbidden {
		t.Errorf("otro origen: %d", c)
	}
	if c := pedido("Content-Type", "application/json", "Sec-Fetch-Site", "cross-site"); c != http.StatusForbidden {
		t.Errorf("otro sitio: %d", c)
	}
	if len(e.ed.OficinasDe("ana@x.com")) != 1 {
		t.Fatal("ninguno de esos pedidos tenía que crear nada")
	}
	if c := pedido("Content-Type", "application/json; charset=utf-8", "Origin", "http://example.com", "Sec-Fetch-Site", "same-origin"); c != http.StatusCreated {
		t.Errorf("el pedido del hall: %d", c)
	}
	// Un JSON roto o con basura no pasa ni se explica con el error interno.
	rec := e.pedido("POST", "/edificio/api/oficinas", `{"nombre":`, "X-Prueba-Persona", "ana@x.com", "Content-Type", "application/json")
	quiero(t, rec, 400)
	// Un método que la ruta no tiene.
	quiero(t, e.api("DELETE", "yo", "", "ana@x.com"), 405)
}

func TestErroresEnJSONSinDetallesInternos(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	rec := e.api("POST", "oficinas", `{"nombre":"   "}`, "ana@x.com")
	quiero(t, rec, 400)
	var cuerpo map[string]string
	decodificar(t, rec, &cuerpo)
	if cuerpo["error"] != edificio.ErrNombreVacio.Error() {
		t.Errorf("error: %v", cuerpo)
	}
	// Un error que no es de los conocidos no llega crudo a la pantalla.
	rec = httptest.NewRecorder()
	hallFallo(rec, fmt.Errorf("abrir /edificio/oficinas.json: %w", errors.New("permission denied")))
	quiero(t, rec, 500)
	if s := rec.Body.String(); strings.Contains(s, "/edificio") || strings.Contains(s, "permission") {
		t.Errorf("filtró el error interno: %s", s)
	}
	// Ni los de la propia API: ruta que no existe.
	rec = e.api("GET", "no-hay", "", "ana@x.com")
	quiero(t, rec, 404)
	decodificar(t, rec, &cuerpo)
	if cuerpo["error"] == "" {
		t.Error("el 404 también es JSON con su texto")
	}
}

func TestPersonasPorApi(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	quiero(t, e.api("POST", "personas", `{"correo":"Ana@X.com ","nombre":"Ana"}`, adminTest), 201)
	rec := e.api("GET", "personas", "", adminTest)
	quiero(t, rec, 200)
	var l struct {
		Personas []struct {
			Correo string
			Admin  bool
		}
	}
	decodificar(t, rec, &l)
	vistos := map[string]bool{}
	for _, p := range l.Personas {
		vistos[p.Correo] = p.Admin
	}
	if _, ok := vistos["ana@x.com"]; !ok || !vistos[adminTest] {
		t.Fatalf("Ana está, y quien administra figura aunque no esté en la lista: %v", vistos)
	}
	quiero(t, e.api("POST", "personas", `{"correo":"ana@x.com"}`, adminTest), 409)
	quiero(t, e.api("POST", "personas", `{"correo":"no-es-correo"}`, adminTest), 400)
	quiero(t, e.api("DELETE", "personas/"+adminTest, "", adminTest), 409)
	quiero(t, e.api("DELETE", "personas/ana@x.com", "", adminTest), 200)
	if e.ed.EsPersona("ana@x.com") {
		t.Fatal("Ana tenía que salir")
	}
	// Con la sesión de Ana caída, el hall ya no la deja entrar.
	quiero(t, e.api("GET", "yo", "", "ana@x.com"), 401)
}

func TestAdminVeLasOficinasSinEntrar(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	if err := os.WriteFile(filepath.Join(e.ed.Dir(), "oficinas", casa, "nota.md"), []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := e.api("GET", "admin/oficinas", "", adminTest)
	quiero(t, rec, 200)
	var l struct {
		Oficinas []struct {
			ID, Nombre, Tipo string
			Titulares        []struct{ Correo string }
			NMiembros        int   `json:"n_miembros"`
			Tamano           int64 `json:"tamano_bytes"`
			Prendida         bool
			ConProblemas     bool `json:"con_problemas"`
		}
	}
	decodificar(t, rec, &l)
	var casaV *struct {
		ID, Nombre, Tipo string
		Titulares        []struct{ Correo string }
		NMiembros        int   `json:"n_miembros"`
		Tamano           int64 `json:"tamano_bytes"`
		Prendida         bool
		ConProblemas     bool `json:"con_problemas"`
	}
	for i := range l.Oficinas {
		if l.Oficinas[i].ID == casa {
			casaV = &l.Oficinas[i]
		}
	}
	if casaV == nil || casaV.Tipo != "compartida" || casaV.NMiembros != 1 || len(casaV.Titulares) != 1 || casaV.Tamano != 4 {
		t.Fatalf("la casa vista por quien administra: %+v", casaV)
	}
	// Lo de adentro no se ve: ni un solo nombre de nota.
	if strings.Contains(rec.Body.String(), "nota.md") {
		t.Error("quien administra no ve lo que hay adentro")
	}
	// Cerrada, pasa a las cerradas con la fecha en que se borra.
	if _, err := e.ed.PedirCierre("ana@x.com", casa); err != nil {
		t.Fatal(err)
	}
	rec = e.api("GET", "admin/cerradas", "", adminTest)
	quiero(t, rec, 200)
	if !strings.Contains(rec.Body.String(), `"se_borra_el":"20`) || !strings.Contains(rec.Body.String(), casa) {
		t.Errorf("cerradas: %s", rec.Body.String())
	}
	rec = e.api("GET", "admin/auditoria?max=3", "", adminTest)
	quiero(t, rec, 200)
	var a struct{ Renglones []struct{ Que string } }
	decodificar(t, rec, &a)
	if len(a.Renglones) != 3 {
		t.Errorf("auditoría con tope: %+v", a)
	}
}

// arrancadorConNotas es una oficina falsa que contesta como el visor a /api/notes y cuenta las veces.
type arrancadorConNotas struct{ pedidos atomic.Int32 }

func (a *arrancadorConNotas) Arrancar(o edificio.Oficina, secreto string) (edificio.Proceso, error) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Cogo-Secreto") != secreto {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/notes" {
			a.pedidos.Add(1)
			fmt.Fprint(w, `{"notes":[],"total":6,"facets":{"colors":[{"name":"green","count":4},{"name":"yellow","count":1},{"name":"red","count":1}]}}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	return &procFalso{srv: srv, termino: make(chan struct{})}, nil
}

func hallConArrancador(t *testing.T, arr edificio.Arrancador, opt edificio.OpcionesEncargado) *edificioDePrueba {
	t.Helper()
	e := nuevoEdificio(t, opt)
	enc := edificio.NuevoEncargado(arr, opt)
	t.Cleanup(enc.ApagarTodas)
	p := nuevaPorteria(opcionesPorteria{Edificio: e.ed, Encargado: enc, Raiz: raizTest,
		Persona: func(r *http.Request) (string, bool) { c := r.Header.Get("X-Prueba-Persona"); return c, c != "" }})
	e.enc, e.h = enc, securityHeaders(p, false)
	return e
}

func TestSemaforoSoloSiLaOficinaEstaPrendida(t *testing.T) {
	arr := &arrancadorConNotas{}
	e := hallConArrancador(t, arr, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	type respuesta struct {
		Oficina struct {
			Prendida bool
			Semaforo *struct {
				Colores map[string]int
				Total   int
			}
		}
	}
	ver := func() respuesta {
		rec := e.api("GET", "oficinas/ana", "", "ana@x.com")
		quiero(t, rec, 200)
		var r respuesta
		decodificar(t, rec, &r)
		return r
	}
	// Apagada y sin nada visto: el hall no la prende para preguntarle.
	if r := ver(); r.Oficina.Prendida || r.Oficina.Semaforo != nil || arr.pedidos.Load() != 0 {
		t.Fatalf("apagada: %+v (pedidos %d)", r, arr.pedidos.Load())
	}
	if p, _ := e.enc.Estado("ana"); p {
		t.Fatal("mirar el hall no prende oficinas")
	}
	// Prendida (alguien la usa): ahora sí se le pregunta.
	_, _, soltar, err := e.enc.Usar(t.Context(), edificio.Oficina{ID: "ana", Carpeta: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	soltar()
	r := ver()
	if !r.Oficina.Prendida || r.Oficina.Semaforo == nil || r.Oficina.Semaforo.Colores["green"] != 4 || r.Oficina.Semaforo.Total != 6 {
		t.Fatalf("prendida: %+v", r)
	}
	if arr.pedidos.Load() != 1 {
		t.Fatalf("pedidos: %d", arr.pedidos.Load())
	}
	// Apagada de nuevo: queda el último que se vio y no se pregunta más.
	e.enc.Apagar("ana")
	r = ver()
	if r.Oficina.Prendida || r.Oficina.Semaforo == nil || r.Oficina.Semaforo.Colores["red"] != 1 || arr.pedidos.Load() != 1 {
		t.Fatalf("apagada con memoria: %+v (pedidos %d)", r, arr.pedidos.Load())
	}
	// Una oficina que no contesta a tiempo no cuelga el hall: queda el último visto.
	arr2 := &arrancadorLento{}
	e2 := hallConArrancador(t, arr2, edificio.OpcionesEncargado{})
	e2.agregar(t, "bea@x.com")
	_, _, soltar, err = e2.enc.Usar(t.Context(), edificio.Oficina{ID: "bea", Carpeta: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	soltar()
	t0 := time.Now()
	quiero(t, e2.api("GET", "yo", "", "bea@x.com"), 200)
	if d := time.Since(t0); d > 4*time.Second {
		t.Errorf("el hall esperó %v a una oficina lenta", d)
	}
	arr2.libre()
}

type arrancadorLento struct{ cierra chan struct{} }

func (a *arrancadorLento) libre() {
	if a.cierra != nil {
		close(a.cierra)
	}
}

func (a *arrancadorLento) Arrancar(o edificio.Oficina, secreto string) (edificio.Proceso, error) {
	a.cierra = make(chan struct{})
	cierra := a.cierra
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-cierra:
		case <-r.Context().Done():
		}
	}))
	return &procFalso{srv: srv, termino: make(chan struct{})}, nil
}

type relojDeTest struct{ t atomic.Int64 }

func (r *relojDeTest) ahora() time.Time { return time.Unix(0, r.t.Load()) }
func (r *relojDeTest) suma(d time.Duration) {
	r.t.Add(int64(d))
}

func TestSiemprePrendidaLeAvisaAlEncargado(t *testing.T) {
	r := &relojDeTest{}
	r.t.Store(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixNano())
	e := hallConArrancador(t, &arrancadorConNotas{}, edificio.OpcionesEncargado{Ahora: r.ahora})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	o, _ := e.ed.Oficina(casa)
	_, _, soltar, err := e.enc.Usar(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	soltar()
	quiero(t, e.api("POST", "oficinas/"+casa+"/siempre-prendida", `{"si":true}`, "ana@x.com"), 200)
	if o, _ := e.ed.Oficina(casa); !o.SiemprePrendida {
		t.Fatal("tenía que quedar marcada")
	}
	time.Sleep(50 * time.Millisecond) // deja que termine el prender en segundo plano
	r.suma(3 * time.Hour)
	e.enc.Revisar()
	if p, _ := e.enc.Estado(casa); !p {
		t.Fatal("marcada siempre prendida con la oficina ya prendida, el encargado no la tiene que apagar por quieta")
	}
	quiero(t, e.api("POST", "oficinas/"+casa+"/siempre-prendida", `{"si":false}`, "ana@x.com"), 200)
	r.suma(time.Hour)
	e.enc.Revisar()
	if p, _ := e.enc.Estado(casa); p {
		t.Fatal("desmarcada y quieta, se apaga")
	}
}

func TestReintentarLaOficinaConProblemas(t *testing.T) {
	arr := &arrancadorFalso{falla: errors.New("no arranca")}
	e := hallConArrancador(t, arr, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "bea@x.com")
	o, _ := e.ed.Oficina(casa)
	for i := 0; i < 3; i++ {
		_, _, _, _ = e.enc.Usar(t.Context(), o)
	}
	var d struct {
		Oficina struct {
			ConProblemas bool `json:"con_problemas"`
		}
	}
	rec := e.api("GET", "oficinas/"+casa, "", "ana@x.com")
	decodificar(t, rec, &d)
	if !d.Oficina.ConProblemas {
		t.Fatalf("tres caídas seguidas: con problemas: %s", rec.Body.String())
	}
	quiero(t, e.api("POST", "oficinas/"+casa+"/reintentar", `{}`, "bea@x.com"), 403)
	quiero(t, e.api("POST", "oficinas/"+casa+"/reintentar", `{}`, "ana@x.com"), 200)
	rec = e.api("GET", "oficinas/"+casa, "", "ana@x.com")
	decodificar(t, rec, &d)
	if d.Oficina.ConProblemas {
		t.Fatal("después de reintentar ya no está con problemas")
	}
}

func TestElHallYSusArchivos(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	rec := e.pedido("GET", "/edificio/", "")
	quiero(t, rec, 200)
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("tipo: %q", rec.Header().Get("Content-Type"))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("el hall tiene que llevar una política sin código en línea: %q", csp)
	}
	for _, ruta := range []string{"/edificio/hall.js", "/edificio/hall.css", "/edificio/escriba-ui.css", "/edificio/fonts.css", "/edificio/cogo.svg", "/edificio/vendor/fonts/inter-var-latin.woff2"} {
		if rec := e.pedido("GET", ruta, ""); rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("%s: %d", ruta, rec.Code)
		}
	}
	if c := e.pedido("GET", "/edificio/app.js", "").Code; c != 404 {
		t.Errorf("sólo sale lo del hall y lo compartido, no el visor: %d", c)
	}
	if c := e.pedido("GET", "/edificio/vendor/fonts/../../app.js", "").Code; c != 404 {
		t.Errorf("trampa: %d", c)
	}
	if c := e.pedido("POST", "/edificio/", "").Code; c != 405 {
		t.Errorf("POST al hall: %d", c)
	}
	if rec := e.pedido("GET", "/edificio", ""); rec.Code != 301 || rec.Header().Get("Location") != "/edificio/" {
		t.Errorf("/edificio: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Al volver de Lockatus se cae en «/»: eso es el hall.
	if rec := e.pedido("GET", "/", ""); rec.Code != 302 || rec.Header().Get("Location") != "/edificio/" {
		t.Errorf("/: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Una oficina sigue sin colgar de las rutas del hall.
	if c := e.pedido("GET", "/otra-cosa", "").Code; c != 404 {
		t.Errorf("otra ruta: %d", c)
	}
}

// Proponer un vínculo no sirve para averiguar cómo se llama una oficina ajena: hasta que la otra punta acepta,
// de ella se ve sólo la dirección que se escribió; y una que no existe da el mismo error en castellano.
func TestVinculoNoDelataElNombreDeLaOtraOficinaHastaQueAcepta(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa Secreta de Ana", "")
	taller := e.compartida(t, "bea@x.com", "Taller", "")
	rec := e.api("POST", "oficinas/"+taller+"/vinculos", `{"hacia":"`+casa+`"}`, "bea@x.com")
	quiero(t, rec, 201)
	if strings.Contains(rec.Body.String(), "Secreta") {
		t.Fatalf("la respuesta no puede traer el nombre de la otra oficina: %s", rec.Body.String())
	}
	rec = e.api("GET", "oficinas/"+taller+"/vinculos", "", "bea@x.com")
	if strings.Contains(rec.Body.String(), "Secreta") {
		t.Fatalf("la lista tampoco: %s", rec.Body.String())
	}
	// La otra punta sí ve quién se lo propone.
	rec = e.api("GET", "oficinas/"+casa+"/vinculos", "", "ana@x.com")
	if !strings.Contains(rec.Body.String(), "Taller") {
		t.Fatalf("Ana ve de quién viene la propuesta: %s", rec.Body.String())
	}
	rec = e.api("POST", "oficinas/"+taller+"/vinculos", `{"hacia":"no-hay-tal"}`, "bea@x.com")
	quiero(t, rec, 404)
	if !strings.Contains(rec.Body.String(), "No encontramos") {
		t.Fatalf("error en castellano: %s", rec.Body.String())
	}
}

// Lo que hace la raíz queda anotado como de la raíz, después de que salió bien; lo que falla no deja renglón.
func TestAuditoriaDeLaRaizSeAnotaDespuesDelExito(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	quiero(t, e.apiRaiz("POST", "personas", `{"correo":"no-es-correo"}`), 400)
	quiero(t, e.apiRaiz("POST", "personas", `{"correo":"ana@x.com","nombre":"Ana"}`), 201)
	quiero(t, e.apiRaiz("POST", "oficinas/diego/reintentar", `{}`), 200)
	r, err := e.ed.Auditoria(50)
	if err != nil {
		t.Fatal(err)
	}
	var agregar, reintentar, malas int
	for _, x := range r {
		switch x.Que {
		case "hall.raiz.persona.agregar":
			agregar++
			if !strings.HasPrefix(x.Quien, "raíz (como ") || x.A != "ana@x.com" {
				t.Errorf("tiene que leerse que fue la raíz: %+v", x)
			}
		case "hall.raiz.reintentar":
			reintentar++
		}
		if strings.Contains(x.A, "no-es-correo") {
			malas++
		}
	}
	if agregar != 1 || reintentar != 1 || malas != 0 {
		t.Fatalf("renglones de la raíz: agregar=%d reintentar=%d de lo fallido=%d (%+v)", agregar, reintentar, malas, r)
	}
}

// El tope de pedidos por IP también le contesta al hall en JSON y en castellano.
func TestLimiteDelHallContestaEnJSON(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	var rec *httptest.ResponseRecorder
	for i := 0; i < 200; i++ {
		rec = e.api("GET", "yo", "", "diego@x.com")
		if rec.Code == http.StatusTooManyRequests {
			break
		}
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatal("tenía que llegar al tope")
	}
	var b struct{ Error string }
	decodificar(t, rec, &b)
	if !strings.Contains(b.Error, "muchos pedidos") || !strings.Contains(rec.Header().Get("Content-Type"), "json") {
		t.Fatalf("esperaba JSON en castellano: %q %s", rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

// Cortar, rechazar o cerrar no deja ver el nombre de una oficina ajena que nunca aceptó; si llegó a estar activo, sí.
func TestVinculoCortadoNoDelataElNombre(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa Secreta de Ana", "")
	taller := e.compartida(t, "bea@x.com", "Taller", "")
	ver := func() string { return e.api("GET", "oficinas/"+taller+"/vinculos", "", "bea@x.com").Body.String() }
	proponer := func() string {
		rec := e.api("POST", "oficinas/"+taller+"/vinculos", `{"hacia":"`+casa+`"}`, "bea@x.com")
		quiero(t, rec, 201)
		var v struct{ ID string }
		decodificar(t, rec, &v)
		return v.ID
	}
	// (a) propone, corta su propia propuesta.
	id := proponer()
	quiero(t, e.api("POST", "vinculos/"+id+"/cortar", `{}`, "bea@x.com"), 200)
	if strings.Contains(ver(), "Secreta") {
		t.Fatalf("cortada la propia propuesta: %s", ver())
	}
	// (b) propone, la otra rechaza.
	id = proponer()
	quiero(t, e.api("POST", "vinculos/"+id+"/responder", `{"acepta":false}`, "ana@x.com"), 200)
	if strings.Contains(ver(), "Secreta") {
		t.Fatalf("rechazada: %s", ver())
	}
	// (c) propone, acepta, corta: ya la conoció.
	id = proponer()
	quiero(t, e.api("POST", "vinculos/"+id+"/responder", `{"acepta":true}`, "ana@x.com"), 200)
	quiero(t, e.api("POST", "vinculos/"+id+"/cortar", `{}`, "bea@x.com"), 200)
	if !strings.Contains(ver(), "Secreta") {
		t.Fatalf("aceptado y cortado: ya conoció el nombre: %s", ver())
	}
}

// agenteVista es lo que el hall lee de cada llave.
type agenteVista struct {
	ID                string   `json:"id"`
	Nombre            string   `json:"nombre"`
	Programa          string   `json:"programa"`
	ProgramaLegible   string   `json:"programa_legible"`
	Rol               string   `json:"rol"`
	Afuera            bool     `json:"afuera"`
	UltimaHerramienta string   `json:"ultima_herramienta"`
	Estado            string   `json:"estado"`
	Escribiendo       bool     `json:"escribiendo"`
	Alcance           []string `json:"alcance"`
}

func listaAgentes(t *testing.T, e *edificioDePrueba, casa, persona string) []agenteVista {
	t.Helper()
	rec := e.api("GET", "oficinas/"+casa+"/llaves", "", persona)
	quiero(t, rec, 200)
	var lista struct{ Llaves []agenteVista }
	decodificar(t, rec, &lista)
	return lista.Llaves
}

func TestHallLlavesTraeEstadoYPrograma(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.ed.HerramientasDeLectura(herramientasDeLecturaMCP())
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	_, activa, _ := e.ed.CrearLlave("ana@x.com", casa, "notebook", edificio.OpcionesLlave{Rol: edificio.RolExperto})
	_, quieta, _ := e.ed.CrearLlave("ana@x.com", casa, "escritorio", edificio.OpcionesLlave{})
	e.ed.AnotarUso(activa.ID, "claude-code/2.1", "capture")

	porID := map[string]agenteVista{}
	for _, l := range listaAgentes(t, e, casa, "ana@x.com") {
		porID[l.ID] = l
	}
	a, q := porID[activa.ID], porID[quieta.ID]
	if a.Estado != "activo" || !a.Escribiendo || a.UltimaHerramienta != "capture" || a.Rol != "experto" ||
		a.Programa != "claude-code/2.1" || a.ProgramaLegible != "Claude Code" || a.Afuera {
		t.Errorf("activa: %+v", a)
	}
	if q.Estado != "nunca" || q.Escribiendo || q.Rol != "" || q.Programa != "" {
		t.Errorf("sin uso: %+v", q)
	}
}

func TestHallPatchLlaveTitular(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	_, l, _ := e.ed.CrearLlave("ana@x.com", casa, "k", edificio.OpcionesLlave{Afuera: true})
	rec := e.api("PATCH", "oficinas/"+casa+"/llaves/"+l.ID, `{"rol":"secretaria","afuera":false,"alcance":["recall"]}`, "ana@x.com")
	quiero(t, rec, 200)
	var v struct{ Llave agenteVista }
	decodificar(t, rec, &v)
	if v.Llave.Rol != "secretaria" || v.Llave.Afuera || len(v.Llave.Alcance) != 1 {
		t.Fatalf("respuesta: %+v", v.Llave)
	}
	got := listaAgentes(t, e, casa, "ana@x.com")[0]
	if got.Rol != "secretaria" || got.Afuera || len(got.Alcance) != 1 {
		t.Fatalf("no quedó: %+v", got)
	}
	// Un rol que no existe es un 400 con su texto, no un 500.
	rec = e.api("PATCH", "oficinas/"+casa+"/llaves/"+l.ID, `{"rol":"jefe"}`, "ana@x.com")
	quiero(t, rec, 400)
	if !strings.Contains(rec.Body.String(), "rol") {
		t.Errorf("mensaje poco claro: %s", rec.Body.String())
	}
	quiero(t, e.api("PATCH", "oficinas/"+casa+"/llaves/lk_nada", `{"rol":"experto"}`, "ana@x.com"), 404)
	quiero(t, e.api("GET", "oficinas/"+casa+"/llaves/"+l.ID, "", "ana@x.com"), 405)
}

func TestHallPatchLlaveMiembro403(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "bea@x.com")
	_, l, _ := e.ed.CrearLlave("bea@x.com", casa, "de-bea", edificio.OpcionesLlave{})
	quiero(t, e.api("PATCH", "oficinas/"+casa+"/llaves/"+l.ID, `{"rol":"experto","afuera":false}`, "bea@x.com"), 403)
	for _, x := range e.ed.LlavesDe(casa) {
		if x.ID == l.ID && (x.Rol != "" || !x.Afuera) {
			t.Fatalf("la miembro no puede cambiarla: %+v", x)
		}
	}
}

func TestHallPatchLlaveRaiz403(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	_, l, _ := e.ed.CrearLlave("ana@x.com", casa, "k", edificio.OpcionesLlave{})
	quiero(t, e.apiRaiz("PATCH", "oficinas/"+casa+"/llaves/"+l.ID, `{"rol":"experto"}`), 403)
}

func TestHallCrearLlaveMiembroIgnoraRol(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	e.agregar(t, "bea@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "bea@x.com")
	rec := e.api("POST", "oficinas/"+casa+"/llaves", `{"nombre":"de-bea","rol":"secretaria","afuera":false}`, "bea@x.com")
	quiero(t, rec, 201)
	var v struct{ Llave agenteVista }
	decodificar(t, rec, &v)
	if v.Llave.Rol != "" || !v.Llave.Afuera {
		t.Fatalf("la llave de una miembro nace sin rol y de afuera: %+v", v.Llave)
	}
}

func TestHallCrearLlaveTitularNaceDeAfueraPorDefecto(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	var v struct{ Llave agenteVista }
	rec := e.api("POST", "oficinas/"+casa+"/llaves", `{"nombre":"sin-decir"}`, "ana@x.com")
	quiero(t, rec, 201)
	decodificar(t, rec, &v)
	if v.Llave.Rol != "" || !v.Llave.Afuera {
		t.Fatalf("sin decir nada: sin rol y de afuera: %+v", v.Llave)
	}
	rec = e.api("POST", "oficinas/"+casa+"/llaves", `{"nombre":"de-casa","rol":"experto","afuera":false}`, "ana@x.com")
	quiero(t, rec, 201)
	decodificar(t, rec, &v)
	if v.Llave.Rol != "experto" || v.Llave.Afuera {
		t.Fatalf("lo que eligió la titular: %+v", v.Llave)
	}
	quiero(t, e.api("POST", "oficinas/"+casa+"/llaves", `{"nombre":"mal","rol":"jefe"}`, "ana@x.com"), 400)
}
