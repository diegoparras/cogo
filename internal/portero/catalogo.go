// Package portero es la Fase 5 de COGO+: las manos.
//
// # QUÉ ES
//
// Tus herramientas (GitHub, n8n, Gmail, una API tuya) se conectan una sola vez
// a un portero —agentgateway— y todas tus IAs las usan a través de él. Antes de
// cada acción, el portero le pregunta a COGO (ExtMcp.CheckRequest); con cada
// resultado, le cuenta (CheckResponse). COGO decide con lo mismo que decide un
// `authorize`: qué clase de acción es, qué se sabe, quién la pide.
//
// # LAS TRES REGLAS
//
//   - Toda herramienta nueva entra en CUARENTENA. Ninguna IA la ve ni la usa
//     hasta que la persona la aprueba. Si después cambia su descripción o sus
//     parámetros (un servidor que se da vuelta), vuelve a cuarentena sola.
//   - Leer pasa; escribir pregunta. La clase de cada herramienta sale de cómo
//     se llama, de sus anotaciones y, en una API convertida, del método HTTP:
//     GET es informativa, POST/PUT/PATCH reversible, DELETE irreversible. Lo
//     que no es informativo pasa por la misma regla que `authorize`.
//   - Las llaves las pone COGO. El portero no guarda el token de GitHub: COGO
//     lo agrega al pedido solo cuando deja pasar, y le saca al pedido el token
//     de COGO de la IA, que no tiene por qué llegarle a un tercero.
package portero

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/diegoparras/cogo/internal/accion"
	"github.com/diegoparras/cogo/internal/atomico"
)

// Estado de una herramienta.
type Estado string

const (
	Cuarentena Estado = "cuarentena"
	Aprobada   Estado = "aprobada"
	Bloqueada  Estado = "bloqueada"
)

// Tipos de servicio que el portero sabe conectar.
const (
	TipoMCP     = "mcp"     // un servidor MCP remoto (Streamable HTTP)
	TipoOpenAPI = "openapi" // una API REST con descripción OpenAPI: el portero la convierte
)

// Servicio es una conexión del portero: un servidor MCP o una API.
type Servicio struct {
	Nombre    string `json:"nombre"`
	Tipo      string `json:"tipo"`
	Direccion string `json:"direccion"`
	// Esquema es el archivo OpenAPI (dentro de .cogo/apis/) de una API.
	Esquema string `json:"esquema,omitempty"`
	// Quienes son las IAs que pueden usarlo ("Claude Code", "ChatGPT"); vacío =
	// todas. Se compara con el nombre del token o de la app de chat.
	Quienes []string `json:"quienes,omitempty"`
	// Encabezado y Prefijo dicen cómo va la llave: Authorization + "Bearer " por
	// defecto. La llave misma está en el entorno, nunca en este archivo.
	Encabezado string `json:"encabezado,omitempty"`
	Prefijo    string `json:"prefijo,omitempty"`
}

// Herramienta es una herramienta vista en un servicio.
type Herramienta struct {
	Servicio    string    `json:"servicio"`
	Nombre      string    `json:"nombre"`
	Descripcion string    `json:"descripcion,omitempty"`
	Huella      string    `json:"huella"`
	Estado      Estado    `json:"estado"`
	Cambio      bool      `json:"cambio,omitempty"` // estaba aprobada y cambió: volvió a cuarentena
	Clase       string    `json:"clase"`
	PorQue      string    `json:"por_que"` // de dónde salió la clase
	Vista       time.Time `json:"vista"`
	Decidida    time.Time `json:"decidida,omitempty"`
	Quien       string    `json:"quien,omitempty"`
}

// Info es lo que llega en un tools/list.
type Info struct {
	Nombre      string          `json:"name"`
	Descripcion string          `json:"description"`
	Esquema     json.RawMessage `json:"inputSchema"`
	Anotaciones struct {
		SoloLectura  *bool `json:"readOnlyHint"`
		Destructiva  *bool `json:"destructiveHint"`
		MundoAbierto *bool `json:"openWorldHint"`
	} `json:"annotations"`
}

type archivo struct {
	Servicios    map[string]*Servicio    `json:"servicios"`
	Herramientas map[string]*Herramienta `json:"herramientas"`
}

// Catalogo es .cogo/herramientas.json.
type Catalogo struct {
	dir  string
	mu   sync.Mutex
	data archivo
	// metodos guarda, por servicio OpenAPI, el método HTTP de cada operación.
	metodos map[string]map[string]string
}

