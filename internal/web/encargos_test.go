package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/encargo"
)

const (
	ana   = "user:ana@casa.com"
	diego = "user:diego@casa.com"
)

// oficinaDeEncargos monta el visor con la API de encargos prendida sobre un libro de la carpeta de prueba.
func oficinaDeEncargos(t *testing.T) (*http.ServeMux, *encargo.Libro) {
	t.Helper()
	s := testServer(t)
	libro := encargo.Abrir(s.dir, nil)
	s.UsarEncargos(func() *encargo.Libro { return libro })
	mux := http.NewServeMux()
	s.Mount(mux)
	return mux, libro
}

func pedirEncargos(mux http.Handler, quien string, titular bool, metodo, ruta string, cuerpo any) *httptest.ResponseRecorder {
	var rdr *bytes.Reader
	if cuerpo != nil {
		b, _ := json.Marshal(cuerpo)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(metodo, ruta, rdr)
	if metodo == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
	}
	r = r.WithContext(auth.ConPorteria(r.Context(), quien, false, titular, "", false))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

var agente = encargo.Actor{ID: "token:obrero", Rol: "experto"}

func TestAPIEncargosListaYCuentas(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	a, _ := libro.Crear(agente, encargo.NuevoEncargo{Titulo: "Armar el informe", Pedido: "con los números", Para: "rol:experto"})
	b, _ := libro.Crear(agente, encargo.NuevoEncargo{Titulo: "Revisar la agenda", Pedido: "lunes", Para: "token:otro"})
	if _, err := libro.Cancelar(agente, b.ID, "ya no"); err != nil {
		t.Fatal(err)
	}

	rec := pedirEncargos(mux, ana, false, "GET", "/api/encargos", nil)
	if rec.Code != 200 {
		t.Fatalf("lista: %d %s", rec.Code, rec.Body.String())
	}
	var r struct {
		Encargos []map[string]any `json:"encargos"`
		Cuentas  map[string]int   `json:"cuentas"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Encargos) != 2 || r.Cuentas["pedido"] != 1 || r.Cuentas["cancelado"] != 1 {
		t.Fatalf("encargos=%d cuentas=%v", len(r.Encargos), r.Cuentas)
	}
	for _, k := range []string{"id", "titulo", "de", "para", "dueno", "estado", "vueltas", "novedad"} {
		if _, ok := r.Encargos[0][k]; !ok {
			t.Errorf("falta el campo %q en la lista: %v", k, r.Encargos[0])
		}
	}

	// Filtrar por estado: la lista se achica, las cuentas siguen siendo las del conjunto sin filtrar por estado.
	rec = pedirEncargos(mux, ana, false, "GET", "/api/encargos?estado=cancelado", nil)
	json.Unmarshal(rec.Body.Bytes(), &r)
	if len(r.Encargos) != 1 || r.Cuentas["pedido"] != 1 {
		t.Fatalf("filtrada: encargos=%d cuentas=%v", len(r.Encargos), r.Cuentas)
	}
	// Texto y agente.
	rec = pedirEncargos(mux, ana, false, "GET", "/api/encargos?texto=INFORME", nil)
	json.Unmarshal(rec.Body.Bytes(), &r)
	if len(r.Encargos) != 1 || int(r.Encargos[0]["id"].(float64)) != a.ID {
		t.Fatalf("texto: %v", r.Encargos)
	}
	rec = pedirEncargos(mux, ana, false, "GET", "/api/encargos?agente=token:otro", nil)
	json.Unmarshal(rec.Body.Bytes(), &r)
	if len(r.Encargos) != 1 {
		t.Fatalf("agente: %v", r.Encargos)
	}
	if rec := pedirEncargos(mux, ana, false, "GET", "/api/encargos?que=cualquier-cosa", nil); rec.Code != 400 {
		t.Fatalf("que inválido: %d", rec.Code)
	}

	// Ver uno.
	rec = pedirEncargos(mux, ana, false, "GET", "/api/encargos/1", nil)
	var uno map[string]any
	json.Unmarshal(rec.Body.Bytes(), &uno)
	if rec.Code != 200 || uno["pedido"] != "con los números" || uno["historia"] == nil {
		t.Fatalf("ver: %d %v", rec.Code, uno)
	}
}

func TestAPIEncargosAprobarTitular(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	e, err := libro.Crear(encargo.Actor{ID: "token:sec", Rol: "secretaria"}, encargo.NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	if err != nil || e.Estado != encargo.EsperaOK {
		t.Fatalf("preparación: %v %v", e.Estado, err)
	}
	rec := pedirEncargos(mux, diego, true, "POST", "/api/encargos/1/aprobar", map[string]any{})
	if rec.Code != 200 {
		t.Fatalf("aprobar: %d %s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got["estado"] != encargo.Pedido {
		t.Fatalf("estado = %v", got["estado"])
	}
	// Reasignar y liberar por titular.
	if rec := pedirEncargos(mux, diego, true, "POST", "/api/encargos/1/reasignar", map[string]any{"para": "token:otro"}); rec.Code != 200 {
		t.Fatalf("reasignar: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAPIEncargosAprobarMiembro403(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	libro.Crear(encargo.Actor{ID: "token:sec", Rol: "secretaria"}, encargo.NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	for _, accion := range []string{"aprobar", "rechazar", "liberar", "reasignar"} {
		rec := pedirEncargos(mux, ana, false, "POST", "/api/encargos/1/"+accion, map[string]any{"motivo": "no", "para": "token:x"})
		if rec.Code != 403 {
			t.Errorf("%s por un miembro: %d, quiero 403", accion, rec.Code)
		}
	}
	e, _ := libro.Ver(1)
	if e.Estado != encargo.EsperaOK {
		t.Fatalf("el encargo cambió: %s", e.Estado)
	}
}

func TestAPIEncargosRaiz403(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	libro.Crear(agente, encargo.NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	casos := []struct{ m, ruta string }{
		{"GET", "/api/encargos"}, {"GET", "/api/encargos/1"}, {"POST", "/api/encargos"},
		{"POST", "/api/encargos/1/comentar"}, {"POST", "/api/encargos/1/aprobar"}, {"POST", "/api/encargos/1/cancelar"},
	}
	for _, quien := range []string{"root", "", "token:obrero"} {
		for _, c := range casos {
			rec := pedirEncargos(mux, quien, true, c.m, c.ruta, map[string]any{"para": "cualquiera", "titulo": "x", "pedido": "y"})
			if rec.Code != 403 {
				t.Errorf("%q %s %s: %d, quiero 403", quien, c.m, c.ruta, rec.Code)
			}
		}
	}
}

func TestAPIEncargosComentarMiembro(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	libro.Crear(agente, encargo.NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	rec := pedirEncargos(mux, ana, false, "POST", "/api/encargos/1/comentar", map[string]any{"texto": "ojo con la fecha"})
	if rec.Code != 200 {
		t.Fatalf("comentar: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Hilo []struct{ Autor, Texto string } `json:"hilo"`
	}
	json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got.Hilo) != 1 || got.Hilo[0].Autor != ana || got.Hilo[0].Texto != "ojo con la fecha" {
		t.Fatalf("hilo: %+v", got.Hilo)
	}
	// Crear como persona: no espera OK, y el autor viene del contexto aunque el cuerpo diga otra cosa.
	rec = pedirEncargos(mux, ana, false, "POST", "/api/encargos", map[string]any{"titulo": "Preparar la reunión", "pedido": "agenda", "para": "rol:experto"})
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body.String())
	}
	e, _ := libro.Ver(2)
	if e.De != ana || e.Estado != encargo.Pedido {
		t.Fatalf("creado: de=%s estado=%s", e.De, e.Estado)
	}
	// Sin `para`: 400. Con un campo de más (quien): rechazado.
	if rec := pedirEncargos(mux, ana, false, "POST", "/api/encargos", map[string]any{"titulo": "x", "pedido": "y"}); rec.Code != 400 {
		t.Fatalf("sin para: %d", rec.Code)
	}
	if rec := pedirEncargos(mux, ana, false, "POST", "/api/encargos", map[string]any{"titulo": "x", "pedido": "y", "para": "cualquiera", "de": "token:falso"}); rec.Code != 400 {
		t.Fatalf("campo de más: %d", rec.Code)
	}
}

func TestAPIEncargosNoEnServeSuelto(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	for _, ruta := range []string{"/api/encargos", "/api/encargos/1"} {
		rec := pedirEncargos(mux, ana, false, "GET", ruta, nil)
		if rec.Code != 404 {
			t.Errorf("%s sin portería: %d, quiero 404", ruta, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("%s devolvió la página", ruta)
		}
	}
}

func TestAPIEncargosErroresEnCastellano(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	libro.Crear(agente, encargo.NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	libro.Cancelar(agente, 1, "ya no")
	casos := []struct {
		nombre, m, ruta string
		cuerpo          any
		codigo          int
	}{
		{"no existe", "GET", "/api/encargos/99", nil, 404},
		{"terminado", "POST", "/api/encargos/1/comentar", map[string]any{"texto": "hola"}, 409},
		{"inválido", "POST", "/api/encargos", map[string]any{"titulo": "", "pedido": "y", "para": "cualquiera"}, 400},
		{"acción rara", "POST", "/api/encargos/1/hackear", map[string]any{}, 404},
		{"id roto", "GET", "/api/encargos/abc", nil, 404},
	}
	for _, c := range casos {
		rec := pedirEncargos(mux, ana, false, c.m, c.ruta, c.cuerpo)
		if rec.Code != c.codigo {
			t.Errorf("%s: %d, quiero %d (%s)", c.nombre, rec.Code, c.codigo, rec.Body.String())
			continue
		}
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(rec.Body.Bytes(), &e)
		if e.Error == "" || strings.Contains(e.Error, "encargo:") {
			t.Errorf("%s: el mensaje no es para personas: %q", c.nombre, e.Error)
		}
	}

	// Traducción directa de los demás.
	desde := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	cod, msg := errorDeEncargoWeb(encargo.ErrYaTieneDueno{Dueno: "token:obrero", Desde: desde})
	if cod != 409 || !strings.Contains(msg, "token:obrero") || !strings.Contains(msg, "2026") {
		t.Errorf("ya tiene dueño: %d %q", cod, msg)
	}
	if cod, _ := errorDeEncargoWeb(encargo.ErrNoPuede); cod != 403 {
		t.Errorf("no puede: %d", cod)
	}
	cod, msg = errorDeEncargoWeb(errors.New("fallo interno /ruta/secreta con contenido"))
	if cod != 500 || strings.Contains(msg, "secreta") {
		t.Errorf("genérico: %d %q", cod, msg)
	}
}

func TestAPIEncargosDefensasDeEscritura(t *testing.T) {
	mux, libro := oficinaDeEncargos(t)
	libro.Crear(agente, encargo.NuevoEncargo{Titulo: "t", Pedido: "p", Para: "cualquiera"})
	hacer := func(mod func(*http.Request)) int {
		r := httptest.NewRequest("POST", "/api/encargos/1/comentar", strings.NewReader(`{"texto":"hola"}`))
		r.Header.Set("Content-Type", "application/json")
		mod(r)
		r = r.WithContext(auth.ConPorteria(r.Context(), ana, false, false, "", false))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec.Code
	}
	if c := hacer(func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); c != 403 {
		t.Errorf("otro sitio: %d", c)
	}
	if c := hacer(func(r *http.Request) { r.Header.Set("Origin", "https://malo.example") }); c != 403 {
		t.Errorf("origen ajeno: %d", c)
	}
	if c := hacer(func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }); c != 415 {
		t.Errorf("no es JSON: %d", c)
	}
	if c := hacer(func(r *http.Request) {}); c != 200 {
		t.Errorf("pedido normal: %d", c)
	}
	if rec := pedirEncargos(mux, ana, false, "DELETE", "/api/encargos/1", nil); rec.Code != 405 {
		t.Errorf("método: %d", rec.Code)
	}
}
