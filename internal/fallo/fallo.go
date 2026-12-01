// Package fallo guarda lo que la persona decidió en cada disputa entre IAs, y
// de ahí saca a quién creerle.
//
// # LA DISPUTA
//
// Dos notas se contradicen (lo detecta el lint, con un modelo o con Jev). Si
// las escribieron dos IAs distintas, es una disputa: "Claude dice esto,
// ChatGPT dice lo contrario". Los abogados no hablan entre ellos: la persona
// decide, en la bandeja, quién tiene razón. Hay cuatro fallos posibles:
//
//	a        tiene razón la primera; la segunda se retira
//	b        tiene razón la segunda; la primera se retira
//	ambas    no era una contradicción de verdad; las dos quedan
//	ninguna  las dos estaban mal; las dos se retiran
//
// # A QUIÉN CREERLE
//
// Cada fallo queda en `.cogo/fallos.jsonl`, append-only. Contar cuántas
// disputas ganó cada IA, y en qué tema (el tipo de nota), es el historial de a
// quién creerle: de TU proyecto, no de un benchmark público.
//
// Es información para la persona y nada más. No sube ni baja ningún color: el
// color sale de la evidencia, y que una IA haya acertado antes no prueba que
// acierte ahora. Y con pocos fallos no opina: el piso de Wilson con tres
// disputas es casi cero, gane quien gane.
package fallo

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/calibracion"
)

// Los cuatro fallos.
const (
	GanaA   = "a"
	GanaB   = "b"
	Ambas   = "ambas"
	Ninguna = "ninguna"
)

// Valido dice si g es uno de los cuatro fallos.
func Valido(g string) bool { return g == GanaA || g == GanaB || g == Ambas || g == Ninguna }

// MinimoParaOpinar es cuántas disputas decididas hacen falta para mostrar un
// piso de acierto en vez de "pocos datos".
const MinimoParaOpinar = 5

// Fallo es una decisión de la persona sobre una disputa.
type Fallo struct {
	Disputa string    `json:"disputa"`
	A       string    `json:"a"`
	B       string    `json:"b"`
	AutorA  string    `json:"autor_a"`
	AutorB  string    `json:"autor_b"`
	Tema    string    `json:"tema,omitempty"` // el tipo de nota: decision, bug, command…
	Ganador string    `json:"ganador"`
	Quien   string    `json:"quien"`
	Cuando  time.Time `json:"cuando"`
}

// Store es el archivo de fallos.
type Store struct {
	ruta string
	mu   sync.Mutex
}

func Abrir(vault string) *Store {
	return &Store{ruta: filepath.Join(vault, ".cogo", "fallos.jsonl")}
}

// Anotar agrega un fallo.
func (s *Store) Anotar(f Fallo) error {
	if !Valido(f.Ganador) {
		return fmt.Errorf("fallo: %q no es un fallo (a, b, ambas o ninguna)", f.Ganador)
	}
	if strings.TrimSpace(f.Disputa) == "" || f.A == "" || f.B == "" {
		return fmt.Errorf("fallo: falta la disputa o sus notas")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.ruta), 0o700); err != nil {
		return err
	}
	fh, err := os.OpenFile(s.ruta, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer fh.Close()
	b, _ := json.Marshal(f)
	_, err = fh.Write(append(b, '\n'))
	return err
}

// Leer devuelve todos los fallos, del más viejo al más nuevo.
func (s *Store) Leer() []Fallo {
	s.mu.Lock()
	defer s.mu.Unlock()
	fh, err := os.Open(s.ruta)
	if err != nil {
		return nil
	}
	defer fh.Close()
	var out []Fallo
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var f Fallo
		if json.Unmarshal(sc.Bytes(), &f) == nil && Valido(f.Ganador) {
			out = append(out, f)
		}
	}
	return out
}

