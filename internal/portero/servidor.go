package portero

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/diegoparras/cogo/internal/accion"
	"github.com/diegoparras/cogo/internal/portero/extmcp"
	"github.com/diegoparras/cogo/internal/secretscan"
)

// Resultado es lo que COGO decide sobre una acción con una herramienta.
type Resultado struct {
	Pasa   bool
	Motivo string // para la IA, en inglés, si no pasa
	Recibo string
}

// Servidor implementa ExtMcp: el portero le pregunta, COGO contesta.
type Servidor struct {
	extmcp.UnimplementedExtMcpServer

	Cat *Catalogo
	// Identificar verifica el encabezado Authorization que mandó la IA al
	// portero (su token de COGO) y devuelve quién es.
	Identificar func(authorization string) (quien string, soloLectura bool, ok bool)
	// Autorizar aplica la regla de `authorize` a una acción con herramienta:
	// clase, respaldo, permisos de la bandeja. Solo se llama para lo que no es
	// informativo.
	Autorizar func(ctx context.Context, quien, accionTexto, clase string) Resultado
	Getenv    func(string) string
	Ahora     func() time.Time

	anotarMu sync.Mutex
	dir      string
}

// Nuevo arma el servidor sobre el catálogo de un vault.
func Nuevo(vault string, cat *Catalogo) *Servidor {
	return &Servidor{Cat: cat, dir: vault, Getenv: os.Getenv, Ahora: time.Now}
}

// Llamada es lo que queda registrado de cada consulta: solo nombres y números.
// Ni los argumentos ni el resultado: pueden traer cualquier cosa.
type Llamada struct {
	Hora     time.Time `json:"hora"`
	Quien    string    `json:"quien,omitempty"`
	Servicio string    `json:"servicio"`
	Nombre   string    `json:"nombre"`
	Clase    string    `json:"clase,omitempty"`
	Decision string    `json:"decision"` // pasa | frena | cuarentena | bloqueada | sin-permiso | resultado | error
	Recibo   string    `json:"recibo,omitempty"`
	Bytes    int       `json:"bytes,omitempty"`
}

