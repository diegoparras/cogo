package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/afuera"
	"github.com/diegoparras/cogo/internal/huella"
)

// pedirHuellas pide a la API de memorias; las escrituras van como JSON.
func pedirHuellas(t *testing.T, mux *http.ServeMux, metodo, ruta, cuerpo string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
	if metodo != "GET" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func memoriasDe(t *testing.T, mux *http.ServeMux) []memoriaVista {
	t.Helper()
	cod, cuerpo := pedirHuellas(t, mux, "GET", "/api/huellas", "")
	var out struct{ Memorias []memoriaVista }
	if cod != 200 || json.Unmarshal([]byte(cuerpo), &out) != nil || out.Memorias == nil {
		t.Fatalf("GET: %d %s", cod, cuerpo)
	}
	return out.Memorias
}

func TestMemoriasConectadas(t *testing.T) {
	t.Setenv("COGO_HUELLAS_LOCAL", "1")
	memoria := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tk-muy-secreto" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"existe":false,"de_diego":false}`)
	}))
	defer memoria.Close()

	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	if m := memoriasDe(t, mux); len(m) != 0 {
		t.Fatalf("vacío: %v", m)
	}
	h := huella.Huella{Accion: "nacer", ID: "nota:1", Fecha: "2026-06-01", Origen: "human", Tipo: "nota"}
	ajena := h
	ajena.ID, ajena.Origen = "nota:2", "agent"
	if _, _, err := huella.Compartido(s.dir).Anotar("token:secretaria", []huella.Huella{h, ajena}); err != nil {
		t.Fatal(err)
	}
	m := memoriasDe(t, mux)
	quiero := memoriaVista{Llave: "token:secretaria", Nombre: "secretaria", Cuenta: huella.Cuenta{Total: 2, Amarillo: 1, SinColor: 1}}
	if len(m) != 1 || m[0] != quiero {
		t.Fatalf("con huellas: %+v", m)
	}

	// Conectar: con el nombre como aparece en el hall alcanza.
	var vistas []string
	poner := func(llave, token string) {
		t.Helper()
		cod, cuerpo := pedirHuellas(t, mux, "PUT", "/api/huellas/fuente",
			fmt.Sprintf(`{"llave":%q,"direccion":%q,"token":%q}`, llave, memoria.URL, token))
		vistas = append(vistas, cuerpo)
		if cod != 200 {
			t.Fatalf("PUT: %d %s", cod, cuerpo)
		}
	}
	probar := func(llave string) (int, string) {
		cod, cuerpo := pedirHuellas(t, mux, "POST", "/api/huellas/probar", fmt.Sprintf(`{"llave":%q}`, llave))
		vistas = append(vistas, cuerpo)
		return cod, cuerpo
	}
	poner("secretaria", "tk-equivocado")
	if cod, cuerpo := probar("token:secretaria"); cod == 200 || !strings.Contains(cuerpo, "token") {
		t.Errorf("con otro token: %d %s", cod, cuerpo)
	}
	poner("token:secretaria", "tk-muy-secreto")
	if cod, cuerpo := probar("secretaria"); cod != 200 {
		t.Errorf("probar: %d %s", cod, cuerpo)
	}
	poner("token:otra", "tk-muy-secreto")
	m = memoriasDe(t, mux)
	if len(m) != 2 || m[0].Llave != "token:otra" || !m[0].Conectada || m[0].Total != 0 || m[0].Ultima != "" ||
		!m[1].Conectada || m[1].Ultima == "" {
		t.Fatalf("conectadas: %+v", m)
	}
	_, cuerpo := pedirHuellas(t, mux, "GET", "/api/huellas", "")
	for _, c := range append(vistas, cuerpo) {
		if strings.Contains(c, "secreto") || strings.Contains(c, "equivocado") || strings.Contains(c, memoria.URL) {
			t.Errorf("sale el token o la dirección: %s", c)
		}
	}

	if cod, cuerpo := pedirHuellas(t, mux, "DELETE", "/api/huellas/fuente", `{"llave":"otra"}`); cod != 200 {
		t.Fatalf("DELETE: %d %s", cod, cuerpo)
	}
	if m := memoriasDe(t, mux); len(m) != 1 {
		t.Fatalf("quedó la desconectada: %+v", m)
	}
}

