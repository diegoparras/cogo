package auth

import "regexp"

// Los ids de oficina del edificio (la misma regla que usa el edificio al crearlas).
const patronID = `[a-z0-9][a-z0-9-]{1,39}`

var (
	reBase = regexp.MustCompile(`^/o/` + patronID + `$`)
	// Una ruta a la que se puede volver después de entrar: de una oficina o del hall, siempre un camino de este mismo
	// sitio (nada de esquemas, hosts, barras invertidas, espacios ni fragmentos: el fragmento lo guarda el navegador).
	reVuelta = regexp.MustCompile(`^(?:/o/` + patronID + `|/edificio)(?:[/?][^\\#\x00-\x20\x7f]*)?$`)
)

// maxVuelta es lo más largo que se acepta como ruta de vuelta.
const maxVuelta = 1024

// BaseDeOficina dice si b es exactamente "/o/<id>": el camino del que cuelga una oficina detrás de la portería.
func BaseDeOficina(b string) bool { return reBase.MatchString(b) }

// RutaDeVuelta valida a dónde llevar a una persona al terminar de entrar. Sólo caminos de este sitio que empiezan
// en /o/<id> o en /edificio: cualquier otra cosa (//evil, https://…, /x) se rechaza, para no abrir una redirección.
func RutaDeVuelta(s string) (string, bool) {
	if len(s) > maxVuelta || !reVuelta.MatchString(s) {
		return "", false
	}
	return s, true
}
