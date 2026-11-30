package tokens

import (
	"crypto/subtle"
	"errors"
	"strings"
	"time"
)

// Los permisos que otorga el login estándar de MCP (OAuth 2.1).
//
// Cuando la persona aprueba que una app (ChatGPT, Claude…) use COGO, el
// resultado es un Token más del almacén, de tipo "oauth": se ve en Conexiones
// MCP con su perfil, se revoca igual que los demás y queda en la auditoría. La
// diferencia es que lleva dos llaves: una de acceso que vence en una hora y una
// de renovación que rota en cada uso, así una llave robada sirve poco tiempo y
// una de renovación robada se nota (la legítima deja de funcionar).

// KindOAuth marca un permiso otorgado por el login estándar de MCP.
const KindOAuth = "oauth"

// Vidas de las llaves de un permiso OAuth: la de acceso, corta; la de
// renovación, larga pero rotada en cada uso.
const (
	VidaAcceso     = time.Hour
	VidaRenovacion = 30 * 24 * time.Hour
)

// Permiso es lo que el login le entrega al cliente: las dos llaves en claro,
// una sola vez.
type Permiso struct {
	Acceso      string
	Renovacion  string
	VenceAcceso time.Time
	Token       Token // sin hashes
}

// OtorgarOAuth crea el permiso que resulta de que la persona apruebe un
// cliente: una llave de acceso corta y una de renovación.
func (s *Store) OtorgarOAuth(label, clientID, resource, profile, today string) (Permiso, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return Permiso{}, errors.New("la etiqueta no puede estar vacía")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ahora := s.ahora()
	acceso, renovacion := newSecret(), newSecret()
	t := Token{
		ID: newID(), Label: label, Created: today, Profile: profile, Kind: KindOAuth,
		ClientID: clientID, Resource: resource,
		Hash: hashSecret(acceso), AccessExp: ahora.Add(VidaAcceso).Unix(),
		RefreshHash: hashSecret(renovacion), RefreshExp: ahora.Add(VidaRenovacion).Unix(),
	}
	s.toks = append(s.toks, t)
	if err := s.saveLocked(); err != nil {
		s.toks = s.toks[:len(s.toks)-1]
		return Permiso{}, err
	}
	return Permiso{Acceso: acceso, Renovacion: renovacion, VenceAcceso: time.Unix(t.AccessExp, 0), Token: sinHashes(t)}, nil
}

// ErrRenovacion es un intento de renovar que no corresponde: llave desconocida,
// vencida, ya usada, o de otro cliente u otra audiencia.
var ErrRenovacion = errors.New("llave de renovación inválida")

// Renovar cambia una llave de renovación por un par nuevo. La vieja deja de
// servir en el acto (rotación, OAuth 2.1 §4.3.1). Tiene que venir del mismo
// cliente y para la misma audiencia que el permiso.
func (s *Store) Renovar(renovacion, clientID, resource string) (Permiso, error) {
	h := hashSecret(renovacion)
	s.mu.Lock()
	defer s.mu.Unlock()
	ahora := s.ahora()
	for i := range s.toks {
		t := &s.toks[i]
		if t.Kind != KindOAuth || subtle.ConstantTimeCompare([]byte(t.RefreshHash), []byte(h)) != 1 {
			continue
		}
		if t.ClientID != clientID || (resource != "" && t.Resource != resource) || ahora.Unix() >= t.RefreshExp {
			return Permiso{}, ErrRenovacion
		}
		acceso, nueva := newSecret(), newSecret()
		t.Hash, t.AccessExp = hashSecret(acceso), ahora.Add(VidaAcceso).Unix()
		t.RefreshHash, t.RefreshExp = hashSecret(nueva), ahora.Add(VidaRenovacion).Unix()
		if err := s.saveLocked(); err != nil {
			return Permiso{}, err
		}
		return Permiso{Acceso: acceso, Renovacion: nueva, VenceAcceso: time.Unix(t.AccessExp, 0), Token: sinHashes(*t)}, nil
	}
	return Permiso{}, ErrRenovacion
}

func sinHashes(t Token) Token {
	t.Hash, t.RefreshHash = "", ""
	return t
}
