// Package edificio guarda las personas y las oficinas del edificio de COGO:
// quién entra, qué oficinas hay, quién está adentro de cada una y qué pasó.
// Todo vive en archivos de una carpeta (personas.json, oficinas.json,
// auditoria.jsonl) y se escribe de forma atómica bajo un mutex.
package edificio

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/atomico"
)

// Papel es lo que una persona es dentro de una oficina.
type Papel string

const (
	PapelTitular Papel = "titular"
	PapelMiembro Papel = "miembro"
)

const (
	TipoPersonal   = "personal"
	TipoCompartida = "compartida"
)

// Persona es alguien con acceso al edificio. Oficina es el id de su oficina personal.
type Persona struct {
	Correo  string `json:"correo"`
	Nombre  string `json:"nombre"`
	Alta    string `json:"alta"`
	Oficina string `json:"oficina"`
}

// Miembro es una persona adentro de una oficina.
type Miembro struct {
	Correo string `json:"correo"`
	Papel  Papel  `json:"papel"`
	Desde  string `json:"desde"`
}

// Invitacion espera en el hall de la invitada hasta que la acepta o la rechaza.
type Invitacion struct {
	Correo string `json:"correo"`
	Por    string `json:"por"`
	El     string `json:"el"`
}

// Cierre es un pedido de cierre de una compartida: se cierra cuando todas las titulares confirmaron.
type Cierre struct {
	Por         string   `json:"por"`
	Confirmaron []string `json:"confirmaron"`
	El          string   `json:"el"`
}

// Oficina es un vault con su gente. Carpeta es una ruta absoluta y puede estar fuera de Dir
// (la de Diego, en /vault): esa nunca se mueve ni se borra.
type Oficina struct {
	ID              string       `json:"id"`
	Nombre          string       `json:"nombre"`
	Tipo            string       `json:"tipo"`
	Carpeta         string       `json:"carpeta"`
	Miembros        []Miembro    `json:"miembros"`
	Invitaciones    []Invitacion `json:"invitaciones"`
	SiemprePrendida bool         `json:"siempre_prendida,omitempty"`
	HeredaEntorno   bool         `json:"hereda_entorno,omitempty"`
	DeLaRaiz        bool         `json:"de_la_raiz,omitempty"`
	Creada          string       `json:"creada"`
	UltimoUso       string       `json:"ultimo_uso,omitempty"`
	Cierre          *Cierre      `json:"cierre,omitempty"`
	CerradaEl       string       `json:"cerrada_el,omitempty"`
}

// Opciones de Abrir. Dir es la carpeta del edificio; Admins, los correos de COGO_ADMINS.
type Opciones struct {
	Dir    string
	Admins []string
	Ahora  func() time.Time
}

var (
	ErrSinPermiso         = errors.New("No tenés permiso para eso.")
	ErrNoExiste           = errors.New("Esa oficina no existe.")
	ErrUltimaTitular      = errors.New("Antes de irte nombrá otra titular.")
	ErrAdminPorEntorno    = errors.New("Esa persona administra el edificio por COGO_ADMINS: se saca desde EasyPanel.")
	ErrCorreoInvalido     = errors.New("Ese correo no parece un correo.")
	ErrYaEsPersona        = errors.New("Esa persona ya está en el edificio.")
	ErrNoEsPersona        = errors.New("Esa persona no está en el edificio.")
	ErrYaEsMiembro        = errors.New("Esa persona ya está en la oficina.")
	ErrYaInvitada         = errors.New("Esa persona ya tiene una invitación.")
	ErrNoEsMiembro        = errors.New("Esa persona no está en la oficina.")
	ErrPapelInvalido      = errors.New("Ese papel no existe.")
	ErrNombreVacio        = errors.New("Poné un nombre.")
	ErrPersonalNoSeCierra = errors.New("Tu oficina personal no se cierra mientras estés en el edificio.")
	ErrNombreLargo        = errors.New("Ese nombre es demasiado largo.")
)

const (
	diasReabrir   = 30
	diasPedido    = 7
	usoCadaMinuto = time.Minute
)

var idValido = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)

