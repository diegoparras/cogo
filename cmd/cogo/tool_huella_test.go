package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/edificio"
	"github.com/diegoparras/cogo/internal/huella"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func unaHuella(id string) map[string]any {
	return map[string]any{"accion": "nacer", "id": id, "fecha": "2026-05-30", "origen": "human", "tipo": "nota"}
}

// datos llama a una herramienta de huellas y devuelve su structuredContent.
func (o *oficinaDeEncargos) datos(q quienEs, herramienta string, args map[string]any) (string, string) {
	o.t.Helper()
	txt, datos, esErr := o.llamarDatos(q, herramienta, args)
	if esErr {
		o.t.Fatalf("%s: %s", herramienta, txt)
	}
	return txt, string(datos)
}

func (o *oficinaDeEncargos) razon(q quienEs, id string) string {
	o.t.Helper()
	_, d := o.datos(q, "estado", map[string]any{"ids": []string{id}})
	var out struct{ Huellas []huella.Estado }
	if err := json.Unmarshal([]byte(d), &out); err != nil || len(out.Huellas) != 1 {
		o.t.Fatalf("estado: %v %s", err, d)
	}
	return out.Huellas[0].Razon
}

func TestHuellaContrato(t *testing.T) {
	o := nuevaOficinaDeEncargos(t)
	mala := unaHuella("nota:2")
	mala["tipo"] = "un texto cualquiera"
	txt, d := o.datos(ana, "huella", map[string]any{"huellas": []any{unaHuella("nota:1"), mala}})
	if d != `{"guardadas":1,"rechazadas":[{"indice":1,"motivo":"forma"}]}` {
		t.Errorf("huella: %s", d)
	}
	if strings.Contains(txt, "\n") || strings.Contains(txt, "cualquiera") {
		t.Errorf("texto: %q", txt)
	}
	if _, d := o.datos(ana, "huella", map[string]any{"huellas": []any{unaHuella("nota:1")}}); d != `{"guardadas":1,"rechazadas":[]}` {
		t.Errorf("repetida: %s", d)
	}
	txt, d = o.datos(ana, "estado", map[string]any{"ids": []string{"nota:no", "nota:1"}})
	if d != `{"huellas":[{"id":"nota:no","conocida":false},{"id":"nota:1","conocida":true,"color":"yellow","razon":"sin_chequear","latente":false}]}` {
		t.Errorf("estado: %s", d)
	}
	if strings.Contains(txt, "\n") || txt == "" {
		t.Errorf("texto: %q", txt)
	}
	for herramienta, args := range map[string]map[string]any{
		"huella": {"huellas": []any{}},
		"estado": {"ids": make([]string, 101)},
	} {
		if tx, esErr := o.llamar(ana, herramienta, args); !esErr {
			t.Errorf("%s fuera del tope: %s", herramienta, tx)
		}
	}
	if _, d := o.datos(beto, "estado", map[string]any{"ids": []string{"nota:1"}}); !strings.Contains(d, `"conocida":false`) {
		t.Errorf("beto ve lo de ana: %s", d)
	}
}

func TestHuellaSoloLectura(t *testing.T) {
	o := nuevaOficinaDeEncargos(t)
	lector := quienEs{quien: "token:lector", soloLectura: true}
	if tx, esErr := o.llamar(lector, "huella", map[string]any{"huellas": []any{unaHuella("nota:1")}}); !esErr || !strings.HasPrefix(tx, "FORBIDDEN") {
		t.Errorf("escribió: %s", tx)
	}
	o.datos(lector, "estado", map[string]any{"ids": []string{"nota:1"}})
}

func TestHuellaSinLaHerramientaEnElAlcance(t *testing.T) {
	e := nuevoEdificio(t, edificio.OpcionesEncargado{})
	e.agregar(t, "ana@x.com")
	casa := e.compartida(t, "ana@x.com", "Casa", "")
	secreto, _, err := e.ed.CrearLlave("ana@x.com", casa, "memoria", edificio.OpcionesLlave{Alcance: []string{"estado"}})
	if err != nil {
		t.Fatal(err)
	}
	if r := e.pedido("POST", "/mcp", llamada("huella"), "Authorization", "Bearer "+secreto); r.Code != http.StatusForbidden {
		t.Errorf("sin huella en el alcance dio %d", r.Code)
	}
	vio(t, e.pedido("POST", "/mcp", llamada("estado"), "Authorization", "Bearer "+secreto))
}

