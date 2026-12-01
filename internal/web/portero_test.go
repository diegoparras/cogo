package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/portero"
)

type modeloDePrueba struct{ resp string }

func (modeloDePrueba) Available() bool { return true }
func (modeloDePrueba) Name() string    { return "prueba" }
func (m modeloDePrueba) Complete(context.Context, string) (string, error) {
	return m.resp, nil
}

const apiDeEjemplo = `{"openapi":"3.0.3","info":{"title":"tareas","version":"1"},"paths":{
 "/tareas":{"get":{"operationId":"list_tareas"},"post":{"operationId":"create_tarea"}},
 "/tareas/{id}":{"delete":{"operationId":"delete_tarea"}}}}`

func TestHerramientasDesdeElVisor(t *testing.T) {
	s := testServer(t)
	s.UsarPortero(portero.Abrir(s.dir), true, portero.OpcionesConfig{DireccionCOGO: "127.0.0.1:9100", ArchivoSecreto: "/v/.cogo/portero.secret", Vault: s.dir})
	mux := http.NewServeMux()
	s.Mount(mux)

	// Un servidor MCP: la dirección no puede traer una clave adentro.
	if rec := postJSON(mux, "/api/portero/servicio", `{"nombre":"github","direccion":"https://user:ghp_x@api.github.com/mcp"}`); rec.Code != 400 {
		t.Fatalf("una dirección con clave no entra: %d", rec.Code)
	}
	if rec := postJSON(mux, "/api/portero/servicio", `{"nombre":"github","direccion":"https://api.githubcopilot.com/mcp/"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "COGO_PORTERO_GITHUB_KEY") {
		t.Fatalf("entra, y dice en qué variable va la llave: %d %s", rec.Code, rec.Body)
	}

	// Una API convertida: se valida, se guarda solo del dueño y entra.
	if rec := postJSON(mux, "/api/portero/api", `{"nombre":"tareas","direccion":"https://tareas.example.com","esquema":"{\"openapi\":\"3.0.0\",\"paths\":{\"/x\":{\"get\":{}}}}"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "operationId") {
		t.Fatalf("sin operationId no entra: %d %s", rec.Code, rec.Body)
	}
	cuerpo, _ := json.Marshal(map[string]string{"nombre": "tareas", "direccion": "https://tareas.example.com", "esquema": apiDeEjemplo})
	rec := postJSON(mux, "/api/portero/api", string(cuerpo))
	if rec.Code != 200 {
		t.Fatalf("api: %d %s", rec.Code, rec.Body)
	}
	var res struct {
		Operaciones []portero.Operacion `json:"operaciones"`
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	clases := map[string]string{}
	for _, o := range res.Operaciones {
		clases[o.Nombre] = o.Clase
	}
	if clases["list_tareas"] != "informative" || clases["create_tarea"] != "reversible" || clases["delete_tarea"] != "irreversible" {
		t.Fatalf("la clase sale del método: %v", clases)
	}
	if info, err := os.Stat(filepath.Join(s.dir, ".cogo", "apis", "tareas.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("la descripción queda guardada, solo del dueño: %v", err)
	}

	// La configuración del portero: los dos servicios, el guardrail que le
	// pregunta a COGO, failClosed, y ninguna llave escrita.
	t.Setenv("COGO_PORTERO_GITHUB_KEY", "ghp_no_tiene_que_aparecer")
	rec = httpGet(mux, "/api/portero/config")
	var cfg struct {
		Ok   bool   `json:"ok"`
		YAML string `json:"yaml"`
	}
	json.Unmarshal(rec.Body.Bytes(), &cfg)
	for _, quiero := range []string{"name: github", "name: tareas", "kind: remote", "failureMode: failClosed", "127.0.0.1:9100", "mcpGuardrails.cogo_llave_github", "tareas.json"} {
		if !strings.Contains(cfg.YAML, quiero) {
			t.Fatalf("falta %q en:\n%s", quiero, cfg.YAML)
		}
	}
	if strings.Contains(cfg.YAML, "ghp_no_tiene_que_aparecer") {
		t.Fatal("la llave no se escribe en la configuración")
	}

	// La vista: servicios con su llave puesta o no (nunca el valor).
	rec = httpGet(mux, "/api/portero")
	if strings.Contains(rec.Body.String(), "ghp_no_tiene") || !strings.Contains(rec.Body.String(), `"llave":true`) {
		t.Fatalf("dice que la llave está, sin mostrarla: %s", rec.Body)
	}
}

func TestBorradorDeUnaAPI(t *testing.T) {
	s := testServer(t)
	mux := http.NewServeMux()
	s.Mount(mux)
	pedido := `{"nombre":"tareas","direccion":"https://tareas.example.com","documentacion":"GET /tareas lista las tareas. DELETE /tareas/{id} borra una."}`
	s.provider = nil
	if rec := postJSON(mux, "/api/portero/borrador", pedido); rec.Code != http.StatusConflict {
		t.Fatalf("sin modelo, dice que hace falta uno: %d", rec.Code)
	}
	s.provider = modeloDePrueba{"```json\n" + apiDeEjemplo + "\n```"}
	rec := postJSON(mux, "/api/portero/borrador", pedido)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "delete_tarea") || strings.Contains(rec.Body.String(), "problema") {
		t.Fatalf("borrador: %d %s", rec.Code, rec.Body)
	}
	conLlave := `{"nombre":"tareas","direccion":"https://tareas.example.com","documentacion":"Usá la llave AKIAIOSFODNN7EXAMPLE en el header."}`
	if rec := postJSON(mux, "/api/portero/borrador", conLlave); rec.Code != 400 {
		t.Fatalf("una documentación con una llave no se manda al modelo: %d", rec.Code)
	}
}

func httpGet(mux *http.ServeMux, ruta string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", ruta, nil))
	return rec
}