// IDValido dice si id sirve como dirección de una oficina. Todo id pasa por acá antes de armar una ruta.
func IDValido(id string) bool { return idValido.MatchString(id) }

// Normalizar deja el correo en minúsculas y sin espacios en las puntas: así se guarda y se compara siempre.
func Normalizar(correo string) string { return strings.ToLower(strings.TrimSpace(correo)) }

func correoValido(c string) bool {
	i := strings.IndexByte(c, '@')
	return i > 0 && i < len(c)-1 && !strings.ContainsAny(c, " \t\r\n") && strings.Count(c, "@") == 1
}

// Edificio es la portería: todas las personas y oficinas, con un mutex para el proceso.
type Edificio struct {
	mu           sync.Mutex
	dir          string
	admins       map[string]bool
	ahora        func() time.Time
	personas     []Persona
	oficinas     []*Oficina
	llaves       []Llave
	vinculos     []Vinculo
	herramientas map[string]bool      // nombres que un alcance puede nombrar (HerramientasValidas)
	lectura      map[string]bool      // herramientas que no escriben (HerramientasDeLectura)
	uso          map[string]*usoLlave // la actividad de cada llave, en memoria (AnotarUso)
	deshacer     []func()             // efectos en disco de la operación en curso, para volver atrás si falla
}

// escribir es la escritura atómica a disco; es una variable para que las pruebas puedan hacerla fallar.
var escribir = atomico.Escribir

// Abrir lee el edificio de o.Dir. Sin archivos, arranca vacío.
func Abrir(o Opciones) (*Edificio, error) {
	if strings.TrimSpace(o.Dir) == "" {
		return nil, errors.New("falta la carpeta del edificio")
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return nil, err
	}
	e := &Edificio{dir: dir, admins: map[string]bool{}, ahora: o.Ahora}
	if e.ahora == nil {
		e.ahora = time.Now
	}
	for _, a := range o.Admins {
		if a = Normalizar(a); a != "" {
			e.admins[a] = true
		}
	}
	if err := leerJSON(filepath.Join(dir, "personas.json"), &e.personas); err != nil {
		return nil, err
	}
	if err := leerJSON(filepath.Join(dir, "oficinas.json"), &e.oficinas); err != nil {
		return nil, err
	}
	if err := leerJSON(filepath.Join(dir, "llaves.json"), &e.llaves); err != nil {
		return nil, err
	}
	if err := leerJSON(filepath.Join(dir, "vinculos.json"), &e.vinculos); err != nil {
		return nil, err
	}
	for _, v := range e.vinculos {
		if !IDValido(v.A) || !IDValido(v.B) {
			return nil, errors.New("vinculos.json: id de oficina inválido")
		}
	}
	for i := range e.personas {
		p := &e.personas[i]
		p.Correo = Normalizar(p.Correo)
		if p.Oficina != "" && !IDValido(p.Oficina) {
			return nil, fmt.Errorf("personas.json: id de oficina inválido %q", p.Oficina)
		}
	}
	vistos := map[string]bool{}
	for _, o := range e.oficinas {
		if o == nil || !IDValido(o.ID) || vistos[o.ID] {
			return nil, errors.New("oficinas.json: id de oficina inválido o repetido")
		}
		vistos[o.ID] = true
		o.Carpeta = filepath.Clean(o.Carpeta)
		for i := range o.Miembros {
			o.Miembros[i].Correo = Normalizar(o.Miembros[i].Correo)
		}
	}
	return e, nil
}

func leerJSON(path string, a any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, a); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

