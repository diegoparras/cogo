package web

import "io/fs"

// Compartidos son los archivos del visor que otras pantallas de COGO reusan tal cual (el hall del edificio):
// el sistema de diseño Escriba, las fuentes y el logo. Cuelgan de la raíz del embed.
func Compartidos() fs.FS {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		panic(err)
	}
	return sub
}
