package huella

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

// Huella es lo que el cliente dice de un recuerdo suyo. Ningún campo admite texto libre.
type Huella struct {
	Accion string `json:"accion"`
	ID     string `json:"id"`
	Fecha  string `json:"fecha,omitempty"`
	Origen string `json:"origen,omitempty"`
	Tipo   string `json:"tipo,omitempty"`
	Prueba string `json:"prueba,omitempty"`
}

const (
	prefijoPrueba = "secretaria://evidencia/"
	formaRef      = `[a-z][a-z_]{0,19}:[A-Za-z0-9_-]{1,80}`
	// MaxPorLlamada es el tope de huellas o ids por vez.
	MaxPorLlamada = 100
	cadaUso       = time.Minute
)

var (
	reRef    = regexp.MustCompile(`^` + formaRef + `$`) // los ids y las referencias tienen la misma forma
	reTipo   = regexp.MustCompile(`^[a-z][a-z_]{0,19}$`)
	rePrueba = regexp.MustCompile(`^` + prefijoPrueba + formaRef + `$`)
)

// El error no repite lo que llegó: lo que no tiene forma no se copia en ningún lado.
var errForma = errors.New("huella: forma inválida")

var errCuantas = fmt.Errorf("huella: van de 1 a %d por llamada", MaxPorLlamada)

// Validar mira la forma de cada campo. Para quitar alcanza el id.
func (h Huella) Validar() error {
	if !reRef.MatchString(h.ID) {
		return errForma
	}
	switch h.Accion {
	case "quitar":
		return nil
	case "nacer", "confirmar", "contradecir":
	default:
		return errForma
	}
	if _, err := time.Parse(time.DateOnly, h.Fecha); err != nil {
		return errForma
	}
	if h.Origen != "human" && h.Origen != "tercero" && h.Origen != "agent" {
		return errForma
	}
	if !reTipo.MatchString(h.Tipo) || h.Prueba != "" && !rePrueba.MatchString(h.Prueba) {
		return errForma
	}
	return nil
}

// Rechazo es una huella de la tanda que no se guardó.
type Rechazo struct {
	Indice int    `json:"indice"`
	Motivo string `json:"motivo"`
}

// Prueba es lo que contestó el cliente sobre una referencia.
type Prueba struct {
	Existe      bool `json:"existe"`
	DeLaPersona bool `json:"de_la_persona"`
}

// evento es una línea del libro. Prev es el sha256 de la línea anterior.
type evento struct {
	Cuando time.Time `json:"cuando"`
	Quien  string    `json:"quien"`
	Huella
	Prev string `json:"prev"`
}

// marca es una huella plegada.
type marca struct {
	fecha, origen, tipo, prueba, juicio string
	conocida                            time.Time // cuándo nació para COGO
	cambiada                            time.Time // lo comprobado antes de esto está viejo
}

type comprobada struct {
	Prueba
	Cuando time.Time `json:"cuando"`
}

// uso es lo que no va a la cadena: cuándo se consultó cada una y qué dio cada prueba. Todo por llave.
type uso struct {
	Consultas map[string]map[string]time.Time  `json:"consultas"`
	Pruebas   map[string]map[string]comprobada `json:"pruebas"`
	Contesto  map[string]time.Time             `json:"contesto"` // la última vez que contestó cada memoria
}

// Libro son las huellas de una oficina.
type Libro struct {
	ruta    string
	rutaUso string
	ahora   func() time.Time

	mu      sync.Mutex
	marcas  map[string]map[string]marca // llave → id; nil mientras no se leyó
	cabeza  string                      // sha256 de la última línea entera
	leidos  int64                       // hasta dónde llegan las líneas enteras
	tamano  int64
	cambio  time.Time
	uso     uso
	usoPend bool
	usoEn   time.Time
}

var (
	muLibros sync.Mutex
	libros   = map[string]*Libro{}
)

// Compartido devuelve el libro de esa carpeta, uno solo por proceso.
func Compartido(dir string) *Libro {
	muLibros.Lock()
	defer muLibros.Unlock()
	clave := filepath.Clean(dir)
	l, ok := libros[clave]
	if !ok {
		l = Abrir(dir, nil)
		libros[clave] = l
	}
	return l
}

