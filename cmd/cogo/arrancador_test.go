package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func capturarLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &b
}

// Lo último que escribe una oficina al morir (a veces el error que la mató) suele no terminar en salto de línea:
// al cerrar la salida tiene que volcarse, no perderse.
func TestConPrefijoVuelcaElUltimoRenglonSinSalto(t *testing.T) {
	b := capturarLog(t)
	c := &conPrefijo{prefijo: "[ana] "}
	_, _ = c.Write([]byte("uno\ndos sin salto"))
	if strings.Contains(b.String(), "dos sin salto") {
		t.Fatal("antes de cerrar no debería volcarse el renglón a medias")
	}
	c.Volcar()
	if !strings.Contains(b.String(), "[ana] uno") || !strings.Contains(b.String(), "[ana] dos sin salto") {
		t.Fatalf("faltan renglones: %q", b.String())
	}
	c.Volcar() // no repite
	if strings.Count(b.String(), "dos sin salto") != 1 {
		t.Fatalf("se repitió: %q", b.String())
	}
}
