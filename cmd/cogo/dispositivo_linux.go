//go:build linux

package main

import (
	"errors"
	"syscall"
)

// errSinDispositivo es lo que devuelve dispositivoDe donde no hay forma de saber en qué disco vive una carpeta.
var errSinDispositivo = errors.New("sin número de dispositivo en este sistema")

// dispositivoDe devuelve el st_dev de una ruta: dos carpetas con el mismo número están en el mismo sistema de
// archivos. Un volumen o un bind mount de Docker tiene el suyo; la capa del contenedor, el de `/`.
func dispositivoDe(ruta string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(ruta, &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil //nolint:unconvert // el tipo de Dev cambia según la arquitectura
}
