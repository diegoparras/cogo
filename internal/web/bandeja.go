package web

// La bandeja: lo único que necesita a la persona.
//
// COGO+ se usa sin mirarlo, salvo cuando hay que decidir. Hay dos cosas así:
//
//   - Disputas. Dos notas se contradicen. Si las escribieron dos IAs distintas,
//     la persona decide quién tiene razón; la que pierde se retira y el fallo
//     queda en el historial de a quién creerle (internal/fallo).
//   - Permisos. Una IA pidió hacer algo que COGO no autoriza, desde un cliente
//     que no sabe preguntarle a la persona. El pedido espera acá; si la persona
//     lo aprueba, el agente reintenta citando el recibo y pasa una sola vez.
//
// Las dos son del dueño (ver rutasDeAdministracion en cmd/cogo/security.go): una
// IA no puede fallar su propia disputa ni aprobarse su propio permiso.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/contra"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/decision"
	"github.com/diegoparras/cogo/internal/fallo"
)

type ladoDisputa struct {
	ID     string `json:"id"`
	Claim  string `json:"claim"`
	Autor  string `json:"autor"`
	Nombre string `json:"nombre"`
	Tipo   string `json:"tipo,omitempty"`
	Color  string `json:"color,omitempty"`
}

type disputaVista struct {
	ID       string      `json:"id"`
	A        ladoDisputa `json:"a"`
	B        ladoDisputa `json:"b"`
	Razon    string      `json:"razon"`
	Detecta  string      `json:"detectada"`
	EntreIAs bool        `json:"entre_ias"` // dos autores distintos: una disputa de verdad
}

type permisoVista struct {
	Recibo string    `json:"recibo"`
	Accion string    `json:"accion"`
	Pedida time.Time `json:"pedida"`
	Vence  time.Time `json:"vence"`
}

func (s *Server) handleBandeja(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	vault, ok := s.load(w)
	if !ok {
		return
	}
	verdicts := core.EvaluateVault(vault, s.contras(), s.today())
	lado := func(id string) ladoDisputa {
		n, ok := vault[id]
		if !ok {
			return ladoDisputa{ID: id, Claim: "(nota eliminada)", Nombre: "sin firma"}
		}
		l := ladoDisputa{ID: id, Claim: core.Claim(n), Autor: n.Author, Nombre: fallo.NombreDeAutor(n.Author), Tipo: n.Type}
		if v, ok := verdicts[id]; ok {
			l.Color = v.Color.String()
		}
		return l
	}
	disputas := []disputaVista{}
	for _, c := range s.contra.List() {
		if c.Status != contra.StatusOpen {
			continue
		}
		d := disputaVista{ID: c.ID, A: lado(c.A), B: lado(c.B), Razon: c.Reason, Detecta: c.Detected}
		d.EntreIAs = d.A.Autor != "" && d.B.Autor != "" && d.A.Autor != d.B.Autor
		disputas = append(disputas, d)
	}
	// Las disputas entre IAs primero: son las que alimentan a quién creerle.
	sort.SliceStable(disputas, func(i, j int) bool { return disputas[i].EntreIAs && !disputas[j].EntreIAs })

	permisos := []permisoVista{}
	for id, d := range decision.Abrir(s.dir).Estados(time.Now().UTC()) {
		if d.Via == decision.ViaBandeja && d.Estado == decision.Pendiente {
			permisos = append(permisos, permisoVista{Recibo: id, Accion: d.Accion, Pedida: d.Pedida, Vence: d.Pedida.Add(decision.VenceBandeja)})
		}
	}
	sort.Slice(permisos, func(i, j int) bool { return permisos[i].Pedida.After(permisos[j].Pedida) })

	fallos := fallo.Abrir(s.dir).Leer()
	credito := fallo.Historial(fallos)
	nombres := map[string]string{}
	for _, c := range credito {
		nombres[c.Autor] = fallo.NombreDeAutor(c.Autor)
	}
	recientes := fallos
	if len(recientes) > 10 {
		recientes = recientes[len(recientes)-10:]
	}
	writeJSON(w, map[string]any{
		"ok": true, "disputas": disputas, "herramientas_nuevas": s.catalogo().Pendientes(), "permisos": permisos,
		"credito": credito, "nombres": nombres, "minimo": fallo.MinimoParaOpinar,
		"fallos": len(fallos), "recientes": recientes,
	})
}

// handleFallo aplica la decisión de la persona sobre una disputa.
func (s *Server) handleFallo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Disputa string `json:"disputa"`
		Ganador string `json:"ganador"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || !fallo.Valido(in.Ganador) {
		http.Error(w, "se espera {disputa, ganador: a|b|ambas|ninguna}", http.StatusBadRequest)
		return
	}
	var item contra.Item
	hay := false
	for _, c := range s.contra.List() {
		if c.ID == in.Disputa && c.Status == contra.StatusOpen {
			item, hay = c, true
		}
	}
	if !hay {
		http.Error(w, "esa disputa no está abierta", http.StatusNotFound)
		return
	}
	vault, ok := s.load(w)
	if !ok {
		return
	}
	a, b := vault[item.A], vault[item.B]
	if a == nil || b == nil {
		http.Error(w, "una de las notas ya no existe", http.StatusConflict)
		return
	}
	f := fallo.Fallo{Disputa: item.ID, A: item.A, B: item.B, AutorA: a.Author, AutorB: b.Author,
		Ganador: in.Ganador, Quien: auth.Caller(r), Cuando: time.Now().UTC()}
	if a.Type == b.Type {
		f.Tema = a.Type
	}
	// Primero lo que cambia el vault: si falla, no queda un fallo anotado que
	// no se aplicó.
	var retirar []*core.Note
	switch in.Ganador {
	case fallo.GanaA:
		retirar = []*core.Note{b}
	case fallo.GanaB:
		retirar = []*core.Note{a}
	case fallo.Ninguna:
		retirar = []*core.Note{a, b}
	}
	var retiradas []string
	for _, n := range retirar {
		if err := s.cambiarEstado(n, core.StateRetracted); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		retiradas = append(retiradas, n.ID)
	}
	if in.Ganador == fallo.Ambas {
		s.contra.Dismiss(item.ID) // no era una contradicción: no vuelve a marcarse
	} else {
		s.contra.ResolveOn(item.ID, s.today().String())
	}
	s.mu.Lock()
	s.contradictions = s.contra.OpenNoteSet()
	s.mu.Unlock()
	if err := fallo.Abrir(s.dir).Anotar(f); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "fallo": f, "retiradas": retiradas})
}

// handlePermiso aprueba o rechaza un pedido que espera en la bandeja.
func (s *Server) handlePermiso(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Recibo  string `json:"recibo"`
		Aprobar bool   `json:"aprobar"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || strings.TrimSpace(in.Recibo) == "" {
		http.Error(w, "se espera {recibo, aprobar}", http.StatusBadRequest)
		return
	}
	ahora := time.Now().UTC()
	dec := decision.Abrir(s.dir)
	d, ok := dec.Estados(ahora)[in.Recibo]
	if !ok || d.Via != decision.ViaBandeja || d.Estado != decision.Pendiente {
		http.Error(w, "ese pedido no está esperando en la bandeja", http.StatusNotFound)
		return
	}
	estado := decision.Rechazada
	if in.Aprobar {
		estado = decision.Aprobada
	}
	if err := dec.Resolver(in.Recibo, estado, auth.Caller(r), ahora); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "recibo": in.Recibo, "estado": estado, "usable_hasta": ahora.Add(decision.Vence)})
}