func TestHuellaLlaveDeAfueraNuncaVerde(t *testing.T) {
	t.Setenv("COGO_HUELLAS_LOCAL", "1")
	memoria := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"existe":true,"de_diego":true,"limpio":true,"fecha":"2026-05-30","tipo":"correo"}`)
	}))
	defer memoria.Close()
	o := nuevaOficinaDeEncargos(t)
	for q, quiero := range map[quienEs]string{ana: "comprobada", secre: "llave_de_afuera"} {
		if err := huella.PonerFuente(o.dir, q.quien, huella.Fuente{Direccion: memoria.URL, Token: "tk"}); err != nil {
			t.Fatal(err)
		}
		h := unaHuella("nota:1")
		h["prueba"] = "secretaria://evidencia/correo:1"
		o.datos(q, "huella", map[string]any{"huellas": []any{h}})
		var razon string
		for i := 0; i < 500; i++ { // la comprobación corre por detrás
			if razon = o.razon(q, "nota:1"); razon != "sin_chequear" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if razon != quiero {
			t.Errorf("%s: %s, quería %s", q.quien, razon, quiero)
		}
	}
}

func TestHuellaNoEntraEnLasNotas(t *testing.T) {
	o := nuevaOficinaDeEncargos(t)
	if tx, esErr := o.llamar(ana, "capture", map[string]any{"type": "bug", "body": "Claim: the importer drops rows"}); esErr {
		t.Fatal(tx)
	}
	hora := regexp.MustCompile(`\d{4}-\d\d-\d\dT[\d:.]+Z`)
	foto := func() map[string]string {
		out := map[string]string{}
		for herramienta, args := range map[string]map[string]any{"pack": {"query": "importer"}, "search": {"query": "importer"}, "recall": {}} {
			tx, esErr := o.llamar(beto, herramienta, args)
			if esErr {
				t.Fatalf("%s: %s", herramienta, tx)
			}
			out[herramienta] = hora.ReplaceAllString(tx, "")
		}
		req := httptest.NewRequest("GET", "/api/notes", nil)
		req.Header.Set(auth.HdrSecreto, secretoDetras)
		req.Header.Set(auth.HdrQuien, "user:ana@x.com")
		rec := httptest.NewRecorder()
		o.h.ServeHTTP(rec, req)
		out["/api/notes"] = rec.Body.String()
		return out
	}
	antes := foto()
	// Van directo al libro: por el MCP, además, cambiaría el aviso de quién más está trabajando.
	for i := range 10 {
		var hs []huella.Huella
		for k := range 100 {
			hs = append(hs, huella.Huella{Accion: "nacer", ID: fmt.Sprintf("nota:%d", i*100+k), Fecha: "2026-05-30", Origen: "human", Tipo: "nota"})
		}
		if _, _, err := huella.Compartido(o.dir).Anotar(beto.quien, hs); err != nil {
			t.Fatal(err)
		}
	}
	for k, despues := range foto() {
		if despues != antes[k] {
			t.Errorf("%s cambió:\n%s\n---\n%s", k, antes[k], despues)
		}
	}
}

func TestHuellaLaAuditoriaNoGuardaIds(t *testing.T) {
	o := nuevaOficinaDeEncargos(t)
	if err := os.MkdirAll(filepath.Join(o.dir, ".cogo"), 0o755); err != nil { // en una oficina de verdad ya está
		t.Fatal(err)
	}
	o.datos(ana, "huella", map[string]any{"huellas": []any{unaHuella("nota:secreta1")}})
	o.datos(ana, "estado", map[string]any{"ids": []string{"nota:secreta1"}})
	// Un argumento de más se rechaza, pero tampoco se anota.
	o.llamar(ana, "estado", map[string]any{"ids": []string{"nota:secreta1"}, "id": "nota:secreta1"})
	b, err := os.ReadFile(filepath.Join(o.dir, ".cogo", "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"huella"`) || !strings.Contains(s, "token:ana") || strings.Contains(s, "secreta") {
		t.Errorf("auditoría: %s", s)
	}
}

func TestHuellaPorStdioEsRoot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	clientT, serverT := mcp.NewInMemoryTransports()
	srv := newMCPServer(dir) // sin portería también están
	go func() { _ = srv.Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "huella", Arguments: map[string]any{"huellas": []any{unaHuella("nota:1")}}})
	if err != nil || res.IsError {
		t.Fatalf("%v %v", err, res)
	}
	if n := huella.Compartido(dir).Resumen(nil)["root"].Total; n != 1 {
		t.Fatalf("de root quedaron %d", n)
	}
}

// Las memorias conectadas son cosa de las titulares: ni una persona que no lo es ni una llave.
func TestMemoriasSoloTitular(t *testing.T) {
	o := nuevaOficinaDeEncargos(t)
	for _, c := range []struct {
		q      quienEs
		quiero int
	}{
		{quienEs{quien: "user:ana@x.com", titular: true}, 200},
		{quienEs{quien: "user:bea@x.com"}, 403},
		{ana, 403},
		{quienEs{quien: "token:lector", soloLectura: true}, 403},
	} {
		for _, metodo := range []string{"GET", "PUT", "DELETE"} {
			ruta, cuerpo := "/api/huellas", ""
			if metodo != "GET" {
				ruta, cuerpo = "/api/huellas/fuente", `{"llave":"a","direccion":"https://memoria.ejemplo.test","token":"t"}`
				if metodo == "DELETE" {
					cuerpo = `{"llave":"a"}`
				}
			}
			req := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
			req.Header.Set(auth.HdrSecreto, secretoDetras)
			req.Header.Set(auth.HdrQuien, c.q.quien)
			req.Header.Set(auth.HdrTitular, boolTexto(c.q.titular))
			req.Header.Set(auth.HdrSoloLectura, boolTexto(c.q.soloLectura))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			o.h.ServeHTTP(rec, req)
			if rec.Code != c.quiero {
				t.Errorf("%s %s como %s: %d %s", metodo, ruta, c.q.quien, rec.Code, rec.Body.String())
			}
		}
	}
}
