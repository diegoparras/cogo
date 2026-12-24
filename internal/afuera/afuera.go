// Package afuera lleva la lista de los emisores "de afuera": llaves de agentes que no son de quien dirige la
// oficina. Lo que un emisor de afuera declara como verificado no pasa de amarillo (diseño 7.4). La lista vive en
// .cogo/afuera.json de la oficina y la mantiene el middleware que corre detrás de la portería.
package afuera

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const archivo = "afuera.json"

var mu sync.Mutex

// pendientes guarda, por carpeta, lo que no se pudo escribir en disco (emisor → si es de afuera). Se suma a lo del
// archivo al leer: si no se puede escribir la lista, el emisor de afuera igual sigue penalizado (falla cerrado).
var pendientes = map[string]map[string]bool{}

func ruta(dir string) string { return filepath.Join(dir, ".cogo", archivo) }

// leer es lo del archivo más lo que no se pudo escribir todavía.
func leer(dir string) map[string]bool {
	out := leerArchivo(dir)
	for e, esAfuera := range pendientes[dir] {
		if esAfuera {
			out[e] = true
		} else {
			delete(out, e)
		}
	}
	return out
}

func leerArchivo(dir string) map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(ruta(dir))
	if err != nil {
		return out
	}
	var lista []string
	if json.Unmarshal(b, &lista) != nil {
		return out
	}
	for _, e := range lista {
		out[e] = true
	}
	return out
}

// Emisores devuelve el conjunto de emisores de afuera. Sin archivo o con un archivo roto, vacío.
func Emisores(dir string) map[string]bool {
	mu.Lock()
	defer mu.Unlock()
	return leer(dir)
}

// Anotar pone o saca a un emisor de la lista. Sólo escribe si la lista cambia; la escritura es atómica
// (archivo temporal y renombrar).
func Anotar(dir, emisor string, esAfuera bool) error {
	if emisor == "" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	set := leer(dir)
	if set[emisor] == esAfuera {
		return nil
	}
	if err := escribir(dir, set, emisor, esAfuera); err != nil {
		if pendientes[dir] == nil {
			pendientes[dir] = map[string]bool{}
		}
		pendientes[dir][emisor] = esAfuera
		return err
	}
	delete(pendientes, dir) // lo pendiente ya viaja dentro del archivo
	return nil
}

func escribir(dir string, set map[string]bool, emisor string, esAfuera bool) error {
	if esAfuera {
		set[emisor] = true
	} else {
		delete(set, emisor)
	}
	lista := make([]string, 0, len(set))
	for e := range set {
		lista = append(lista, e)
	}
	sort.Strings(lista)
	b, err := json.Marshal(lista)
	if err != nil {
		return err
	}
	d := filepath.Join(dir, ".cogo")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(d, archivo+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), ruta(dir)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
