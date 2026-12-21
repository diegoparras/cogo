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
// El `serve --detras-de-porteria` de una oficina no se toca nunca.
func modoDeArranque(args []string, modo string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(modo)) {
	case "", "serve":
		return args, nil
	case "edificio":
		if len(args) == 0 || args[0] != "serve" || esOficina(args[1:]) {
			return args, nil
		}
		out := append([]string{"edificio"}, args[1:]...)
		return out, nil
	default:
		return nil, fmt.Errorf("COGO_MODO=%q no se entiende: tiene que ser «edificio» o «serve» (o quedar vacío)", modo)
	}
}

// esOficina dice si es el `cogo serve --detras-de-porteria` de una oficina, que nunca pasa a ser edificio
// aunque herede COGO_MODO.
func esOficina(args []string) bool {
	for _, a := range args {
		nombre, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if strings.HasPrefix(a, "-") && nombre == "detras-de-porteria" {
			return true
		}
	}
	return false
}
