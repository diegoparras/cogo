package edificio

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
)

// Estados de un vínculo.
const (
	VinculoPropuesto = "propuesto"
	VinculoActivo    = "activo"
	VinculoRechazado = "rechazado"
	VinculoCortado   = "cortado"
)

// Vinculo une dos oficinas: lo propone una titular de A, lo acepta una titular de B y lo corta cualquiera de las
// dos. A y B son ids de oficina. PropuestoPor es quien lo propuso; RespondidoPor, quien lo aceptó, lo rechazó o lo
// cortó (si lo cortó el cierre de una oficina, quien la cerró). El es cuándo se propuso. No da acceso a las notas
// de la otra oficina: sólo es el permiso para que se pidan cosas.
type Vinculo struct {
	ID            string `json:"id"`
	A             string `json:"a"`
	B             string `json:"b"`
	Estado        string `json:"estado"`
	PropuestoPor  string `json:"propuesto_por"`
	RespondidoPor string `json:"respondido_por,omitempty"`
	El            string `json:"el"`
	// AceptadoEl es cuándo la otra punta lo aceptó. Se conserva al cortarlo: dice que las dos oficinas llegaron a
	// conocerse, aunque el vínculo ya no esté.
	AceptadoEl string `json:"aceptado_el,omitempty"`
}

// LlegoAActivo dice si el vínculo alguna vez estuvo activo (los de antes del campo AceptadoEl se reconocen por
// seguir activos).
func (v Vinculo) LlegoAActivo() bool { return v.AceptadoEl != "" || v.Estado == VinculoActivo }

var (
	ErrVinculoNoExiste     = errors.New("Ese vínculo no existe.")
	ErrVinculoYaExiste     = errors.New("Esas oficinas ya tienen un vínculo.")
	ErrVinculoConsigoMisma = errors.New("Una oficina no se vincula consigo misma.")
	ErrVinculoEstado       = errors.New("Ese vínculo ya no admite eso.")
)

// vivo dice si el vínculo todavía cuenta: propuesto o activo.
func (v Vinculo) vivo() bool { return v.Estado == VinculoPropuesto || v.Estado == VinculoActivo }

func (v Vinculo) toca(id string) bool { return v.A == id || v.B == id }

// nota es lo que va a la auditoría: el vínculo y las dos puntas, para que se entienda aunque después se borre.
func (v Vinculo) nota() string { return v.ID + ":" + v.A + ">" + v.B }

func (e *Edificio) idVinculoNuevo() string {
	for {
		b := make([]byte, 6)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		id := "vn_" + base64.RawURLEncoding.EncodeToString(b)
		libre := true
		for _, v := range e.vinculos {
			libre = libre && v.ID != id
		}
		if libre {
			return id
		}
	}
}

// ProponerVinculo lo hace una titular de la oficina `desde`, escribiendo la dirección de `hacia`. Quien no es
// titular de `desde` (o `desde` no existe) recibe ErrSinPermiso; una `hacia` que no existe o está cerrada da
// ErrNoExiste sin decir nada más. No puede haber dos vínculos propuestos o activos entre el mismo par, en ningún
// sentido.
func (e *Edificio) ProponerVinculo(correo, desde, hacia string) (Vinculo, error) {
	var out Vinculo
	err := e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		a := e.buscar(desde)
		if a == nil || a.CerradaEl != "" || !esTitular(a, correo) {
			return nil, ErrSinPermiso
		}
		if desde == hacia {
			return nil, ErrVinculoConsigoMisma
		}
		b, err := e.abierta(hacia)
		if err != nil {
			return nil, err
		}
		for _, v := range e.vinculos {
			if v.vivo() && v.toca(a.ID) && v.toca(b.ID) {
				return nil, ErrVinculoYaExiste
			}
		}
		out = Vinculo{ID: e.idVinculoNuevo(), A: a.ID, B: b.ID, Estado: VinculoPropuesto, PropuestoPor: correo, El: e.ts()}
		e.vinculos = append(e.vinculos, out)
		return []entrada{ent(correo, "vinculo.proponer", a.ID, out.nota())}, nil
	})
	if err != nil {
		return Vinculo{}, err
	}
	return out, nil
}