// guardar escribe personas.json y oficinas.json. Se llama con el mutex tomado.
func (e *Edificio) guardar() error {
	for _, par := range []struct {
		nombre string
		valor  any
	}{{"oficinas.json", e.oficinas}, {"llaves.json", e.llaves}, {"vinculos.json", e.vinculos}, {"personas.json", e.personas}} {
		v := par.valor
		if par.nombre == "oficinas.json" && len(e.oficinas) == 0 {
			v = []*Oficina{}
		}
		if par.nombre == "personas.json" && len(e.personas) == 0 {
			v = []Persona{}
		}
		if par.nombre == "llaves.json" && len(e.llaves) == 0 {
			v = []Llave{}
		}
		if par.nombre == "vinculos.json" && len(e.vinculos) == 0 {
			v = []Vinculo{}
		}
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		if err := escribir(filepath.Join(e.dir, par.nombre), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

type instantanea struct {
	personas []Persona
	oficinas []*Oficina
	llaves   []Llave
	vinculos []Vinculo
}

func (e *Edificio) foto() instantanea {
	s := instantanea{personas: append([]Persona(nil), e.personas...), llaves: append([]Llave(nil), e.llaves...),
		vinculos: append([]Vinculo(nil), e.vinculos...)}
	for _, o := range e.oficinas {
		c := copiar(*o)
		s.oficinas = append(s.oficinas, &c)
	}
	return s
}

// cambiar corre una modificación con el mutex tomado: si falla ella o el guardado, la memoria y el disco
// vuelven a como estaban; si sale bien, anota en la auditoría lo que la modificación devolvió.
// errSinCambio lo devuelve una operación que no cambió nada: cambiar sale sin escribir ni auditar.
var errSinCambio = errors.New("sin cambio")

func (e *Edificio) cambiar(fn func() ([]entrada, error)) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	antes := e.foto()
	e.deshacer = nil
	ents, err := fn()
	if errors.Is(err, errSinCambio) {
		return nil
	}
	if err == nil {
		err = e.guardar()
	}
	if err != nil {
		e.personas, e.oficinas, e.llaves, e.vinculos = antes.personas, antes.oficinas, antes.llaves, antes.vinculos
		for i := len(e.deshacer) - 1; i >= 0; i-- {
			e.deshacer[i]()
		}
		e.deshacer = nil
		// El guardado pudo quedar a medias (un archivo nuevo y otro viejo): se vuelve a guardar lo anterior.
		_ = e.guardar()
		return err
	}
	e.deshacer = nil
	// El cambio ya está hecho: un fallo de la auditoría no lo deshace ni se presenta como fallo suyo.
	if err := e.anotar(ents...); err != nil {
		log.Printf("edificio: no se pudo anotar en la auditoría: %v", err)
	}
	return nil
}

func (e *Edificio) ts() string { return e.ahora().UTC().Format(time.RFC3339) }

// hace dice cuánto pasó desde un instante guardado; si no se puede leer, 0.
func (e *Edificio) hace(ts string) time.Duration {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return 0
	}
	return e.ahora().Sub(t)
}

func copiar(o Oficina) Oficina {
	o.Miembros = append([]Miembro(nil), o.Miembros...)
	o.Invitaciones = append([]Invitacion(nil), o.Invitaciones...)
	if o.Cierre != nil {
		c := *o.Cierre
		c.Confirmaron = append([]string(nil), c.Confirmaron...)
		o.Cierre = &c
	}
	return o
}

// slug arma el pedazo de id que sale de un texto libre (nombre de oficina o parte local de un correo).
func slug(s string) string {
	s = strings.NewReplacer("á", "a", "à", "a", "ä", "a", "â", "a", "é", "e", "è", "e", "ë", "e", "ê", "e",
		"í", "i", "ï", "i", "î", "i", "ó", "o", "ö", "o", "ô", "o", "ú", "u", "ü", "u", "û", "u", "ñ", "n").
		Replace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-")
	}
	switch {
	case out == "":
		return "oficina"
	case len(out) < 2:
		return "of-" + out
	}
	return out
}

// idNuevo devuelve un id libre para el texto dado: el slug, o con -2, -3… si ya existe.
func (e *Edificio) idNuevo(texto string) string {
	base := slug(texto)
	if e.buscar(base) == nil {
		return base
	}
	for n := 2; ; n++ {
		suf := fmt.Sprintf("-%d", n)
		b := base
		if len(b)+len(suf) > 40 {
			b = strings.TrimRight(b[:40-len(suf)], "-")
		}
		if c := b + suf; e.buscar(c) == nil {
			return c
		}
	}
}

func (e *Edificio) buscar(id string) *Oficina {
	if !IDValido(id) {
		return nil
	}
	for _, o := range e.oficinas {
		if o.ID == id {
			return o
		}
	}
	return nil
}
