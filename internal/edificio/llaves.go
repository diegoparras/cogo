package edificio

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Llave es la credencial de un agente para una sola oficina, para siempre. Del secreto sólo se guarda el
// hash (sha256); el secreto en claro se ve una vez, al crearla. Vence es un día AAAA-MM-DD (vacío = nunca).
// Alcance vacío quiere decir todas las herramientas. Revocar no borra: la llave queda con RevocadaEl.
type Llave struct {
	ID          string   `json:"id"`
	Oficina     string   `json:"oficina"`
	Nombre      string   `json:"nombre"`
	Creador     string   `json:"creador"`
	Hash        string   `json:"hash,omitempty"` // no sale en LlavesDe ni en lo que devuelven las demás
	Creada      string   `json:"creada"`
	UltimoUso   string   `json:"ultimo_uso,omitempty"`
	Vence       string   `json:"vence,omitempty"`
	SoloLectura bool     `json:"solo_lectura,omitempty"`
	Alcance     []string `json:"alcance,omitempty"`
	RevocadaEl  string   `json:"revocada_el,omitempty"`
	RevocadaPor string   `json:"revocada_por,omitempty"`
}

var (
	ErrNombreEnUso     = errors.New("Ya hay una llave con ese nombre en esta oficina.")
	ErrLlaveNoExiste   = errors.New("Esa llave no existe.")
	ErrVenceInvalido   = errors.New("El vencimiento tiene que ser una fecha AAAA-MM-DD.")
	ErrAlcanceInvalido = errors.New("El alcance nombra una herramienta que no existe.")
)

const formatoDia = "2006-01-02"

// Permite dice si la llave puede usar la herramienta: con alcance vacío, todas.
func (l Llave) Permite(herramienta string) bool {
	if len(l.Alcance) == 0 {
		return true
	}
	for _, h := range l.Alcance {
		if h == herramienta {
			return true
		}
	}
	return false
}

func (l Llave) revocada() bool { return l.RevocadaEl != "" }

// sinHash devuelve una copia que se puede mostrar o entregar.
func (l Llave) sinHash() Llave {
	l.Hash = ""
	l.Alcance = append([]string(nil), l.Alcance...)
	return l
}

// HerramientasValidas fija los nombres de herramientas que un alcance puede nombrar (los pasa cmd/cogo).
// Sin llamarla, ningún alcance se acepta: una llave sin alcance (todas) sí.
func (e *Edificio) HerramientasValidas(nombres []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.herramientas = map[string]bool{}
	for _, n := range nombres {
		e.herramientas[n] = true
	}
}

func nuevoSecreto() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err) // sin azar del sistema no hay llaves seguras
	}
	return "cogo_" + base64.RawURLEncoding.EncodeToString(b)
}

func hashSecreto(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (e *Edificio) idLlaveNuevo() string {
	for {
		b := make([]byte, 6)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		id := "lk_" + base64.RawURLEncoding.EncodeToString(b)
		libre := true
		for _, l := range e.llaves {
			libre = libre && l.ID != id
		}
		if libre {
			return id
		}
	}
}

func (e *Edificio) hoy() string { return e.ahora().UTC().Format(formatoDia) }

// CrearLlave la crea quien está adentro de la oficina (titular o miembro). Devuelve el secreto en claro, que
// no se guarda ni se anota en ningún lado, y la llave sin hash. El nombre no se repite dentro de la oficina,
// ni siquiera con una llave revocada.
func (e *Edificio) CrearLlave(correo, id, nombre, vence string, soloLectura bool, alcance []string) (string, Llave, error) {
	var secreto string
	var out Llave
	err := e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		o, err := e.abierta(id)
		if err != nil {
			return nil, err
		}
		if indiceMiembro(o, correo) < 0 {
			return nil, ErrSinPermiso
		}
		nombre = strings.TrimSpace(nombre)
		if nombre == "" {
			return nil, ErrNombreVacio
		}
		for _, l := range e.llaves {
			if l.Oficina == o.ID && strings.EqualFold(l.Nombre, nombre) {
				return nil, ErrNombreEnUso
			}
		}
		vence = strings.TrimSpace(vence)
		if vence != "" {
			if _, err := time.Parse(formatoDia, vence); err != nil {
				return nil, ErrVenceInvalido
			}
		}
		for _, h := range alcance {
			if !e.herramientas[h] {
				return nil, ErrAlcanceInvalido
			}
		}
		secreto = nuevoSecreto()
		l := Llave{ID: e.idLlaveNuevo(), Oficina: o.ID, Nombre: nombre, Creador: correo, Hash: hashSecreto(secreto),
			Creada: e.ts(), Vence: vence, SoloLectura: soloLectura, Alcance: append([]string(nil), alcance...)}
		e.llaves = append(e.llaves, l)
		out = l.sinHash()
		return []entrada{ent(correo, "llave.crear", o.ID, l.ID)}, nil
	})
	if err != nil {
		return "", Llave{}, err
	}
	return secreto, out, nil
}

