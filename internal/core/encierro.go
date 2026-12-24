package core

import (
	"os"
	"path/filepath"
	"strings"
)

// encierro, cuando está puesto, decide qué rutas de archivo puede leer la
// evidencia. Lo instala quien hospeda varias oficinas en un mismo servicio, para
// que una oficina no pueda citar (y por lo tanto leer) los archivos de otra.
// Es el mismo gancho global que SetMotor o SetWriteHook; nil quiere decir sin
// encierro, que es lo de siempre.
var encierro func(path string) bool

// SetEncierro instala el filtro de rutas de evidencia. Pasar nil lo saca.
func SetEncierro(permitido func(path string) bool) { encierro = permitido }

// EncierroEn deja pasar sólo lo que cae dentro de dir.
func EncierroEn(dir string) func(string) bool {
	d := rutaReal(dir)
	return func(p string) bool { return dentroDe(rutaReal(p), d) }
}

// EncierroFuera deja pasar todo menos lo que cae dentro de vedado, salvo lo que
// cae dentro de propio.
func EncierroFuera(vedado, propio string) func(string) bool {
	v, o := rutaReal(vedado), rutaReal(propio)
	return func(p string) bool {
		r := rutaReal(p)
		if !dentroDe(r, v) {
			return true
		}
		return o != "" && dentroDe(r, o)
	}
}

// SeSuperponen dice si dos carpetas son la misma o una cae adentro de la otra, ya con los enlaces simbólicos
// resueltos (la misma resolución del encierro). Una ruta vacía no se superpone con nada.
func SeSuperponen(a, b string) bool {
	ra, rb := rutaReal(a), rutaReal(b)
	return dentroDe(ra, rb) || dentroDe(rb, ra)
}

// permitidaPorEncierro es la consulta que hace resolveRefPath.
func permitidaPorEncierro(path string) bool {
	return encierro == nil || encierro(path)
}

// RutaPermitida dice si el encierro instalado deja usar esa ruta. Sin encierro,
// todo se permite.
func RutaPermitida(path string) bool { return permitidaPorEncierro(path) }

// rutaReal devuelve la ruta absoluta, limpia (sin ..) y con los enlaces
// simbólicos resueltos. Si el archivo no existe, resuelve la carpeta más cercana
// que sí existe y le pega el resto, para que un archivo todavía inexistente
// dentro de un enlace se juzgue por dónde caería de verdad.
func rutaReal(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	resto := ""
	cur := abs
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, resto)
		}
		padre := filepath.Dir(cur)
		if padre == cur {
			return abs
		}
		resto = filepath.Join(filepath.Base(cur), resto)
		cur = padre
	}
}

// dentroDe dice si p es dir o cae adentro de dir. Ambos ya vienen de rutaReal.
func dentroDe(p, dir string) bool {
	if dir == "" || p == "" {
		return false
	}
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
