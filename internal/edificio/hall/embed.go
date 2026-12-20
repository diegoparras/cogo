// Package hall es la pantalla del edificio: el hall donde cada persona ve y maneja sus oficinas, y quien
// administra ve todo el edificio. Son archivos estáticos (sin framework ni build); lo que muestran lo piden a
// /edificio/api.
package hall

import (
	"embed"
	"fmt"
	"hash/fnv"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed index.html hall.css hall.js
var propios embed.FS

// politica es la política de contenido del hall: todo sale de este mismo sitio y nada se ejecuta en línea.
const politica = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Servir devuelve el manejador de /edificio/…: el hall y sus archivos. `compartidos` trae lo que se reusa del
// visor (escriba-ui.css, fonts.css, cogo.svg, vendor/fonts/…). Sólo GET y HEAD; el contenido lleva ETag.
func Servir(compartidos fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
			return
		}
		nombre := strings.TrimPrefix(r.URL.Path, "/edificio/")
		if nombre == "" {
			nombre = "index.html"
		}
		var (
			b   []byte
			err error
		)
		switch {
		case nombre == "index.html" || nombre == "hall.css" || nombre == "hall.js":
			b, err = propios.ReadFile(nombre)
		case nombre == "escriba-ui.css" || nombre == "fonts.css" || nombre == "cogo.svg" || strings.HasPrefix(nombre, "vendor/fonts/"):
			if strings.Contains(nombre, "..") {
				http.NotFound(w, r)
				return
			}
			b, err = fs.ReadFile(compartidos, nombre)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h := fnv.New64a()
		_, _ = h.Write(b)
		et := fmt.Sprintf(`"%016x"`, h.Sum64())
		cab := w.Header()
		cab.Set("ETag", et)
		cab.Set("Cache-Control", "no-cache")
		cab.Set("Content-Type", tipoDe(nombre))
		if nombre == "index.html" {
			cab.Set("Content-Security-Policy", politica)
		}
		if r.Header.Get("If-None-Match") == et {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write(b)
		}
	})
}

func tipoDe(nombre string) string {
	switch {
	case strings.HasSuffix(nombre, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(nombre, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(nombre, ".js"):
		return "text/javascript; charset=utf-8"
	case strings.HasSuffix(nombre, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(nombre, ".woff2"):
		return "font/woff2"
	}
	return "application/octet-stream"
}
