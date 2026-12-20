//go:build linux

package main

import "syscall"

// atributosDeHijo: si la portería se cae, el kernel mata a las oficinas, para que no queden huérfanas con su
// carpeta abierta.
func atributosDeHijo() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