func (s *Servidor) anotar(l Llamada) {
	if s.dir == "" {
		return
	}
	s.anotarMu.Lock()
	defer s.anotarMu.Unlock()
	d := filepath.Join(s.dir, ".cogo", "portero")
	if os.MkdirAll(d, 0o700) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(d, l.Hora.UTC().Format("2006-01")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(l)
	_, _ = f.Write(append(b, '\n'))
}

// Llamadas lee lo registrado desde una hora.
func Llamadas(vault string, desde time.Time) []Llamada {
	var out []Llamada
	for m := time.Date(desde.Year(), desde.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(time.Now().UTC()); m = m.AddDate(0, 1, 0) {
		f, err := os.Open(filepath.Join(vault, ".cogo", "portero", m.Format("2006-01")+".jsonl"))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var l Llamada
			if json.Unmarshal(sc.Bytes(), &l) == nil && !l.Hora.Before(desde) {
				out = append(out, l)
			}
		}
		f.Close()
	}
	return out
}

func negar(code extmcp.AuthorizationError_Code, motivo string) *extmcp.McpRequestResult {
	return &extmcp.McpRequestResult{Result: &extmcp.McpRequestResult_Error{Error: &extmcp.AuthorizationError{Code: code, Reason: motivo}}}
}

func encabezado(hs []*extmcp.McpHeader, nombre string) string {
	for _, h := range hs {
		if strings.EqualFold(h.GetKey(), nombre) {
			return string(h.GetValue())
		}
	}
	return ""
}

// claveDeLlave es el nombre con que la llave de un servicio viaja en la
// metadata: la configuración del portero la pone solo en ese servicio.
func claveDeLlave(servicio string) string {
	return "cogo_llave_" + strings.ReplaceAll(servicio, "-", "_")
}

// llaves arma lo que va al portero cuando COGO deja pasar: se saca la
// credencial de la IA y se agrega la de cada servicio.
func (s *Servidor) llaves(servicios []string) (*extmcp.HeaderMutation, *structpb.Struct) {
	hm := &extmcp.HeaderMutation{Remove: []string{"authorization", "cookie", "x-api-key"}}
	campos := map[string]any{}
	for _, nombre := range servicios {
		sv, ok := s.Cat.Servicio(nombre)
		if !ok {
			continue
		}
		h, v := sv.Llave(s.Getenv)
		if v == "" {
			continue
		}
		campos[claveDeLlave(nombre)] = v
		// Con un solo servicio, el encabezado va directo. Con varios (un
		// listado que se reparte), NO: el mismo encabezado le llegaría a todos.
		if len(servicios) == 1 {
			hm.Set = append(hm.Set, &extmcp.McpHeader{Key: strings.ToLower(h), Value: []byte(v)})
		}
	}
	md, _ := structpb.NewStruct(campos)
	return hm, md
}

func pasa(hm *extmcp.HeaderMutation, md *structpb.Struct) *extmcp.McpRequestResult {
	return &extmcp.McpRequestResult{Result: &extmcp.McpRequestResult_Pass{Pass: &extmcp.Pass{}}, HeaderMutation: hm, Metadata: md}
}

// CheckRequest decide antes de que el pedido llegue a la herramienta.
func (s *Servidor) CheckRequest(ctx context.Context, req *extmcp.McpRequest) (*extmcp.McpRequestResult, error) {
	ahora := s.Ahora().UTC()
	quien, soloLectura, ok := "", false, false
	if s.Identificar != nil {
		quien, soloLectura, ok = s.Identificar(encabezado(req.GetHeaders(), "authorization"))
	}
	if !ok {
		return negar(extmcp.AuthorizationError_PERMISSION_DENIED,
			"COGO: this gateway needs your COGO token (Authorization: Bearer <token>)."), nil
	}
	servicios := req.GetServiceNames()
	if req.GetMethod() != "tools/call" {
		hm, md := s.llaves(servicios)
		return pasa(hm, md), nil
	}
	if len(servicios) != 1 {
		return negar(extmcp.AuthorizationError_INVALID, "COGO: a tool call must target exactly one service"), nil
	}
	servicio := servicios[0]
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.GetMcpRequest(), &p); err != nil || p.Name == "" {
		return negar(extmcp.AuthorizationError_INVALID, "COGO: tools/call without a tool name"), nil
	}
	l := Llamada{Hora: ahora, Quien: quien, Servicio: servicio, Nombre: p.Name}
	sv, haySv := s.Cat.Servicio(servicio)
	h, hay := s.Cat.Herramienta(servicio, p.Name)
	switch {
	case !haySv:
		l.Decision = "bloqueada"
		s.anotar(l)
		return negar(extmcp.AuthorizationError_PERMISSION_DENIED, fmt.Sprintf("COGO: the service %q is not registered in COGO.", servicio)), nil
	case !hay || h.Estado == Cuarentena:
		// Una herramienta que nunca apareció en un listado también es nueva.
		if !hay {
			s.Cat.Registrar(servicio, []Info{{Nombre: p.Name}}, ahora)
		}
		l.Decision = "cuarentena"
		s.anotar(l)
		return negar(extmcp.AuthorizationError_PERMISSION_DENIED, fmt.Sprintf(
			"COGO: the tool %s of %s is in quarantine. New or changed tools wait until the person approves them in COGO (Tools). Tell the person; do not try another way.", p.Name, servicio)), nil
	case h.Estado == Bloqueada:
		l.Decision = "bloqueada"
		s.anotar(l)
		return negar(extmcp.AuthorizationError_PERMISSION_DENIED, fmt.Sprintf("COGO: the person blocked the tool %s of %s.", p.Name, servicio)), nil
	case !sv.PuedeUsar(nombreDeIA(quien)):
		l.Decision = "sin-permiso"
		s.anotar(l)
		return negar(extmcp.AuthorizationError_PERMISSION_DENIED, fmt.Sprintf("COGO: %s is not allowed to use %s. The person decides which AIs use each service.", nombreDeIA(quien), servicio)), nil
	}
	l.Clase = h.Clase
	clase, _ := accion.Valida(h.Clase)
	if soloLectura && clase != accion.Informativa {
		l.Decision = "sin-permiso"
		s.anotar(l)
		return negar(extmcp.AuthorizationError_PERMISSION_DENIED, fmt.Sprintf("COGO: your token is read-only, and %s of %s writes.", p.Name, servicio)), nil
	}
	if clase != accion.Informativa {
		if s.Autorizar == nil {
			l.Decision = "frena"
			s.anotar(l)
			return negar(extmcp.AuthorizationError_PERMISSION_DENIED, "COGO: no decision maker configured"), nil
		}
		r := s.Autorizar(ctx, quien, TextoDeAccion(servicio, p.Name, p.Arguments), string(clase))
		l.Recibo = r.Recibo
		if !r.Pasa {
			l.Decision = "frena"
			s.anotar(l)
			return negar(extmcp.AuthorizationError_PERMISSION_DENIED, r.Motivo), nil
		}
	}
	l.Decision = "pasa"
	s.anotar(l)
	hm, md := s.llaves(servicios)
	return pasa(hm, md), nil
}

