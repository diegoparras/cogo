package huella

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/diegoparras/cogo/internal/atomico"
)

// Fuente es a quién se le pregunta por las pruebas de una llave.
type Fuente struct {
	Direccion string `json:"direccion"`
	Token     string `json:"token"`
}

// Los errores no repiten ni la dirección ni el token. Los dos primeros se le muestran a la persona.
var (
	ErrDireccion = errors.New("la dirección tiene que empezar con https y no llevar usuario ni nada después de un signo de pregunta")
	ErrToken     = errors.New("el token no puede estar vacío ni tener espacios")
	errFuentes   = errors.New("huella: el archivo de memorias conectadas no se entiende")
)

var muFuentes sync.Mutex

// local abre la puerta a http y a la red de la casa. Sólo para pruebas.
func local() bool { return os.Getenv("COGO_HUELLAS_LOCAL") == "1" }

func validarDireccion(d string) error {
	u, err := url.Parse(d)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(d, "#") ||
		u.Scheme != "https" && !(u.Scheme == "http" && local()) {
		return ErrDireccion
	}
	return nil
}

func rutaFuentes(dir string) string { return filepath.Join(dir, ".cogo", "huellas-fuentes.json") }

// Fuentes devuelve las memorias conectadas, por llave. Sin archivo, ninguna.
func Fuentes(dir string) (map[string]Fuente, error) {
	out := map[string]Fuente{}
	b, err := os.ReadFile(rutaFuentes(dir))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(b, &out) != nil {
		return nil, errFuentes
	}
	return out, nil
}

func cambiarFuentes(dir string, cambiar func(map[string]Fuente)) error {
	muFuentes.Lock()
	defer muFuentes.Unlock()
	m, err := Fuentes(dir)
	if err != nil {
		return err
	}
	cambiar(m)
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomico.Escribir(rutaFuentes(dir), b, 0o600)
}

// PonerFuente conecta (o cambia) la memoria de una llave.
func PonerFuente(dir, llave string, f Fuente) error {
	if err := validarDireccion(f.Direccion); err != nil {
		return err
	}
	if f.Token == "" || strings.ContainsFunc(f.Token, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return ErrToken
	}
	return cambiarFuentes(dir, func(m map[string]Fuente) { m[llave] = f })
}

// SacarFuente la desconecta.
func SacarFuente(dir, llave string) error {
	return cambiarFuentes(dir, func(m map[string]Fuente) { delete(m, llave) })
}
