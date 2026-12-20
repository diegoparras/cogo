package web

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"io/fs"
	"net/http"
	"regexp"
	"strings"

	"github.com/diegoparras/cogo/internal/auth"
)

// scriptEnLinea encuentra los <script> sin src del HTML (el cuerpo de cada uno).
var scriptEnLinea = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// politicaDelVisor arma el Content-Security-Policy del index.html. El visor comparte origen con el hall y con
// todas las oficinas del edificio: sin esta política, un XSS en una nota compartida podría pedirle al hall una
// llave sobre la oficina personal de quien la abre. Los scripts en línea (hoy, sólo el del tema) entran por su
// hash, calculado acá del HTML embebido: si alguien cambia ese script, el hash se recalcula solo y la página no
// se rompe en silencio; y si agrega un manejador en línea (onclick=), la prueba de integridad lo frena.
func politicaDelVisor(html string) string {
	var hashes []string
	for _, m := range scriptEnLinea.FindAllStringSubmatch(html, -1) {
		// El navegador normaliza los fines de línea al leer el HTML; el hash es del texto ya normalizado.
		suma := sha256.Sum256([]byte(strings.ReplaceAll(m[1], "\r\n", "\n")))
		hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(suma[:])+"'")
	}
	script := "script-src 'self'"
	if len(hashes) > 0 {
		script += " " + strings.Join(hashes, " ")
	}
	return "default-src 'self'; " + script + "; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
		"connect-src 'self'; base-uri 'self'; frame-ancestors 'none'"
}

// idOficina es la regla de los ids de oficina del edificio.
var idOficina = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)

// baseDelPedido es el valor del <base href> para este pedido: "/" a secas, o
// "/o/<id>/" cuando la portería dice (HdrBase) que el visor cuelga de una
// oficina (sólo se le cree si el pedido llegó por la portería). Lo que no cumple la regla no se inserta: cae a "/".
func baseDelPedido(r *http.Request) string {
	if !auth.DetrasDePorteriaReq(r) {
		return "/" // fuera de la portería el encabezado lo escribe cualquiera: no se le cree
	}
	b := r.Header.Get(auth.HdrBase)
	if id, ok := strings.CutPrefix(b, "/o/"); ok && idOficina.MatchString(id) {
		return b + "/"
	}
	return "/"
}

// El caché de los assets del visor.
//
// # EL PROBLEMA
//
// Los archivos del visor salen del embed.FS del binario, y un embed.FS no tiene
// fecha de modificación: los sirve sin ETag ni Last-Modified. El navegador los
// cachea y no tiene con qué revalidarlos, así que se queda con la copia vieja
// para siempre.
//
// La solución anterior era un `?v=3` en el HTML con un comentario que decía
// "subí el número CADA VEZ que toques app.js". Eso no es una solución: es una
// tarea que hay que recordar, y las tareas que hay que recordar se olvidan. Se
// olvidó tres veces en un solo día de trabajo, y el síntoma es de los peores —
// el visor sigue mostrando la versión anterior, sin ningún error, hasta que a
// alguien se le ocurre un Ctrl+F5.
//
// # LA SOLUCIÓN
//
// Un ETag derivado del CONTENIDO, calculado una vez al arrancar. El navegador
// pregunta "¿sigue siendo este?" y recibe un 304 de dos bytes mientras no
// cambie; el día que cambia, recibe el archivo nuevo. Sin números que subir y
// sin nada que recordar.
//
// El hash es FNV, no criptográfico: acá solo hace falta que dos contenidos
// distintos den etiquetas distintas, no resistir a un adversario.
func servidorDeAssets(sub fs.FS) http.Handler {
	etags := map[string]string{}
	_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(sub, p)
		if err != nil {
			return nil
		}
		h := fnv.New64a()
		_, _ = h.Write(b)
		etags["/"+p] = fmt.Sprintf(`"%016x"`, h.Sum64())
		return nil
	})

	// El index.html lleva un <base href="/"> que se cambia en cada pedido según
	// HdrBase; el ETag sale del HTML ya armado, así dos bases no comparten etiqueta.
	indice, _ := fs.ReadFile(sub, "index.html")
	csp := politicaDelVisor(string(indice))

	archivos := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ruta := r.URL.Path
		if ruta == "/" || ruta == "/index.html" {
			html := strings.Replace(string(indice), `<base href="/">`, `<base href="`+baseDelPedido(r)+`">`, 1)
			h := fnv.New64a()
			_, _ = h.Write([]byte(html))
			et := fmt.Sprintf(`"%016x"`, h.Sum64())
			w.Header().Set("ETag", et)
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Security-Policy", csp)
			if r.Header.Get("If-None-Match") == et {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(html))
			return
		}
		if et, ok := etags[ruta]; ok {
			// no-cache NO significa "no lo guardes": significa "guardalo, pero
			// preguntá antes de usarlo". Es exactamente lo que hace falta.
			w.Header().Set("ETag", et)
			w.Header().Set("Cache-Control", "no-cache")
			if r.Header.Get("If-None-Match") == et {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		archivos.ServeHTTP(w, r)
	})
}