// Abrir deja el libro listo sobre `<dir>/.cogo/huellas.jsonl`. `ahora` es el reloj (nil usa la hora real).
func Abrir(dir string, ahora func() time.Time) *Libro {
	if ahora == nil {
		ahora = time.Now
	}
	l := &Libro{
		ruta:    filepath.Join(dir, ".cogo", "huellas.jsonl"),
		rutaUso: filepath.Join(dir, ".cogo", "huellas-uso.json"),
		ahora:   ahora,
	}
	if b, err := os.ReadFile(l.rutaUso); err == nil {
		if err := json.Unmarshal(b, &l.uso); err != nil {
			log.Printf("huella: %s no se entiende y se empieza de cero", l.rutaUso)
			l.uso = uso{}
		}
	}
	if l.uso.Consultas == nil {
		l.uso.Consultas = map[string]map[string]time.Time{}
	}
	if l.uso.Pruebas == nil {
		l.uso.Pruebas = map[string]map[string]comprobada{}
	}
	if l.uso.Contesto == nil {
		l.uso.Contesto = map[string]time.Time{}
	}
	return l
}

func resumir(linea []byte) string {
	s := sha256.Sum256(linea)
	return hex.EncodeToString(s[:])
}

// ponerseAlDia pliega el archivo, sólo si no se leyó o cambió por fuera.
func (l *Libro) ponerseAlDia() error {
	var tamano int64
	var cambio time.Time
	st, err := os.Stat(l.ruta)
	switch {
	case err == nil:
		tamano, cambio = st.Size(), st.ModTime()
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if l.marcas != nil && tamano == l.tamano && cambio.Equal(l.cambio) {
		return nil
	}
	b, err := os.ReadFile(l.ruta)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Lo que queda después del último salto de renglón es una escritura cortada.
	entero := bytes.LastIndexByte(b, '\n') + 1
	if entero < len(b) {
		log.Printf("huella: %s termina en una línea cortada, se ignora", l.ruta)
	}
	l.marcas, l.cabeza = map[string]map[string]marca{}, ""
	for linea := range bytes.Lines(b[:entero]) {
		linea = bytes.TrimSuffix(linea, []byte("\n"))
		l.cabeza = resumir(linea)
		var ev evento
		if json.Unmarshal(linea, &ev) == nil {
			l.plegar(ev)
		}
	}
	l.leidos, l.tamano, l.cambio = int64(entero), tamano, cambio
	return nil
}

// siguiente dice cómo queda una huella después de una acción. false: no queda.
func siguiente(antes marca, habia bool, h Huella, cuando time.Time) (marca, bool) {
	if h.Accion == "quitar" {
		return marca{}, false
	}
	m := marca{fecha: h.Fecha, origen: h.Origen, tipo: h.Tipo, prueba: h.Prueba, conocida: cuando}
	if habia {
		m.conocida, m.cambiada = antes.conocida, antes.cambiada
		if h.Accion != "nacer" && h.Prueba == "" { // juzgar sin mandar la prueba no la borra
			m.prueba = antes.prueba
		}
	}
	switch h.Accion {
	case "confirmar":
		m.juicio = "confirmada"
	case "contradecir":
		m.juicio = "contradicha"
	}
	return m, true
}

func (l *Libro) plegar(ev evento) {
	antes, habia := l.marcas[ev.Quien][ev.ID]
	m, queda := siguiente(antes, habia, ev.Huella, ev.Cuando)
	if !queda {
		delete(l.marcas[ev.Quien], ev.ID)
		return
	}
	if l.marcas[ev.Quien] == nil {
		l.marcas[ev.Quien] = map[string]marca{}
	}
	m.cambiada = ev.Cuando
	l.marcas[ev.Quien][ev.ID] = m
}

// Anotar guarda una tanda. Las que no tienen forma vuelven rechazadas sin frenar a las demás; repetir lo que ya está
// cuenta como guardada y no agrega nada.
func (l *Libro) Anotar(quien string, hs []Huella) (guardadas int, rechazadas []Rechazo, err error) {
	if len(hs) < 1 || len(hs) > MaxPorLlamada {
		return 0, nil, errCuantas
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ponerseAlDia(); err != nil {
		return 0, nil, err
	}
	cuando := l.ahora().UTC()
	cabeza := l.cabeza
	var nuevas bytes.Buffer
	for i, h := range hs {
		if h.Validar() != nil {
			rechazadas = append(rechazadas, Rechazo{Indice: i, Motivo: "forma"})
			continue
		}
		guardadas++
		if h.Accion == "quitar" {
			h = Huella{Accion: h.Accion, ID: h.ID}
		}
		antes, habia := l.marcas[quien][h.ID]
		if m, queda := siguiente(antes, habia, h, cuando); queda == habia && m == antes {
			continue
		}
		ev := evento{Cuando: cuando, Quien: quien, Huella: h, Prev: cabeza}
		linea, err := json.Marshal(ev)
		if err != nil {
			l.marcas = nil // lo plegado ya no es lo del disco: que relea
			return 0, nil, err
		}
		cabeza = resumir(linea)
		nuevas.Write(linea)
		nuevas.WriteByte('\n')
		l.plegar(ev)
		if h.Accion == "quitar" {
			delete(l.uso.Consultas[quien], h.ID)
		}
	}
	if nuevas.Len() > 0 {
		if err := l.agregar(nuevas.Bytes()); err != nil {
			l.marcas = nil
			return 0, nil, err
		}
		l.cabeza = cabeza
	}
	return guardadas, rechazadas, nil
}

func (l *Libro) agregar(b []byte) error {
	if err := os.MkdirAll(filepath.Dir(l.ruta), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.ruta, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// Una línea cortada se saca antes de escribir: pegada a la nueva romperían las dos.
	if l.tamano > l.leidos {
		if err := f.Truncate(l.leidos); err != nil {
			return err
		}
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	l.leidos, l.tamano, l.cambio = st.Size(), st.Size(), st.ModTime()
	return nil
}

// Pendientes son las referencias de esos ids que no se comprobaron en `cada` o desde que la huella cambió.
func (l *Libro) Pendientes(quien string, ids []string, cada time.Duration) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ponerseAlDia(); err != nil {
		log.Printf("huella: %v", err)
		return nil
	}
	ahora := l.ahora()
	var out []string
	visto := map[string]bool{}
	for _, id := range ids {
		m := l.marcas[quien][id]
		ref := strings.TrimPrefix(m.prueba, prefijoPrueba)
		if ref == "" || visto[ref] {
			continue
		}
		if c, ok := l.uso.Pruebas[quien][ref]; !ok || ahora.Sub(c.Cuando) >= cada || c.Cuando.Before(m.cambiada) {
			visto[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

// AnotarPrueba guarda lo que contestó el cliente sobre una referencia. Lo que no se pudo comprobar no se anota.
func (l *Libro) AnotarPrueba(quien, ref string, r Prueba) error {
	return l.anotarPrueba(quien, ref, r, l.ahora())
}

// anotarPrueba toma cuándo se preguntó: un cambio posterior a la pregunta deja vieja la respuesta.
func (l *Libro) anotarPrueba(quien, ref string, r Prueba, preguntada time.Time) error {
	if !reRef.MatchString(ref) {
		return errForma
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.uso.Pruebas[quien] == nil {
		l.uso.Pruebas[quien] = map[string]comprobada{}
	}
	l.uso.Pruebas[quien][ref] = comprobada{r, preguntada.UTC()}
	return l.contestoLocked(quien)
}

func (l *Libro) contestoLocked(quien string) error {
	l.uso.Contesto[quien] = l.ahora().UTC()
	l.usoPend = true
	return l.guardarUso()
}

// UltimaRespuesta es la última vez que la memoria de esa llave contestó bien. Cero si nunca.
func (l *Libro) UltimaRespuesta(quien string) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.uso.Contesto[quien]
}

// guardarUso escribe las consultas y las pruebas como mucho una vez por minuto: perder ese rato sólo cuesta volver a
// comprobar.
func (l *Libro) guardarUso() error {
	ahora := l.ahora()
	if !l.usoPend || ahora.Sub(l.usoEn) < cadaUso {
		return nil
	}
	b, err := json.Marshal(l.uso)
	if err != nil {
		return err
	}
	if err := atomico.Escribir(l.rutaUso, b, 0o600); err != nil {
		return err
	}
	l.usoEn, l.usoPend = ahora, false
	return nil
}

// Verificar recorre la cadena y devuelve el primer eslabón roto. La línea cortada del final no cuenta.
func (l *Libro) Verificar() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, err := os.ReadFile(l.ruta)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	prev, n := "", 0
	for linea := range bytes.Lines(b[:bytes.LastIndexByte(b, '\n')+1]) {
		linea = bytes.TrimSuffix(linea, []byte("\n"))
		n++
		var ev evento
		if json.Unmarshal(linea, &ev) != nil {
			return fmt.Errorf("huella: la línea %d no se entiende", n)
		}
		if ev.Prev != prev {
			return fmt.Errorf("huella: la cadena se rompe en la línea %d", n)
		}
		prev = resumir(linea)
	}
	return nil
}