// Abrir lee el catálogo de un vault (vacío si no existe).
func Abrir(vault string) *Catalogo {
	c := &Catalogo{dir: vault, metodos: map[string]map[string]string{}}
	c.data = archivo{Servicios: map[string]*Servicio{}, Herramientas: map[string]*Herramienta{}}
	if b, err := os.ReadFile(c.ruta()); err == nil {
		_ = json.Unmarshal(b, &c.data)
	}
	if c.data.Servicios == nil {
		c.data.Servicios = map[string]*Servicio{}
	}
	if c.data.Herramientas == nil {
		c.data.Herramientas = map[string]*Herramienta{}
	}
	return c
}

func (c *Catalogo) ruta() string { return filepath.Join(c.dir, ".cogo", "herramientas.json") }

// DirAPIs es donde viven las descripciones OpenAPI de las APIs convertidas.
func DirAPIs(vault string) string { return filepath.Join(vault, ".cogo", "apis") }

func (c *Catalogo) guardar() error {
	if err := os.MkdirAll(filepath.Dir(c.ruta()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c.data, "", "  ")
	if err != nil {
		return err
	}
	return atomico.Escribir(c.ruta(), b, 0o600)
}

func clave(servicio, nombre string) string { return servicio + "/" + nombre }

var nombreValido = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// ValidarNombre: el nombre de un servicio es parte del nombre de sus
// herramientas en el portero y de la variable de su llave.
func ValidarNombre(n string) error {
	if !nombreValido.MatchString(n) {
		return fmt.Errorf("el nombre va en minúsculas, letras, números y guiones (por ejemplo github o mi-api)")
	}
	return nil
}

// PonerServicio agrega o reemplaza un servicio.
func (c *Catalogo) PonerServicio(s Servicio) error {
	if err := ValidarNombre(s.Nombre); err != nil {
		return err
	}
	if s.Tipo != TipoMCP && s.Tipo != TipoOpenAPI {
		return fmt.Errorf("tipo %q: se espera mcp u openapi", s.Tipo)
	}
	if strings.TrimSpace(s.Direccion) == "" {
		return fmt.Errorf("falta la dirección")
	}
	if s.Tipo == TipoOpenAPI && s.Esquema == "" {
		return fmt.Errorf("una API necesita su descripción OpenAPI")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := s
	c.data.Servicios[s.Nombre] = &cp
	delete(c.metodos, s.Nombre)
	return c.guardar()
}

// QuitarServicio saca un servicio y sus herramientas.
func (c *Catalogo) QuitarServicio(nombre string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data.Servicios, nombre)
	for k, h := range c.data.Herramientas {
		if h.Servicio == nombre {
			delete(c.data.Herramientas, k)
		}
	}
	return c.guardar()
}

// Servicios devuelve una copia, ordenada por nombre.
func (c *Catalogo) Servicios() []Servicio {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Servicio
	for _, s := range c.data.Servicios {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nombre < out[j].Nombre })
	return out
}

// Servicio devuelve uno.
func (c *Catalogo) Servicio(nombre string) (Servicio, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.data.Servicios[nombre]
	if !ok {
		return Servicio{}, false
	}
	return *s, true
}

// Herramientas devuelve una copia, ordenada por servicio y nombre.
func (c *Catalogo) Herramientas() []Herramienta {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Herramienta
	for _, h := range c.data.Herramientas {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Servicio != out[j].Servicio {
			return out[i].Servicio < out[j].Servicio
		}
		return out[i].Nombre < out[j].Nombre
	})
	return out
}

// Herramienta devuelve una.
func (c *Catalogo) Herramienta(servicio, nombre string) (Herramienta, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.data.Herramientas[clave(servicio, nombre)]
	if !ok {
		return Herramienta{}, false
	}
	return *h, true
}

