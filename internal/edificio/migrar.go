package edificio

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// tokenCrudo es una llave del COGO de hoy tal como está en <vault>/.cogo/tokens.json. Se lee el archivo crudo
// porque tokens.Store.List() esconde el hash, y el hash es justo lo que hay que copiar.
type tokenCrudo struct {
	ID       string `json:"id"`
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

// marcaMigrado es el archivo que dice que la migración terminó. Se escribe DESPUÉS de que el cambiar salió
// bien: si el proceso muere antes, la próxima vez se completa lo que falte. Con la marca no se migra nunca más.
const marcaMigrado = "migrado.json"

// Migrar es el paso desde el COGO de hoy (un solo vault) al edificio (diseño 7.11). Da de alta a cada admin;
// arma la oficina personal de dueno sobre vaultDir (esa carpeta no se mueve ni se borra, hereda el entorno y es
// «de la raíz»; el dueño no recibe otra personal); y copia cada token de vaultDir/.cogo/tokens.json como llave
// de esa oficina, con el mismo hash (el mismo secreto sigue entrando), nombre, vencimiento, solo lectura y
// fechas, con alcance vacío y dueno de creador. Un nombre repetido recibe « (2)», « (3)»… y la auditoría anota
// el nombre original. Todo es una sola operación de cambiar; el vault y tokens.json sólo se leen.
// Con la marca de migración terminada devuelve false sin tocar nada. Sin marca y con el edificio a medias (un
// corte en seco en medio de guardar) lo completa de forma idempotente: sólo suma lo que falta, y una llave
// revocada conserva su hash, así que no resucita. Sin marca, con cosas y sin la oficina de la raíz: error.
func (e *Edificio) Migrar(vaultDir, dueno string) (bool, error) {
	marca := filepath.Join(e.dir, marcaMigrado)
	if _, err := os.Stat(marca); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	dueno = Normalizar(dueno)
	if !correoValido(dueno) {
		return false, fmt.Errorf("el dueño del vault (%q) tiene que ser un correo (revisá COGO_DUENO_DEL_VAULT o COGO_ADMINS)", dueno)
	}
	if !e.admins[dueno] {
		return false, fmt.Errorf("el dueño del vault (%s) tiene que estar entre los administradores (COGO_ADMINS)", dueno)
	}
	vaultDir, err := filepath.Abs(vaultDir)
	if err != nil {
		return false, err
	}
	vaultDir = filepath.Clean(vaultDir)
	tokens, err := leerTokensDeHoy(vaultDir)
	if err != nil {
		return false, err
	}
	local := dueno[:strings.IndexByte(dueno, '@')]
	err = e.cambiar(func() ([]entrada, error) {
		var ents []entrada
		var of *Oficina
		for _, o := range e.oficinas {
			if o.DeLaRaiz && filepath.Clean(o.Carpeta) == vaultDir {
				of = o
				break
			}
		}
		if of == nil {
			if len(e.oficinas) > 0 || len(e.personas) > 0 || len(e.llaves) > 0 {
				return nil, errors.New("el edificio ya tiene cosas pero no la oficina del vault de hoy ni la marca de migración: no se puede seguir sin saber qué falta (revisá la carpeta del edificio)")
			}
			ahora := e.ts()
			// El dueño primero: su oficina es la carpeta del vault, no una carpeta nueva en oficinas/.
			of = &Oficina{ID: e.idNuevo(local), Nombre: local, Tipo: TipoPersonal, Carpeta: vaultDir,
				HeredaEntorno: true, DeLaRaiz: true, Creada: ahora,
				Miembros: []Miembro{{Correo: dueno, Papel: PapelTitular, Desde: ahora}}}
			e.oficinas = append(e.oficinas, of)
			ents = append(ents, ent(dueno, "oficina.migrar", of.ID, vaultDir))
		}
		if e.persona(dueno) < 0 {
			e.personas = append(e.personas, Persona{Correo: dueno, Nombre: of.Nombre, Alta: e.ts(), Oficina: of.ID})
			ents = append(ents, ent(dueno, "persona.agregar", of.ID, dueno))
		}
		otros := make([]string, 0, len(e.admins))
		for a := range e.admins {
			if a != dueno && e.persona(a) < 0 {
				otros = append(otros, a)
			}
		}
		sort.Strings(otros)
		for _, a := range otros {
			// Si el corte dejó su oficina personal sin la persona, se le vuelve a dar esa misma (no una segunda).
			var propia *Oficina
			for _, o := range e.oficinas {
				if o.Tipo == TipoPersonal && o.CerradaEl == "" && !o.DeLaRaiz && esTitular(o, a) {
					propia = o
					break
				}
			}
			if propia != nil {
				e.personas = append(e.personas, Persona{Correo: a, Nombre: propia.Nombre, Alta: e.ts(), Oficina: propia.ID})
				ents = append(ents, ent(dueno, "persona.agregar", propia.ID, a))
				continue
			}
			_, es, err := e.agregarPersona(dueno, a, "")
			if err != nil {
				return nil, fmt.Errorf("al dar de alta a %s: %w", a, err)
			}
			ents = append(ents, es...)
		}

		for _, t := range tokens {
			if t.Hash == "" {
				log.Printf("edificio: migración: se saltea la llave %s (%q): no tiene hash, no hay secreto que pueda entrar", t.ID, t.Label)
				continue
			}
			ya := false
			for _, l := range e.llaves {
				ya = ya || l.Hash == t.Hash // también la revocada: no resucita
			}
			if ya {
				continue
			}
			vence, err := venceComoDia(t.Expires)
			if err != nil {
				return nil, fmt.Errorf("la llave %q: %w", t.Label, err)
			}
			nombre := e.nombreLibre(of.ID, t.Label)
			l := Llave{ID: e.idLlaveNuevo(), Oficina: of.ID, Nombre: nombre, Creador: dueno, Hash: t.Hash,
				Creada: t.Created, UltimoUso: t.LastUsed, Vence: vence, SoloLectura: t.ReadOnly}
			e.llaves = append(e.llaves, l)
			nota := l.ID + " desde " + t.ID
			if nombre != strings.TrimSpace(t.Label) {
				nota += " renombrada: " + recortar(strings.TrimSpace(t.Label), 64) + " -> " + recortar(nombre, 64)
			}
			ents = append(ents, ent(dueno, "llave.migrar", of.ID, nota))
		}
		return ents, nil
	})
	if err != nil {
		return false, err
	}
	if err := escribir(marca, []byte("{\"migrado\":true,\"el\":\""+e.ts()+"\"}\n"), 0o600); err != nil {
		return false, fmt.Errorf("no se pudo escribir la marca de migración (la próxima vez se completa de nuevo): %w", err)
	}
	return true, nil
}

// Migrado dice si la migración ya terminó (la marca está puesta). Con la marca, el edificio no mira más el vault.
func (e *Edificio) Migrado() bool {
	_, err := os.Stat(filepath.Join(e.dir, marcaMigrado))
	return err == nil
}

// MarcarSinVault es la «migración» de una instalación nueva, sin vault de hoy (COGO_VAULT=ninguno): no hay nada
// que pasar, sólo se deja la marca para que no se intente más y no se migre por error un vault que aparezca
// después. Con la marca ya puesta no hace nada.
func (e *Edificio) MarcarSinVault() error {
	if e.Migrado() {
		return nil
	}
	return escribir(filepath.Join(e.dir, marcaMigrado), []byte("{\"migrado\":true,\"sin_vault\":true,\"el\":\""+e.ts()+"\"}\n"), 0o600)
}

// LlavesDeHoyQueFaltan devuelve los ids (tk_…) de las llaves de vaultDir/.cogo/tokens.json cuyo hash no está
// entre las llaves del edificio (revocadas incluidas: una revocada se revocó a propósito). Nunca devuelve el
// hash ni el secreto. Sirve para avisar, con la marca puesta, de llaves que no pasaron al edificio (por ejemplo,
// el vault se montó mal en el primer arranque). Sin tokens.json no falta ninguna.
func (e *Edificio) LlavesDeHoyQueFaltan(vaultDir string) ([]string, error) {
	tokens, err := leerTokensDeHoy(vaultDir)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	hashes := make(map[string]bool, len(e.llaves))
	for _, l := range e.llaves {
		hashes[l.Hash] = true
	}
	var faltan []string
	for _, t := range tokens {
		if t.Hash != "" && !hashes[t.Hash] {
			faltan = append(faltan, t.ID)
		}
	}
	return faltan, nil
}

// recortar deja a lo sumo n letras, para que una nota de auditoría no crezca sin tope.
func recortar(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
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
