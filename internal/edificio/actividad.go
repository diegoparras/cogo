package edificio

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// La actividad de cada llave vive en memoria: la portería anota la hora, el programa y la última herramienta de
// cada pedido sin tocar el disco, y cada tanto (y al apagar) lo pasa todo a llaves.json en una sola escritura.

const (
	// ventanaActiva es cuánto después de su último pedido una llave sigue figurando activa.
	ventanaActiva = 10 * time.Minute
	// ventanaReciente es cuánto después sigue figurando reciente; pasado eso, dormida.
	ventanaReciente = 24 * time.Hour
	// topePrograma es lo más largo que se guarda del nombre de un programa (viene de afuera).
	topePrograma = 120
)

type usoLlave struct {
	hora        time.Time
	programa    string
	herramienta string
	// horaHerramienta es cuándo se anotó la última herramienta (un pedido sin herramienta no la renueva).
	horaHerramienta time.Time
	sucio           bool // hay algo anotado que todavía no bajó a disco
}

// EstadoAgente es cómo figura una llave en el hall.
type EstadoAgente struct {
	Estado      string // activo, reciente, dormido o nunca
	Escribiendo bool
}

// HerramientasDeLectura fija los nombres de herramientas que no escriben (los pasa cmd/cogo): una llave activa
// cuya última herramienta no está acá figura como «escribiendo».
func (e *Edificio) HerramientasDeLectura(nombres []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lectura = map[string]bool{}
	for _, n := range nombres {
		e.lectura[n] = true
	}
}

// limpiarPrograma saca los caracteres de control, recorta los espacios y corta a 120 letras: el texto lo manda
// el programa del otro lado.
func limpiarPrograma(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > topePrograma {
		s = strings.TrimSpace(string(r[:topePrograma]))
	}
	return s
}

// AnotarUso anota en memoria que la llave se usó ahora. El programa y la herramienta se guardan sólo si no
// vienen vacíos (uno vacío no borra el que ya se conocía). No toca el disco.
func (e *Edificio) AnotarUso(llaveID, programa, herramienta string) {
	programa = limpiarPrograma(programa)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.uso == nil {
		e.uso = map[string]*usoLlave{}
	}
	u := e.uso[llaveID]
	if u == nil {
		u = &usoLlave{}
		e.uso[llaveID] = u
	}
	u.hora = e.ahora()
	if programa != "" {
		u.programa = programa
	}
	if herramienta != "" {
		u.herramienta = herramienta
		u.horaHerramienta = u.hora
	}
	u.sucio = true
}

// BajarActividad pasa lo anotado a UltimoUso, Programa y UltimaHerramienta de cada llave, en una sola
// escritura. Sin nada nuevo anotado, no escribe. Si la escritura falla, lo anotado queda para el próximo intento.
func (e *Edificio) BajarActividad() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	cambio := false
	previas := make([]Llave, len(e.llaves))
	copy(previas, e.llaves)
	for i := range e.llaves {
		u := e.uso[e.llaves[i].ID]
		if u == nil || !u.sucio {
			continue
		}
		l := &e.llaves[i]
		l.UltimoUso = u.hora.UTC().Format(time.RFC3339)
		if u.programa != "" {
			l.Programa = u.programa
		}
		if u.herramienta != "" {
			l.UltimaHerramienta = u.herramienta
		}
		cambio = true
	}
	if !cambio {
		return nil
	}
	v := e.llaves
	b, err := json.MarshalIndent(v, "", "  ")
	if err == nil {
		err = escribir(filepath.Join(e.dir, "llaves.json"), b, 0o600)
	}
	if err != nil {
		copy(e.llaves, previas)
		return err
	}
	for _, u := range e.uso {
		u.sucio = false
	}
	return nil
}

// ActividadDe devuelve la llave con la actividad de memoria encima, para mostrarla.
func (e *Edificio) ActividadDe(l Llave) Llave {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.conActividad(l)
}

func (e *Edificio) conActividad(l Llave) Llave {
	u := e.uso[l.ID]
	if u == nil {
		return l
	}
	l.UltimoUso = u.hora.UTC().Format(time.RFC3339)
	if u.programa != "" {
		l.Programa = u.programa
	}
	if u.herramienta != "" {
		l.UltimaHerramienta = u.herramienta
	}
	return l
}

// EstadoDe dice cómo figura la llave a esa hora. «Activo» sale sólo de lo anotado en memoria desde que arrancó
// la portería: lo que viene de disco da reciente, dormido o nunca (después de un reinicio nadie figura activo
// hasta su próximo pedido).
func (e *Edificio) EstadoDe(l Llave, ahora time.Time) EstadoAgente {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.uso[l.ID]
	l = e.conActividad(l)
	if l.UltimoUso == "" {
		return EstadoAgente{Estado: "nunca"}
	}
	t, err := time.Parse(time.RFC3339, l.UltimoUso)
	if err != nil {
		return EstadoAgente{Estado: "nunca"}
	}
	hace := ahora.Sub(t)
	switch {
	case u != nil && hace < ventanaActiva:
		escribe := l.UltimaHerramienta != "" && !e.lectura[l.UltimaHerramienta] &&
			!u.horaHerramienta.IsZero() && ahora.Sub(u.horaHerramienta) < ventanaActiva
		return EstadoAgente{Estado: "activo", Escribiendo: escribe}
	case hace < ventanaReciente:
		return EstadoAgente{Estado: "reciente"}
	}
	return EstadoAgente{Estado: "dormido"}
}