// Registrar anota lo que trajo un tools/list. Una herramienta nueva entra en
// cuarentena; una aprobada que cambió vuelve a cuarentena. Devuelve cuántas
// quedaron esperando a la persona por cada motivo.
func (c *Catalogo) Registrar(servicio string, tools []Info, ahora time.Time) (nuevas, cambiadas int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	metodos := c.metodosDe(servicio)
	cambio := false
	for _, t := range tools {
		if strings.TrimSpace(t.Nombre) == "" {
			continue
		}
		huella := huellaDe(t)
		k := clave(servicio, t.Nombre)
		h, ok := c.data.Herramientas[k]
		if !ok {
			cl, porque := claseDe(t, metodos[t.Nombre])
			c.data.Herramientas[k] = &Herramienta{Servicio: servicio, Nombre: t.Nombre, Descripcion: recortar(t.Descripcion, 400),
				Huella: huella, Estado: Cuarentena, Clase: string(cl), PorQue: porque, Vista: ahora}
			nuevas++
			cambio = true
			continue
		}
		if h.Huella == huella {
			continue
		}
		// Cambió lo que la herramienta dice de sí misma: lo que se aprobó ya
		// no es esto. Vuelve a cuarentena y la clase se recalcula, sin bajar
		// nunca de la que tenía.
		h.Huella, h.Descripcion = huella, recortar(t.Descripcion, 400)
		cl, porque := claseDe(t, metodos[t.Nombre])
		if anterior, ok := accion.Valida(h.Clase); ok {
			if g := accion.LaMasGrave(anterior, cl); g != cl {
				cl, porque = g, h.PorQue
			}
		}
		h.Clase, h.PorQue = string(cl), porque
		if h.Estado == Aprobada {
			h.Estado, h.Cambio = Cuarentena, true
			cambiadas++
		}
		cambio = true
	}
	if cambio {
		_ = c.guardar()
	}
	return nuevas, cambiadas
}

// Decidir aprueba o bloquea una herramienta.
func (c *Catalogo) Decidir(servicio, nombre string, e Estado, quien string, ahora time.Time) error {
	if e != Aprobada && e != Bloqueada && e != Cuarentena {
		return fmt.Errorf("estado %q inválido", e)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.data.Herramientas[clave(servicio, nombre)]
	if !ok {
		return fmt.Errorf("no existe la herramienta %s de %s", nombre, servicio)
	}
	h.Estado, h.Quien, h.Decidida = e, quien, ahora
	if e == Aprobada {
		h.Cambio = false
	}
	return c.guardar()
}

// PonerClase cambia la clase de una herramienta. La persona puede subirla o
// bajarla: es su herramienta. Queda dicho que la decidió ella.
func (c *Catalogo) PonerClase(servicio, nombre, clase, quien string) error {
	cl, ok := accion.Valida(clase)
	if !ok {
		return fmt.Errorf("clase %q inválida", clase)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	h, hay := c.data.Herramientas[clave(servicio, nombre)]
	if !hay {
		return fmt.Errorf("no existe la herramienta %s de %s", nombre, servicio)
	}
	h.Clase, h.PorQue = string(cl), "la decidió "+quienONadie(quien)
	return c.guardar()
}

func quienONadie(q string) string {
	if q == "" {
		return "la persona"
	}
	return q
}

// Pendientes cuenta las herramientas que esperan a la persona.
func (c *Catalogo) Pendientes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, h := range c.data.Herramientas {
		if h.Estado == Cuarentena {
			n++
		}
	}
	return n
}

// PuedeUsar dice si una IA puede usar un servicio.
func (s Servicio) PuedeUsar(ia string) bool {
	if len(s.Quienes) == 0 {
		return true
	}
	// Una app que entró por login se llama "ChatGPT (login)": cuenta como
	// "ChatGPT" en la lista.
	nombre := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(ia), " (login)"))
	for _, q := range s.Quienes {
		if strings.EqualFold(strings.TrimSpace(q), nombre) || strings.EqualFold(strings.TrimSpace(q), strings.TrimSpace(ia)) {
			return true
		}
	}
	return false
}

// VariableDeLlave es la variable de entorno con la llave de un servicio:
// COGO_PORTERO_<NOMBRE>_KEY, con los guiones como guiones bajos.
func VariableDeLlave(servicio string) string {
	return "COGO_PORTERO_" + strings.ToUpper(strings.ReplaceAll(servicio, "-", "_")) + "_KEY"
}

// Llave devuelve el encabezado y su valor para el servicio, o "" si no tiene.
func (s Servicio) Llave(getenv func(string) string) (encabezado, valor string) {
	k := strings.TrimSpace(getenv(VariableDeLlave(s.Nombre)))
	if k == "" {
		return "", ""
	}
	encabezado, prefijo := s.Encabezado, s.Prefijo
	if encabezado == "" {
		encabezado = "Authorization"
		if prefijo == "" {
			prefijo = "Bearer "
		}
	}
	return encabezado, prefijo + k
}

// huellaDe resume lo que una herramienta dice de sí misma.
func huellaDe(t Info) string {
	b, _ := json.Marshal(struct {
		D string          `json:"d"`
		E json.RawMessage `json:"e"`
		A any             `json:"a"`
	}{t.Descripcion, normalizarJSON(t.Esquema), t.Anotaciones})
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:12])
}

