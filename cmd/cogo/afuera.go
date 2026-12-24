package main

import (
	"log"
	"net/http"
	"strings"

	"github.com/diegoparras/cogo/internal/afuera"
	"github.com/diegoparras/cogo/internal/auth"
)

// anotarAfuera es el middleware de la oficina detrás de la portería: en cada pedido de una llave deja anotado en
// .cogo/afuera.json si la llave es de afuera, para que el motor no deje pasar de amarillo lo que declara. Personas
// y raíz no pasan por acá. Si no se puede escribir, se avisa sin contenido y el pedido sigue.
func anotarAfuera(dir string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c := auth.CallerCtx(r.Context()); strings.HasPrefix(c, "token:") {
				if err := afuera.Anotar(dir, c, auth.AfueraCtx(r.Context())); err != nil {
					log.Printf("cogo: no se pudo anotar la lista de llaves de afuera: %v", err)
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
