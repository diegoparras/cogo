package main

import (
	"fmt"
	"strings"
)

// modoDeArranque deja elegir el modo con COGO_MODO sin cambiar el comando del contenedor. Hace falta en
// paneles como EasyPanel, que corren el comando a través de una consola (sh) que la imagen no trae: ahí
// el comando no se puede cambiar y la imagen siempre arranca con su CMD, `serve -http :8080`.
// Con COGO_MODO=edificio, `serve` pasa a ser `edificio` con las mismas opciones. Vacío o `serve`, no
// cambia nada. Otro valor es un error, para que una letra mal puesta no deje corriendo el modo de antes.
func modoDeArranque(args []string, modo string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(modo)) {
	case "", "serve":
		return args, nil
	case "edificio":
		if len(args) == 0 || args[0] != "serve" {
			return args, nil
		}
		out := append([]string{"edificio"}, args[1:]...)
		return out, nil
	default:
		return nil, fmt.Errorf("COGO_MODO=%q no se entiende: tiene que ser «edificio» o «serve» (o quedar vacío)", modo)
	}
}
