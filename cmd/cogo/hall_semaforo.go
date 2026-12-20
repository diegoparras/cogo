package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/edificio"
)

// semaforo es el conteo de notas por color de una oficina (verdes, amarillas, rojas, sin evaluar). Es lo único
// que el hall sabe de lo que hay adentro: cuántas, no cuáles ni qué dicen.
type semaforo struct {
	Colores map[string]int `json:"colores"`
	Total   int            `json:"total"`
	// Visto es cuándo se le preguntó a la oficina. Si es viejo, la oficina está apagada y es lo último que se supo.
	Visto string `json:"visto"`
}

const (
	topeSemaforo     = 2 * time.Second  // cuánto se espera a una oficina para pintar el hall
	vigenciaSemaforo = 20 * time.Second // cada cuánto se le vuelve a preguntar a una oficina prendida
)

// semaforos guarda en memoria de la portería el último semáforo visto de cada oficina: así una apagada muestra el
// último que se vio sin tener que prenderla.
type semaforos struct {
	mu      sync.Mutex
	vistos  map[string]semaforo
	pedidos map[string]time.Time
	cliente *http.Client
}

func nuevosSemaforos() *semaforos {
	return &semaforos{vistos: map[string]semaforo{}, pedidos: map[string]time.Time{},
		cliente: &http.Client{Timeout: topeSemaforo, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (s *semaforos) ultimo(id string) *semaforo {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vistos[id]
	if !ok {
		return nil
	}
	return &v
}

// debePedir marca que se va a pedir ahora, si hace falta: así dos pedidos del hall juntos no le pegan dos veces.
func (s *semaforos) debePedir(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.pedidos[id]; ok && time.Since(t) < vigenciaSemaforo {
		return false
	}
	s.pedidos[id] = time.Now()
	return true
}

// pedir le pregunta a la oficina prendida cuántas notas tiene de cada color: usa el mismo endpoint que el visor
// (/api/notes con sus facetas). No prende nada ni cuenta como trabajo; si la oficina no contesta a tiempo o
// contesta mal, queda el último semáforo visto.
func (s *semaforos) pedir(ctx context.Context, enc *edificio.Encargado, id string) {
	direccion, secreto, ok := enc.Mirar(id)
	if !ok {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+direccion+"/api/notes?limit=1", nil)
	if err != nil {
		return
	}
	req.Header.Set(auth.HdrSecreto, secreto)
	req.Header.Set(auth.HdrQuien, "user:hall")
	req.Header.Set(auth.HdrSoloLectura, "1")
	req.Header.Set(auth.HdrTitular, "0")
	resp, err := s.cliente.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var cuerpo struct {
		Total  int `json:"total"`
		Facets struct {
			Colors []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"colors"`
		} `json:"facets"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&cuerpo) != nil {
		return
	}
	v := semaforo{Colores: map[string]int{}, Total: cuerpo.Total, Visto: time.Now().UTC().Format(time.RFC3339)}
	for _, c := range cuerpo.Facets.Colors {
		v.Colores[c.Name] = c.Count
	}
	s.mu.Lock()
	s.vistos[id] = v
	s.mu.Unlock()
}