// RevocarLlave la hace una titular de la oficina de la llave, o quien la creó mientras siga adentro.
// Revocar dos veces no hace nada.
func (e *Edificio) RevocarLlave(correo, llaveID string) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		for i := range e.llaves {
			l := &e.llaves[i]
			if l.ID != llaveID {
				continue
			}
			o := e.buscar(l.Oficina)
			if o == nil || indiceMiembro(o, correo) < 0 || (!esTitular(o, correo) && l.Creador != correo) {
				return nil, ErrSinPermiso
			}
			if l.revocada() {
				return nil, nil
			}
			l.RevocadaEl, l.RevocadaPor = e.ts(), correo
			return []entrada{ent(correo, "llave.revocar", l.Oficina, l.ID)}, nil
		}
		return nil, ErrLlaveNoExiste
	})
}

// revocarLlaves revoca las llaves vivas que cumplen sel y devuelve lo que hay que anotar. Se llama dentro de cambiar.
func (e *Edificio) revocarLlaves(quien string, sel func(Llave) bool) []entrada {
	var ents []entrada
	for i := range e.llaves {
		l := &e.llaves[i]
		if l.revocada() || !sel(*l) {
			continue
		}
		l.RevocadaEl, l.RevocadaPor = e.ts(), quien
		ents = append(ents, ent(quien, "llave.revocar", l.Oficina, l.ID))
	}
	return ents
}

// VerificarLlave busca el secreto por su hash, en tiempo constante, y descarta las vencidas, las revocadas y las
// de una oficina que ya no está abierta. Anota el último uso a lo sumo una vez por día; si no se puede guardar,
// la llave entra igual. Devuelve la llave sin hash.
func (e *Edificio) VerificarLlave(secreto string) (Llave, bool) {
	h := []byte(hashSecreto(secreto))
	e.mu.Lock()
	defer e.mu.Unlock()
	var hallada *Llave
	for i := range e.llaves {
		if subtle.ConstantTimeCompare([]byte(e.llaves[i].Hash), h) == 1 {
			hallada = &e.llaves[i]
		}
	}
	if hallada == nil || hallada.revocada() || (hallada.Vence != "" && e.hoy() > hallada.Vence) {
		return Llave{}, false
	}
	if o := e.buscar(hallada.Oficina); o == nil || o.CerradaEl != "" {
		return Llave{}, false
	}
	if hoy := e.hoy(); !strings.HasPrefix(hallada.UltimoUso, hoy) {
		previo := hallada.UltimoUso
		hallada.UltimoUso = e.ts()
		if e.guardar() != nil {
			hallada.UltimoUso = previo
			_ = e.guardar()
		}
	}
	return hallada.sinHash(), true
}

// LlavesDe devuelve todas las llaves de la oficina, revocadas incluidas y sin hash.
func (e *Edificio) LlavesDe(id string) []Llave {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Llave{}
	for _, l := range e.llaves {
		if l.Oficina == id {
			out = append(out, l.sinHash())
		}
	}
	return out
}
