package edificio

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// tokenCrudo es una llave del COGO de hoy tal como está en <vault>/.cogo/tokens.json. Se lee el archivo crudo
// porque tokens.Store.List() esconde el hash, y el hash es justo lo que hay que copiar.
type tokenCrudo struct {
	Label    string `json:"label"`
	Hash     string `json:"hash"`
	Created  string `json:"created"`
	LastUsed string `json:"last_used"`
	Expires  string `json:"expires"`
	ReadOnly bool   `json:"readonly"`
}

// leerTokensDeHoy lee los tokens del COGO de hoy. Sin archivo no hay llaves; con un archivo ilegible o roto
// falla: seguir sin llaves en silencio dejaría a los agentes de Diego afuera sin que nadie se entere.
// Sólo lee: nunca escribe ni toca el archivo.
func leerTokensDeHoy(vaultDir string) ([]tokenCrudo, error) {
	ruta := filepath.Join(vaultDir, ".cogo", "tokens.json")
	b, err := os.ReadFile(ruta)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s para pasar las llaves al edificio: %w", ruta, err)
	}
	var envoltorio struct {
		Tokens []tokenCrudo `json:"tokens"`
	}
	if err := json.Unmarshal(b, &envoltorio); err != nil {
		return nil, fmt.Errorf("%s está roto, no se pueden pasar las llaves al edificio (arreglalo o sacalo y volvé a arrancar): %w", ruta, err)
	}
	return envoltorio.Tokens, nil
}

// venceComoDia pasa el vencimiento de un token al día AAAA-MM-DD que usan las llaves del edificio, que lo
// comparan con el día UTC (decisión previa: vale hasta el final de ese día UTC). tokens.Store ya lo guarda
// como día; si alguna vez apareció con hora, se toma el día UTC de ese instante.
func venceComoDia(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if _, err := time.Parse(formatoDia, v); err == nil {
		return v, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC().Format(formatoDia), nil
	}
	return "", fmt.Errorf("el vencimiento %q no es una fecha", v)
}

// Migrar es el paso desde el COGO de hoy (un solo vault) al edificio (diseño 7.11). Si el edificio todavía
// no tiene nada: da de alta a cada admin; arma la oficina personal de dueno sobre vaultDir (esa carpeta no
// se mueve ni se borra, hereda el entorno y es «de la raíz»; el dueño no recibe otra personal); y copia cada
// token de vaultDir/.cogo/tokens.json como llave de esa oficina, con el mismo hash (el mismo secreto sigue
// entrando), nombre, vencimiento, solo lectura y fechas, con alcance vacío y dueno de creador.
// Un nombre repetido recibe « (2)», « (3)»… Todo es una sola operación de cambiar: si algo falla no queda
// nada a medias y la próxima vez se vuelve a intentar. El vault y tokens.json sólo se leen.
// Con el edificio ya armado devuelve false sin tocar nada.
func (e *Edificio) Migrar(vaultDir, dueno string) (bool, error) {
	if !e.estaVacio() {
		return false, nil
	}
	dueno = Normalizar(dueno)
	if !e.admins[dueno] {
		return false, fmt.Errorf("el dueño del vault (%s) tiene que estar entre los administradores (COGO_ADMINS)", dueno)
	}
	vaultDir, err := filepath.Abs(vaultDir)
	if err != nil {
		return false, err
	}
	tokens, err := leerTokensDeHoy(vaultDir)
	if err != nil {
		return false, err
	}
	err = e.cambiar(func() ([]entrada, error) {
		if len(e.oficinas) > 0 || len(e.personas) > 0 || len(e.llaves) > 0 {
			return nil, nil
		}
		ahora := e.ts()
		// El dueño primero: su oficina es la carpeta del vault, no una carpeta nueva en oficinas/.
		id := e.idNuevo(dueno[:strings.IndexByte(dueno, '@')])
		of := &Oficina{ID: id, Nombre: dueno[:strings.IndexByte(dueno, '@')], Tipo: TipoPersonal, Carpeta: vaultDir,
			HeredaEntorno: true, DeLaRaiz: true, Creada: ahora,
			Miembros: []Miembro{{Correo: dueno, Papel: PapelTitular, Desde: ahora}}}
		e.oficinas = append(e.oficinas, of)
		e.personas = append(e.personas, Persona{Correo: dueno, Nombre: of.Nombre, Alta: ahora, Oficina: id})
		ents := []entrada{ent(dueno, "persona.agregar", id, dueno), ent(dueno, "oficina.migrar", id, vaultDir)}

		otros := make([]string, 0, len(e.admins))
		for a := range e.admins {
			if a != dueno {
				otros = append(otros, a)
			}
		}
		sort.Strings(otros)
		for _, a := range otros {
			_, es, err := e.agregarPersona(dueno, a, "")
			if err != nil {
				return nil, fmt.Errorf("al dar de alta a %s: %w", a, err)
			}
			ents = append(ents, es...)
		}

		for _, t := range tokens {
			if t.Hash == "" {
				continue // sin hash no hay secreto que pueda entrar: no hay nada que copiar
			}
			vence, err := venceComoDia(t.Expires)
			if err != nil {
				return nil, fmt.Errorf("la llave %q: %w", t.Label, err)
			}
			l := Llave{ID: e.idLlaveNuevo(), Oficina: id, Nombre: e.nombreLibre(id, t.Label), Creador: dueno, Hash: t.Hash,
				Creada: t.Created, UltimoUso: t.LastUsed, Vence: vence, SoloLectura: t.ReadOnly}
			e.llaves = append(e.llaves, l)
			ents = append(ents, ent(dueno, "llave.migrar", id, l.ID))
		}
		return ents, nil
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

// estaVacio dice si el edificio todavía no tiene nada (ni oficinas, ni personas, ni llaves). Después de una
// migración que falló, el edificio vuelve a estar vacío y se reintenta.
func (e *Edificio) estaVacio() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.oficinas) == 0 && len(e.personas) == 0 && len(e.llaves) == 0
}

// nombreLibre devuelve el nombre, o con « (2)», « (3)»… si la oficina ya tiene una llave con ese nombre
// (sin distinguir mayúsculas, como CrearLlave). Se llama dentro de cambiar.
func (e *Edificio) nombreLibre(oficina, nombre string) string {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		nombre = "llave"
	}
	libre := func(n string) bool {
		for _, l := range e.llaves {
			if l.Oficina == oficina && strings.EqualFold(l.Nombre, n) {
				return false
			}
		}
		return true
	}
	if libre(nombre) {
		return nombre
	}
	for n := 2; ; n++ {
		if c := fmt.Sprintf("%s (%d)", nombre, n); libre(c) {
			return c
		}
	}
}