// delPar busca el vínculo y comprueba que la persona esté adentro de una de sus dos oficinas. Si no lo está,
// el vínculo «no existe»: así nadie se entera de los de otras. Devuelve el índice, y las dos oficinas (nil si
// alguna ya no está abierta).
func (e *Edificio) delPar(correo, vinculoID string) (int, *Oficina, *Oficina, error) {
	for i, v := range e.vinculos {
		if v.ID != vinculoID {
			continue
		}
		a, b := e.buscar(v.A), e.buscar(v.B)
		if a != nil && a.CerradaEl != "" {
			a = nil
		}
		if b != nil && b.CerradaEl != "" {
			b = nil
		}
		if (a == nil || indiceMiembro(a, correo) < 0) && (b == nil || indiceMiembro(b, correo) < 0) {
			return 0, nil, nil, ErrVinculoNoExiste
		}
		return i, a, b, nil
	}
	return 0, nil, nil, ErrVinculoNoExiste
}

// ResponderVinculo lo hace una titular de B, la oficina a la que le propusieron: acepta (queda activo) o rechaza.
func (e *Edificio) ResponderVinculo(correo, vinculoID string, acepta bool) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		i, _, b, err := e.delPar(correo, vinculoID)
		if err != nil {
			return nil, err
		}
		if b == nil || !esTitular(b, correo) {
			return nil, ErrSinPermiso
		}
		v := &e.vinculos[i]
		if v.Estado != VinculoPropuesto {
			return nil, ErrVinculoEstado
		}
		v.RespondidoPor = correo
		if !acepta {
			v.Estado = VinculoRechazado
			return []entrada{ent(correo, "vinculo.rechazar", b.ID, v.nota())}, nil
		}
		v.Estado, v.AceptadoEl = VinculoActivo, e.ts()
		return []entrada{ent(correo, "vinculo.aceptar", b.ID, v.nota())}, nil
	})
}

// CortarVinculo lo hace una titular de cualquiera de las dos oficinas, sobre un vínculo activo o propuesto
// (así quien propuso lo retira).
func (e *Edificio) CortarVinculo(correo, vinculoID string) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		i, a, b, err := e.delPar(correo, vinculoID)
		if err != nil {
			return nil, err
		}
		lado := ""
		switch {
		case a != nil && esTitular(a, correo):
			lado = a.ID
		case b != nil && esTitular(b, correo):
			lado = b.ID
		default:
			return nil, ErrSinPermiso
		}
		v := &e.vinculos[i]
		if !v.vivo() {
			return nil, ErrVinculoEstado
		}
		v.Estado, v.RespondidoPor = VinculoCortado, correo
		return []entrada{ent(correo, "vinculo.cortar", lado, v.nota())}, nil
	})
}

// cortarVinculos corta los vínculos propuestos o activos de una oficina que se cierra y devuelve lo que hay que
// anotar. Se llama dentro de cambiar.
func (e *Edificio) cortarVinculos(id, quien string) []entrada {
	var ents []entrada
	for i := range e.vinculos {
		v := &e.vinculos[i]
		if !v.vivo() || !v.toca(id) {
			continue
		}
		v.Estado, v.RespondidoPor = VinculoCortado, quien
		ents = append(ents, ent(quien, "vinculo.cortar", id, v.nota()))
	}
	return ents
}

// sinVinculosDeOficinasQueNoEstan se llama dentro de cambiar con las oficinas que quedan: así un id reusado
// no hereda vínculos viejos.
func (e *Edificio) sinVinculosDeOficinasQueNoEstan(quedan []*Oficina) {
	vivos := e.vinculos[:0:0]
	for _, v := range e.vinculos {
		if e.buscarEn(quedan, v.A) && e.buscarEn(quedan, v.B) {
			vivos = append(vivos, v)
		}
	}
	e.vinculos = vivos
}

// VinculosDe devuelve los vínculos de una oficina, en cualquier estado: propuestos, activos, rechazados y cortados.
// Quien llama decide a quién se los muestra.
func (e *Edificio) VinculosDe(id string) []Vinculo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Vinculo{}
	if !IDValido(id) {
		return out
	}
	for _, v := range e.vinculos {
		if v.toca(id) {
			out = append(out, v)
		}
	}
	return out
}

// Vinculos devuelve todos: es lo que ve quien administra el edificio.
func (e *Edificio) Vinculos() []Vinculo {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Vinculo{}, e.vinculos...)
}