func TestMemoriasUnaDeAfueraNoCuentaVerdes(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	l := huella.Compartido(s.dir)
	h := huella.Huella{Accion: "nacer", ID: "nota:1", Fecha: "2026-06-01", Origen: "human", Tipo: "nota", Prueba: "secretaria://evidencia/correo:1"}
	if _, _, err := l.Anotar("token:x", []huella.Huella{h}); err != nil {
		t.Fatal(err)
	}
	if err := l.AnotarPrueba("token:x", "correo:1", huella.Prueba{Existe: true, DeLaPersona: true}); err != nil {
		t.Fatal(err)
	}
	if m := memoriasDe(t, mux); m[0].Verde != 1 {
		t.Fatalf("de la casa: %+v", m)
	}
	if err := afuera.Anotar(s.dir, "token:x", true); err != nil {
		t.Fatal(err)
	}
	if m := memoriasDe(t, mux); m[0].Verde != 0 || m[0].Amarillo != 1 {
		t.Fatalf("de afuera: %+v", m)
	}
}

func TestMemoriasPedidosMalos(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	casos := []struct {
		metodo, ruta, cuerpo string
		quiero               int
	}{
		{"POST", "/api/huellas", `{}`, 405},
		{"POST", "/api/huellas/fuente", `{}`, 405},
		{"GET", "/api/huellas/probar", "", 405},
		{"PUT", "/api/huellas/fuente", `{"llave":"","direccion":"https://memoria.ejemplo.test","token":"t"}`, 400},
		{"PUT", "/api/huellas/fuente", `{"llave":"a","direccion":"http://memoria.ejemplo.test","token":"t"}`, 400},
		{"PUT", "/api/huellas/fuente", `{"llave":"a","direccion":"https://memoria.ejemplo.test","token":""}`, 400},
		{"PUT", "/api/huellas/fuente", `{"llave":"a","otra":1}`, 400},
		{"POST", "/api/huellas/probar", `{"llave":"nadie"}`, 400},
	}
	for _, c := range casos {
		cod, cuerpo := pedirHuellas(t, mux, c.metodo, c.ruta, c.cuerpo)
		if cod != c.quiero || strings.Contains(cuerpo, "ejemplo.test") {
			t.Errorf("%s %s %s: %d %s", c.metodo, c.ruta, c.cuerpo, cod, cuerpo)
		}
	}
	// Sin Content-Type JSON no escribe: un formulario de otro sitio no puede mandarlo.
	req := httptest.NewRequest("PUT", "/api/huellas/fuente", strings.NewReader(`{"llave":"a","direccion":"https://memoria.ejemplo.test","token":"t"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain dio %d", rec.Code)
	}
}

func TestMemoriasEnElVisor(t *testing.T) {
	js := appJS(t)
	ini := strings.Index(js, "// ---------- memorias conectadas ----------")
	fin := strings.Index(js, "// ---------- fin de memorias conectadas ----------")
	if ini < 0 || fin < ini {
		t.Fatal("la sección de memorias tiene que estar entre sus dos marcas")
	}
	sec := js[ini:fin]
	for _, malo := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval("} {
		if strings.Contains(sec, malo) {
			t.Errorf("memorias usa %s", malo)
		}
	}
	html, err := assetsFS.ReadFile("assets/index.html")
	if err != nil || !strings.Contains(string(html), "Mostrar u ocultar el token") {
		t.Error("el token se tiene que poder mostrar u ocultar")
	}
	for _, quiero := range []string{`filasGuardadas("memorias")`, "paginador(MEM_VISTA"} {
		if !strings.Contains(sec, quiero) {
			t.Errorf("a la sección le falta %s", quiero)
		}
	}
}
