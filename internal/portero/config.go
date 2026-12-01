package portero

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// La configuración de agentgateway que arma COGO: un solo lugar con la lista
// de servicios (el catálogo), y el portero la lee. La persona no escribe YAML.
//
// Lo que arma:
//   - cada servicio como un target (MCP remoto, o API con OpenAPI);
//   - un guardrail remoto que le pregunta a COGO por TODO método, antes y
//     después ("*": full), con failClosed: si COGO no contesta, no pasa nada;
//   - el encabezado Authorization de la IA va a COGO, que es quien sabe de
//     tokens; el portero no autentica por su cuenta;
//   - el secreto compartido, leído del archivo que COGO generó;
//   - para cada servicio con llave, una transformación que pone SU llave, la
//     que COGO devolvió con su nombre, solo en SU pedido.

// OpcionesConfig son los datos de la instalación.
type OpcionesConfig struct {
	Puerto         int    // donde escucha agentgateway (3000)
	DireccionCOGO  string // donde escucha el portero de COGO (127.0.0.1:9100)
	ArchivoSecreto string // ruta al secreto compartido, como la ve agentgateway
	Vault          string // para las rutas de las APIs convertidas
	// DirAPIs, si está, es donde agentgateway ve las APIs convertidas (cuando
	// se exportan a una carpeta compartida). Vacío: las del vault.
	DirAPIs string
}

type nodo = map[string]any

// Config devuelve el YAML de agentgateway para el catálogo.
func Config(c *Catalogo, o OpcionesConfig, getenv func(string) string) ([]byte, error) {
	if o.Puerto == 0 {
		o.Puerto = 3000
	}
	if o.DireccionCOGO == "" {
		return nil, fmt.Errorf("falta la dirección del portero de COGO (COGO_PORTERO_ADDR)")
	}
	var targets []nodo
	for _, s := range c.Servicios() {
		t := nodo{"name": s.Nombre}
		switch s.Tipo {
		case TipoMCP:
			t["mcp"] = nodo{"host": s.Direccion}
		case TipoOpenAPI:
			t["openapi"] = nodo{
				"schema": nodo{"file": filepath.Join(dirAPIsDe(o), filepath.Base(s.Esquema))},
				"host":   s.Direccion,
			}
		default:
			continue
		}
		if enc, v := s.Llave(getenv); v != "" {
			t["policies"] = nodo{"transformations": nodo{"request": nodo{"set": nodo{
				strings.ToLower(enc): "mcpGuardrails." + claveDeLlave(s.Nombre),
			}}}}
		}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no hay herramientas conectadas: agregá un servicio primero")
	}
	cfg := nodo{"mcp": nodo{
		"port": o.Puerto,
		"policies": nodo{"mcpGuardrails": nodo{"processors": []nodo{{
			"kind":           "remote",
			"host":           o.DireccionCOGO,
			"failureMode":    "failClosed",
			"methods":        nodo{"*": "full"},
			"requestHeaders": nodo{"allowed": []string{"authorization"}},
			"policies":       nodo{"backendAuth": nodo{"key": nodo{"file": o.ArchivoSecreto}}},
		}}}},
		"targets": targets,
	}}
	var b bytes.Buffer
	b.WriteString("# yaml-language-server: $schema=https://agentgateway.dev/schema/config\n")
	b.WriteString("# Generado por COGO (`cogo portero config`). No lo edites a mano: cambiá los\n")
	b.WriteString("# servicios en el visor (Herramientas) y volvé a generarlo.\n")
	b.WriteString("# Las llaves NO están acá: COGO las pone en cada pedido que deja pasar.\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func dirAPIsDe(o OpcionesConfig) string {
	if o.DirAPIs != "" {
		return o.DirAPIs
	}
	return DirAPIs(o.Vault)
}

// ValidarOpenAPI revisa una descripción antes de guardarla: JSON, versión 3,
// con operaciones, y cada operación con su operationId (es el nombre de la
// herramienta). Devuelve cuántas operaciones tiene.
func ValidarOpenAPI(b []byte) (int, error) {
	if len(b) > 1<<20 {
		return 0, fmt.Errorf("la descripción pesa más de 1 MB")
	}
	var doc struct {
		OpenAPI string                                `json:"openapi"`
		Paths   map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return 0, fmt.Errorf("no es JSON válido: %v", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.") {
		return 0, fmt.Errorf("se espera OpenAPI 3 (el campo openapi dice %q)", doc.OpenAPI)
	}
	n := 0
	metodos := map[string]bool{"get": true, "post": true, "put": true, "patch": true, "delete": true, "head": true, "options": true}
	for ruta, ops := range doc.Paths {
		for metodo, raw := range ops {
			if !metodos[strings.ToLower(metodo)] {
				continue
			}
			var op struct {
				OperationID string `json:"operationId"`
			}
			if json.Unmarshal(raw, &op) != nil || strings.TrimSpace(op.OperationID) == "" {
				return 0, fmt.Errorf("%s %s no tiene operationId: es el nombre que va a tener la herramienta", strings.ToUpper(metodo), ruta)
			}
			n++
		}
	}
	if n == 0 {
		return 0, fmt.Errorf("la descripción no tiene ninguna operación")
	}
	return n, nil
}

// Operacion es una operación de una API, con la clase que le tocaría.
type Operacion struct {
	Nombre string `json:"nombre"`
	Metodo string `json:"metodo"`
	Clase  string `json:"clase"`
	PorQue string `json:"por_que"`
}

// Operaciones lista las operaciones de una descripción con su clase.
func Operaciones(b []byte) []Operacion {
	var out []Operacion
	for op, metodo := range MetodosOpenAPI(b) {
		cl, porque := claseDe(Info{Nombre: op}, metodo)
		out = append(out, Operacion{Nombre: op, Metodo: metodo, Clase: string(cl), PorQue: porque})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nombre < out[j].Nombre })
	return out
}

// PromptConvertir es lo que se le pide a un modelo para armar la descripción
// OpenAPI desde la documentación que pegó la persona.
func PromptConvertir(nombre, base, documentacion string) string {
	return "Write an OpenAPI 3.0 description, as JSON only (no prose, no code fences), of the HTTP API documented below.\n" +
		"Rules:\n" +
		"- Include only endpoints the documentation actually describes. Do not invent endpoints or parameters.\n" +
		"- Every operation needs an operationId in snake_case that starts with a verb (get_, list_, create_, update_, delete_...). It becomes a tool name.\n" +
		"- Use the real HTTP method of each endpoint: it decides how carefully each tool is guarded.\n" +
		"- Give each operation a one-sentence summary and describe its parameters and request body.\n" +
		"- Do not include any API key, token or secret, and no securitySchemes: the gateway adds the credentials.\n" +
		"- servers: [{\"url\": \"" + base + "\"}]. info.title: \"" + nombre + "\".\n\n" +
		"<documentation>\n" + documentacion + "\n</documentation>"
}

// LimpiarJSON saca los cercos de código que a veces agrega un modelo.
func LimpiarJSON(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	if i, j := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}'); i >= 0 && j > i {
		s = s[i : j+1]
	}
	return strings.TrimSpace(s)
}
