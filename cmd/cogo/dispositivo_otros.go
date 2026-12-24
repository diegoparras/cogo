//go:build !linux

package main

import "errors"

// errSinDispositivo: fuera de Linux no hay st_dev; el chequeo del volumen no aplica (el edificio corre en Linux).
var errSinDispositivo = errors.New("sin número de dispositivo en este sistema")

func dispositivoDe(string) (uint64, error) { return 0, errSinDispositivo }
