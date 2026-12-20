//go:build linux

package main

import (
	"os"
	"strings"
	"testing"
)

func TestDispositivoDeVeDiscosDistintos(t *testing.T) {
	raiz, err := dispositivoDe("/")
	if err != nil {
		t.Fatal(err)
	}
	proc, err := dispositivoDe("/proc")
	if err != nil {
		t.Fatal(err)
	}
	if raiz == proc {
		t.Error("/proc es otro sistema de archivos que /")
	}
	if _, err := dispositivoDe("/no/existe/seguro"); err == nil {
		t.Error("una ruta que no existe tiene que dar error")
	}
}

// La imagen exige que /edificio sea un volumen de verdad, y no declara un VOLUME anónimo para ese lugar (que
// taparía justo el problema que el chequeo quiere ver).
func TestElDockerfileExigeElVolumenDelEdificio(t *testing.T) {
	b, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Skip("sin Dockerfile en este árbol:", err)
	}
	df := string(b)
	if !strings.Contains(df, "ENV COGO_EDIFICIO_EXIGIR_VOLUMEN=1") {
		t.Error("el Dockerfile tiene que declarar ENV COGO_EDIFICIO_EXIGIR_VOLUMEN=1")
	}
	if strings.Contains(df, `VOLUME ["/edificio"]`) {
		t.Error("el Dockerfile no puede declarar VOLUME para /edificio: el volumen anónimo taparía el aviso")
	}
}