// Cuenta es el récord de una IA, en total o en un tema.
type Cuenta struct {
	Ganadas  int `json:"ganadas"`
	Perdidas int `json:"perdidas"`
	// Empates son las disputas que la persona dijo que no eran tales ("ambas").
	// No entran en el acierto: nadie tenía razón contra nadie.
	Empates int `json:"empates"`
	// Piso es la cota inferior de Wilson del acierto: lo que los datos SOSTIENEN.
	// Con menos de MinimoParaOpinar disputas decididas, no se calcula.
	Piso       *float64 `json:"piso,omitempty"`
	PocosDatos bool     `json:"pocos_datos"`
}

func (c *Cuenta) cerrar() {
	n := c.Ganadas + c.Perdidas
	c.PocosDatos = n < MinimoParaOpinar
	if !c.PocosDatos {
		p := calibracion.WilsonInferior(c.Ganadas, n)
		c.Piso = &p
	}
}

// Credito es el historial de una IA.
type Credito struct {
	Autor   string            `json:"autor"`
	Total   Cuenta            `json:"total"`
	PorTema map[string]Cuenta `json:"por_tema"`
}

// Historial cuenta, por IA y por tema, las disputas que ganó y perdió. Solo
// cuentan las disputas entre dos IAs distintas: si una se contradijo a sí
// misma, no le ganó a nadie.
func Historial(fallos []Fallo) []Credito {
	por := map[string]*Credito{}
	sumar := func(autor, tema string, f func(*Cuenta)) {
		c, ok := por[autor]
		if !ok {
			c = &Credito{Autor: autor, PorTema: map[string]Cuenta{}}
			por[autor] = c
		}
		f(&c.Total)
		if tema != "" {
			t := c.PorTema[tema]
			f(&t)
			c.PorTema[tema] = t
		}
	}
	gana := func(c *Cuenta) { c.Ganadas++ }
	pierde := func(c *Cuenta) { c.Perdidas++ }
	empata := func(c *Cuenta) { c.Empates++ }
	for _, f := range ultimoPorDisputa(fallos) {
		if f.AutorA == "" || f.AutorB == "" || f.AutorA == f.AutorB {
			continue
		}
		switch f.Ganador {
		case GanaA:
			sumar(f.AutorA, f.Tema, gana)
			sumar(f.AutorB, f.Tema, pierde)
		case GanaB:
			sumar(f.AutorB, f.Tema, gana)
			sumar(f.AutorA, f.Tema, pierde)
		case Ninguna:
			sumar(f.AutorA, f.Tema, pierde)
			sumar(f.AutorB, f.Tema, pierde)
		case Ambas:
			sumar(f.AutorA, f.Tema, empata)
			sumar(f.AutorB, f.Tema, empata)
		}
	}
	out := make([]Credito, 0, len(por))
	for _, c := range por {
		c.Total.cerrar()
		for k, t := range c.PorTema {
			t.cerrar()
			c.PorTema[k] = t
		}
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := out[i].Total.Ganadas+out[i].Total.Perdidas, out[j].Total.Ganadas+out[j].Total.Perdidas
		if ni != nj {
			return ni > nj
		}
		return out[i].Autor < out[j].Autor
	})
	return out
}

// ultimoPorDisputa: si una disputa se reabrió y se volvió a fallar, cuenta el
// último fallo, no los dos. Una persona que cambia de opinión no duplica.
func ultimoPorDisputa(fallos []Fallo) []Fallo {
	idx := map[string]int{}
	var out []Fallo
	for _, f := range fallos {
		clave := f.Disputa + "\x00" + f.A + "\x00" + f.B
		if i, ok := idx[clave]; ok {
			out[i] = f
			continue
		}
		idx[clave] = len(out)
		out = append(out, f)
	}
	return out
}

// NombreDeAutor es cómo se muestra una IA: "token:Claude Code" → "Claude Code".
func NombreDeAutor(a string) string {
	a = strings.TrimSpace(a)
	for _, pre := range []string{"token:", "oauth:", "user:"} {
		if strings.HasPrefix(a, pre) {
			return strings.TrimPrefix(a, pre)
		}
	}
	if a == "" {
		return "sin firma"
	}
	return a
}