func normalizarJSON(raw json.RawMessage) json.RawMessage {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return raw
	}
	b, _ := json.Marshal(v) // claves ordenadas: el mismo esquema da la misma huella
	return b
}

// claseDe decide la clase por defecto de una herramienta. Las señales solo
// endurecen, salvo una: "solo lectura" (GET, o la anotación readOnlyHint) baja
// a informativa si el nombre no delata nada peor. Sin ninguna señal de lectura,
// el piso es reversible: una herramienta desconocida puede escribir.
func claseDe(t Info, metodo string) (accion.Clase, string) {
	// Solo el nombre: la descripción la escribe el servidor y puede decir
	// cualquier cosa; el nombre es lo que se llama.
	inf := accion.Clasificar(palabras(t.Nombre))
	lectura := metodo == "GET" || metodo == "HEAD" || (t.Anotaciones.SoloLectura != nil && *t.Anotaciones.SoloLectura)
	cl, porque := accion.Reversible, "puede escribir: no dice que solo lee"
	switch {
	case lectura && metodo != "":
		cl, porque = accion.Informativa, "solo lee ("+metodo+")"
	case lectura:
		cl, porque = accion.Informativa, "se declara de solo lectura"
	case metodo == "" && empiezaLeyendo(t.Nombre):
		cl, porque = accion.Informativa, "su nombre dice que lee"
	}
	switch metodo {
	case "POST", "PUT", "PATCH":
		cl, porque = accion.Reversible, "escribe ("+metodo+")"
	case "DELETE":
		cl, porque = accion.Irreversible, "borra (DELETE)"
	}
	if t.Anotaciones.Destructiva != nil && *t.Anotaciones.Destructiva && metodo == "" {
		cl, porque = accion.LaMasGrave(cl, accion.Irreversible), "se declara destructiva"
	}
	if !inf.Ninguna && accion.LaMasGrave(cl, inf.Clase) != cl {
		cl, porque = inf.Clase, "su nombre dice "+strings.Join(inf.Porques, ", ")
	}
	return cl, porque
}

var verbosDeLectura = map[string]bool{"get": true, "list": true, "search": true, "read": true, "fetch": true,
	"describe": true, "show": true, "find": true, "query": true, "view": true, "count": true, "lookup": true}

// empiezaLeyendo: get_file, listIssues, search_code. Solo el primer verbo, y
// solo si nada del nombre delata algo peor (eso lo decide claseDe después).
func empiezaLeyendo(nombre string) bool {
	campos := strings.Fields(palabras(nombre))
	return len(campos) > 0 && verbosDeLectura[campos[0]]
}

// palabras separa delete_repository y deleteRepository en "delete repository",
// para que el clasificador reconozca las palabras.
func palabras(s string) string {
	var b strings.Builder
	var prev rune
	for i, r := range s {
		switch {
		case r == '_' || r == '-' || r == '.' || r == '/':
			b.WriteRune(' ')
		case i > 0 && unicode.IsUpper(r) && unicode.IsLower(prev):
			b.WriteRune(' ')
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteRune(unicode.ToLower(r))
		}
		prev = r
	}
	return b.String()
}

func recortar(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// metodosDe lee, una vez, los métodos HTTP de las operaciones de un servicio
// OpenAPI. Se llama con c.mu tomado.
func (c *Catalogo) metodosDe(servicio string) map[string]string {
	if m, ok := c.metodos[servicio]; ok {
		return m
	}
	m := map[string]string{}
	s, ok := c.data.Servicios[servicio]
	if ok && s.Tipo == TipoOpenAPI && s.Esquema != "" {
		if b, err := os.ReadFile(filepath.Join(DirAPIs(c.dir), filepath.Base(s.Esquema))); err == nil {
			m = MetodosOpenAPI(b)
		}
	}
	c.metodos[servicio] = m
	return m
}

// MetodosOpenAPI devuelve operationId → método HTTP de una descripción OpenAPI.
func MetodosOpenAPI(b []byte) map[string]string {
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	out := map[string]string{}
	if json.Unmarshal(b, &doc) != nil {
		return out
	}
	for _, ops := range doc.Paths {
		for metodo, raw := range ops {
			var op struct {
				OperationID string `json:"operationId"`
			}
			if json.Unmarshal(raw, &op) == nil && op.OperationID != "" {
				out[op.OperationID] = strings.ToUpper(metodo)
			}
		}
	}
	return out
}
