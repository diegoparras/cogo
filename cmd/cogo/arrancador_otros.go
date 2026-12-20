//go:build !linux

package main

import "syscall"

// atributosDeHijo: fuera de Linux no hay Pdeathsig; el edificio corre en Linux, esto sólo deja compilar.
func atributosDeHijo() *syscall.SysProcAttr { return nil }