// TextoDeAccion es cómo se describe una llamada para `authorize`, el recibo y
// la bandeja. Es determinista —el mismo pedido da el mismo texto—, así una
// aprobación de la bandeja sirve para el reintento exacto y para nada más.
// Los secretos se tachan y el texto se recorta.
func TextoDeAccion(servicio, nombre string, args json.RawMessage) string {
	compacto := "{}"
	var v any
	if len(args) > 0 && json.Unmarshal(args, &v) == nil {
		b, _ := json.Marshal(v) // claves ordenadas
		compacto = string(b)
	}
	if red, hallados := secretscan.Redact([]byte(compacto)); len(hallados) > 0 {
		compacto = string(red)
	}
	return recortar("call "+servicio+"."+nombre+" with "+compacto, 600)
}

func nombreDeIA(quien string) string {
	for _, pre := range []string{"token:", "oauth:", "user:"} {
		if strings.HasPrefix(quien, pre) {
			return strings.TrimPrefix(quien, pre)
		}
	}
	return quien
}

// CheckResponse mira lo que volvió. En un listado de herramientas, anota las
// nuevas (en cuarentena) y saca de la lista lo que no está aprobado: una IA no
// ve lo que no puede usar. En una llamada, registra solo que hubo resultado.
func (s *Servidor) CheckResponse(ctx context.Context, res *extmcp.McpResponse) (*extmcp.McpResponseResult, error) {
	sigue := &extmcp.McpResponseResult{Result: &extmcp.McpResponseResult_Pass{Pass: &extmcp.Pass{}}}
	servicios := res.GetServiceNames()
	switch res.GetMethod() {
	case "tools/call":
		if len(servicios) == 1 {
			s.anotar(Llamada{Hora: s.Ahora().UTC(), Servicio: servicios[0], Decision: "resultado", Bytes: len(res.GetMcpResponse())})
		}
		return sigue, nil
	case "tools/list":
	default:
		return sigue, nil
	}
	var lista map[string]json.RawMessage
	if json.Unmarshal(res.GetMcpResponse(), &lista) != nil {
		return sigue, nil
	}
	var tools []json.RawMessage
	if json.Unmarshal(lista["tools"], &tools) != nil {
		return sigue, nil
	}
	ahora := s.Ahora().UTC()
	porServicio := map[string][]Info{}
	quedan := make([]json.RawMessage, 0, len(tools))
	for _, raw := range tools {
		var t Info
		if json.Unmarshal(raw, &t) != nil {
			continue
		}
		servicio, nombre := separar(t.Nombre, servicios)
		if servicio == "" {
			continue // no sabemos de quién es: no se muestra
		}
		t.Nombre = nombre
		porServicio[servicio] = append(porServicio[servicio], t)
	}
	for servicio, ts := range porServicio {
		s.Cat.Registrar(servicio, ts, ahora)
	}
	for _, raw := range tools {
		var t Info
		if json.Unmarshal(raw, &t) != nil {
			continue
		}
		servicio, nombre := separar(t.Nombre, servicios)
		if h, ok := s.Cat.Herramienta(servicio, nombre); ok && h.Estado == Aprobada {
			quedan = append(quedan, raw)
		}
	}
	if len(quedan) == len(tools) {
		return sigue, nil
	}
	b, _ := json.Marshal(quedan)
	lista["tools"] = b
	out, err := json.Marshal(lista)
	if err != nil {
		return sigue, nil
	}
	return &extmcp.McpResponseResult{Result: &extmcp.McpResponseResult_Mutated{Mutated: out}}, nil
}

// separar resuelve a qué servicio pertenece una herramienta del listado. Con
// un solo servicio el nombre viene tal cual; con varios, el portero los
// multiplexa como <servicio>_<herramienta>. Gana el prefijo más largo.
func separar(nombre string, servicios []string) (servicio, herramienta string) {
	if len(servicios) == 1 {
		return servicios[0], nombre
	}
	orden := append([]string(nil), servicios...)
	sort.Slice(orden, func(i, j int) bool { return len(orden[i]) > len(orden[j]) })
	for _, sv := range orden {
		if strings.HasPrefix(nombre, sv+"_") {
			return sv, strings.TrimPrefix(nombre, sv+"_")
		}
	}
	return "", ""
}

// ConSecreto es el interceptor que exige el secreto compartido con el portero
// en la metadata gRPC ("authorization: Bearer <secreto>"). Sin él, cualquier
// proceso que llegue al puerto podría hacerse pasar por el portero.
func ConSecreto(secreto string) grpc.UnaryServerInterceptor {
	esperado := []byte("Bearer " + secreto)
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		vs := md.Get("authorization")
		if secreto == "" || len(vs) != 1 || subtle.ConstantTimeCompare([]byte(vs[0]), esperado) != 1 {
			return nil, status.Error(codes.Unauthenticated, "cogo: secreto del portero inválido")
		}
		return h(ctx, req)
	}
}
