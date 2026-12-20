package edificio

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// --- consultas ---

// Dir es la carpeta del edificio.
func (e *Edificio) Dir() string { return e.dir }

func (e *Edificio) EsAdmin(correo string) bool { return e.admins[Normalizar(correo)] }

// EsPersona es verdadero para quien está en la lista y para quienes administran por COGO_ADMINS.
func (e *Edificio) EsPersona(correo string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.esPersona(Normalizar(correo))
}

func (e *Edificio) esPersona(c string) bool {
	return e.admins[c] || e.persona(c) >= 0
}

func (e *Edificio) persona(c string) int {
	for i, p := range e.personas {
		if p.Correo == c {
			return i
		}
	}
	return -1
}

func (e *Edificio) Personas() []Persona {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Persona{}, e.personas...)
}

// Oficina devuelve una copia de la oficina, abierta o cerrada. Un id inválido no toca nada.
func (e *Edificio) Oficina(id string) (Oficina, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.buscar(id)
	if o == nil {
		return Oficina{}, false
	}
	return copiar(*o), true
}

// Oficinas devuelve todas, abiertas y cerradas: es lo que ve quien administra.
func (e *Edificio) Oficinas() []Oficina {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Oficina{}
	for _, o := range e.oficinas {
		out = append(out, copiar(*o))
	}
	return out
}

// OficinasDe devuelve las oficinas abiertas donde la persona es miembro o titular.
func (e *Edificio) OficinasDe(correo string) []Oficina {
	c := Normalizar(correo)
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Oficina{}
	for _, o := range e.oficinas {
		if o.CerradaEl == "" && indiceMiembro(o, c) >= 0 {
			out = append(out, copiar(*o))
		}
	}
	return out
}

// PapelEn dice qué papel tiene la persona en una oficina abierta. Una invitación sin aceptar no da papel.
func (e *Edificio) PapelEn(correo, id string) (Papel, bool) {
	c := Normalizar(correo)
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.buscar(id)
	if o == nil || o.CerradaEl != "" {
		return "", false
	}
	if i := indiceMiembro(o, c); i >= 0 {
		return o.Miembros[i].Papel, true
	}
	return "", false
}

func indiceMiembro(o *Oficina, c string) int {
	for i, m := range o.Miembros {
		if m.Correo == c {
			return i
		}
	}
	return -1
}

func esTitular(o *Oficina, c string) bool {
	i := indiceMiembro(o, c)
	return i >= 0 && o.Miembros[i].Papel == PapelTitular
}

func cuentaTitulares(o *Oficina) int {
	n := 0
	for _, m := range o.Miembros {
		if m.Papel == PapelTitular {
			n++
		}
	}
	return n
}

// abierta busca una oficina que existe y no está cerrada.
func (e *Edificio) abierta(id string) (*Oficina, error) {
	o := e.buscar(id)
	if o == nil || o.CerradaEl != "" {
		return nil, ErrNoExiste
	}
	return o, nil
}

// compartidaDeTitular exige una oficina abierta, compartida, de la que `titular` sea titular.
func (e *Edificio) compartidaDeTitular(titular, id string) (*Oficina, error) {
	o, err := e.abierta(id)
	if err != nil {
		return nil, err
	}
	if o.Tipo != TipoCompartida || !esTitular(o, titular) {
		return nil, ErrSinPermiso
	}
	return o, nil
}

// --- carpetas ---

func (e *Edificio) carpetaDeOficinas(id string) string { return filepath.Join(e.dir, "oficinas", id) }

// adentro dice si ruta está dentro de la carpeta `base` del edificio (y no es la base misma).
func (e *Edificio) adentro(base, ruta string) bool {
	rel, err := filepath.Rel(filepath.Join(e.dir, base), ruta)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// mover cambia de lugar la carpeta de o, sólo si está dentro de la carpeta `de` del edificio.
// La de afuera (la de Diego, en /vault) nunca se mueve. Deja anotado cómo volver atrás.
func (e *Edificio) mover(o *Oficina, de, hasta string) error {
	if !IDValido(o.ID) || !e.adentro(de, o.Carpeta) {
		return nil
	}
	if _, err := os.Stat(hasta); err == nil {
		return fmt.Errorf("ya existe la carpeta %s", filepath.Base(hasta))
	}
	if err := os.MkdirAll(filepath.Dir(hasta), 0o755); err != nil {
		return err
	}
	desde := o.Carpeta
	if err := os.Rename(desde, hasta); err != nil {
		return err
	}
	e.deshacer = append(e.deshacer, func() { _ = os.Rename(hasta, desde) })
	o.Carpeta = hasta
	return nil
}

// crearCarpeta crea la carpeta de una oficina nueva y deja anotado cómo sacarla si la operación falla.
func (e *Edificio) crearCarpeta(carpeta string) error {
	if err := os.MkdirAll(carpeta, 0o755); err != nil {
		return err
	}
	e.deshacer = append(e.deshacer, func() { _ = os.Remove(carpeta) })
	return nil
}

// cerrar deja la oficina cerrada: carpeta a cerradas/<id>-<AAAAMMDD>, sin invitaciones ni pedido.
// Los miembros quedan: los que eran titulares la pueden reabrir durante 30 días.
// Revoca todas las llaves de la oficina; quien cierra queda como quien las revocó y lo que hay que anotar vuelve en las entradas.
// También corta sus vínculos propuestos y activos.
func (e *Edificio) cerrar(o *Oficina, quien string) ([]entrada, error) {
	destino := filepath.Join(e.dir, "cerradas", o.ID+"-"+e.ahora().UTC().Format("20060102"))
	if err := e.mover(o, "oficinas", destino); err != nil {
		return nil, err
	}
	o.CerradaEl = e.ts()
	o.Cierre = nil
	o.Invitaciones = nil
	ents := e.revocarLlaves(quien, func(l Llave) bool { return l.Oficina == o.ID })
	return append(ents, e.cortarVinculos(o.ID, quien)...), nil
}

func (e *Edificio) reabrir(o *Oficina) error {
	if err := e.mover(o, "cerradas", e.carpetaDeOficinas(o.ID)); err != nil {
		return err
	}
	o.CerradaEl = ""
	o.Cierre = nil
	return nil
}

// --- personas ---

// AgregarPersona da de alta a una persona y le crea su oficina personal; si la sacaron hace menos
// de 30 días, le reabre la misma.
func (e *Edificio) AgregarPersona(admin, correo, nombre string) (Persona, error) {
	var out Persona
	err := e.cambiar(func() ([]entrada, error) {
		p, ents, err := e.agregarPersona(admin, correo, nombre)
		out = p
		return ents, err
	})
	if err != nil {
		return Persona{}, err
	}
	return out, nil
}

// agregarPersona es el cuerpo de AgregarPersona, para usarlo dentro de otro cambiar (la migración).
func (e *Edificio) agregarPersona(admin, correo, nombre string) (Persona, []entrada, error) {
	admin, correo = Normalizar(admin), Normalizar(correo)
	if !e.admins[admin] {
		return Persona{}, nil, ErrSinPermiso
	}
	if !correoValido(correo) {
		return Persona{}, nil, ErrCorreoInvalido
	}
	if e.persona(correo) >= 0 {
		return Persona{}, nil, ErrYaEsPersona
	}
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		nombre = correo[:strings.IndexByte(correo, '@')]
	}
	var of *Oficina
	reabierta := false
	for _, o := range e.oficinas {
		if o.Tipo == TipoPersonal && o.CerradaEl != "" && esTitular(o, correo) &&
			e.hace(o.CerradaEl) <= diasReabrir*24*time.Hour {
			of = o
			reabierta = true
			if err := e.reabrir(o); err != nil {
				return Persona{}, nil, err
			}
			break
		}
	}
	if of == nil {
		id := e.idNuevo(correo[:strings.IndexByte(correo, '@')])
		carpeta := e.carpetaDeOficinas(id)
		if err := e.crearCarpeta(carpeta); err != nil {
			return Persona{}, nil, err
		}
		ahora := e.ts()
		of = &Oficina{ID: id, Nombre: nombre, Tipo: TipoPersonal, Carpeta: carpeta, Creada: ahora,
			Miembros: []Miembro{{Correo: correo, Papel: PapelTitular, Desde: ahora}}}
		e.oficinas = append(e.oficinas, of)
	}
	p := Persona{Correo: correo, Nombre: nombre, Alta: e.ts(), Oficina: of.ID}
	e.personas = append(e.personas, p)
	ents := []entrada{ent(admin, "persona.agregar", of.ID, correo)}
	if reabierta {
		ents = append(ents, ent(admin, "oficina.reabrir", of.ID, correo))
	}
	return p, ents, nil
}

// SacarPersona saca a la persona del edificio: la quita de las compartidas (si era la única titular
// pasa a serlo el miembro más antiguo; si estaba sola, la cierra) y cierra su oficina personal.
func (e *Edificio) SacarPersona(admin, correo string) error {
	return e.cambiar(func() ([]entrada, error) {
		admin, correo = Normalizar(admin), Normalizar(correo)
		if !e.admins[admin] {
			return nil, ErrSinPermiso
		}
		if e.admins[correo] {
			return nil, ErrAdminPorEntorno
		}
		i := e.persona(correo)
		if i < 0 {
			return nil, ErrNoEsPersona
		}
		// Sus llaves, en todas las oficinas.
		ents := e.revocarLlaves(admin, func(l Llave) bool { return l.Creador == correo })
		for _, o := range e.oficinas {
			o.Invitaciones = sinInvitacion(o.Invitaciones, correo)
			if indiceMiembro(o, correo) < 0 {
				continue
			}
			if o.Tipo == TipoPersonal {
				if o.CerradaEl != "" {
					continue
				}
				if o.ID == e.personas[i].Oficina {
					rev, err := e.cerrar(o, admin)
					if err != nil {
						return nil, err
					}
					ents = append(append(ents, rev...), ent(admin, "oficina.cerrar", o.ID, correo))
				}
				continue
			}
			sola := esTitular(o, correo) && cuentaTitulares(o) == 1
			if sola && len(o.Miembros) == 1 && o.CerradaEl == "" {
				rev, err := e.cerrar(o, admin)
				if err != nil {
					return nil, err
				}
				ents = append(append(ents, rev...), ent(admin, "oficina.cerrar", o.ID, correo))
				continue
			}
			o.Miembros = append(o.Miembros[:indiceMiembro(o, correo)], o.Miembros[indiceMiembro(o, correo)+1:]...)
			ents = append(ents, ent(admin, "oficina.sacar-miembro", o.ID, correo))
			if sola && len(o.Miembros) > 0 {
				k := 0
				for j, m := range o.Miembros {
					if m.Desde < o.Miembros[k].Desde {
						k = j
					}
				}
				o.Miembros[k].Papel = PapelTitular
				ents = append(ents, ent(admin, "oficina.titular-por-salida", o.ID, o.Miembros[k].Correo))
			}
		}
		e.personas = append(e.personas[:i], e.personas[i+1:]...)
		return append(ents, ent(admin, "persona.sacar", "", correo)), nil
	})
}

func sinInvitacion(l []Invitacion, correo string) []Invitacion {
	out := l[:0:0]
	for _, v := range l {
		if v.Correo != correo {
			out = append(out, v)
		}
	}
	return out
}

// --- oficinas compartidas ---

// AbrirCompartida crea una oficina compartida y deja a la persona como titular.
func (e *Edificio) AbrirCompartida(correo, nombre string) (Oficina, error) {
	var out Oficina
	err := e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		if !e.esPersona(correo) {
			return nil, ErrSinPermiso
		}
		nombre = strings.TrimSpace(nombre)
		if nombre == "" {
			return nil, ErrNombreVacio
		}
		id := e.idNuevo(nombre)
		carpeta := e.carpetaDeOficinas(id)
		if err := e.crearCarpeta(carpeta); err != nil {
			return nil, err
		}
		ahora := e.ts()
		o := &Oficina{ID: id, Nombre: nombre, Tipo: TipoCompartida, Carpeta: carpeta, Creada: ahora,
			Miembros: []Miembro{{Correo: correo, Papel: PapelTitular, Desde: ahora}}}
		e.oficinas = append(e.oficinas, o)
		out = copiar(*o)
		return []entrada{ent(correo, "oficina.abrir", id, nombre)}, nil
	})
	if err != nil {
		return Oficina{}, err
	}
	return out, nil
}

// Invitar deja una invitación en el hall de la invitada, que tiene que estar en el edificio.
func (e *Edificio) Invitar(titular, id, correo string) error {
	return e.cambiar(func() ([]entrada, error) {
		titular, correo = Normalizar(titular), Normalizar(correo)
		o, err := e.compartidaDeTitular(titular, id)
		if err != nil {
			return nil, err
		}
		if !e.esPersona(correo) {
			return nil, ErrNoEsPersona
		}
		if indiceMiembro(o, correo) >= 0 {
			return nil, ErrYaEsMiembro
		}
		for _, v := range o.Invitaciones {
			if v.Correo == correo {
				return nil, ErrYaInvitada
			}
		}
		o.Invitaciones = append(o.Invitaciones, Invitacion{Correo: correo, Por: titular, El: e.ts()})
		return []entrada{ent(titular, "oficina.invitar", o.ID, correo)}, nil
	})
}

// ResponderInvitacion acepta (entra como miembro) o rechaza la invitación de esa persona.
func (e *Edificio) ResponderInvitacion(correo, id string, acepta bool) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		o, err := e.abierta(id)
		if err != nil {
			return nil, err
		}
		hay := false
		for _, v := range o.Invitaciones {
			hay = hay || v.Correo == correo
		}
		if !hay {
			return nil, ErrNoExiste
		}
		o.Invitaciones = sinInvitacion(o.Invitaciones, correo)
		if !acepta {
			return []entrada{ent(correo, "invitacion.rechazar", o.ID, "")}, nil
		}
		o.Miembros = append(o.Miembros, Miembro{Correo: correo, Papel: PapelMiembro, Desde: e.ts()})
		return []entrada{ent(correo, "invitacion.aceptar", o.ID, "")}, nil
	})
}

// CambiarPapel pasa a alguien de miembro a titular o al revés. No deja la oficina sin titulares.
func (e *Edificio) CambiarPapel(titular, id, correo string, p Papel) error {
	return e.cambiar(func() ([]entrada, error) {
		titular, correo = Normalizar(titular), Normalizar(correo)
		o, err := e.compartidaDeTitular(titular, id)
		if err != nil {
			return nil, err
		}
		if p != PapelTitular && p != PapelMiembro {
			return nil, ErrPapelInvalido
		}
		i := indiceMiembro(o, correo)
		if i < 0 {
			return nil, ErrNoEsMiembro
		}
		if o.Miembros[i].Papel == PapelTitular && p == PapelMiembro && cuentaTitulares(o) == 1 {
			return nil, ErrUltimaTitular
		}
		o.Miembros[i].Papel = p
		return []entrada{ent(titular, "oficina.papel", o.ID, correo+":"+string(p))}, nil
	})
}

// SacarMiembro lo hace una titular. A la última titular no se la puede sacar.
func (e *Edificio) SacarMiembro(titular, id, correo string) error {
	return e.cambiar(func() ([]entrada, error) {
		titular, correo = Normalizar(titular), Normalizar(correo)
		o, err := e.compartidaDeTitular(titular, id)
		if err != nil {
			return nil, err
		}
		i := indiceMiembro(o, correo)
		if i < 0 {
			return nil, ErrNoEsMiembro
		}
		if o.Miembros[i].Papel == PapelTitular && cuentaTitulares(o) == 1 {
			return nil, ErrUltimaTitular
		}
		rev := e.revocarLlaves(titular, func(l Llave) bool { return l.Oficina == o.ID && l.Creador == correo })
		o.Miembros = append(o.Miembros[:i], o.Miembros[i+1:]...)
		return append(rev, ent(titular, "oficina.sacar-miembro", o.ID, correo)), nil
	})
}

// Irse: cualquiera se va de una compartida. La última titular no, si quedan miembros; sola, irse es cerrarla.
func (e *Edificio) Irse(correo, id string) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		o, err := e.abierta(id)
		if err != nil {
			return nil, err
		}
		i := indiceMiembro(o, correo)
		if o.Tipo != TipoCompartida || i < 0 {
			return nil, ErrSinPermiso
		}
		if o.Miembros[i].Papel == PapelTitular && cuentaTitulares(o) == 1 {
			if len(o.Miembros) > 1 {
				return nil, ErrUltimaTitular
			}
			rev, err := e.cerrar(o, correo)
			if err != nil {
				return nil, err
			}
			return append([]entrada{ent(correo, "oficina.irse", o.ID, "")}, append(rev, ent(correo, "oficina.cerrar", o.ID, ""))...), nil
		}
		rev := e.revocarLlaves(correo, func(l Llave) bool { return l.Oficina == o.ID && l.Creador == correo })
		o.Miembros = append(o.Miembros[:i], o.Miembros[i+1:]...)
		return append([]entrada{ent(correo, "oficina.irse", o.ID, "")}, rev...), nil
	})
}

// PedirCierre suma la confirmación de la titular. Devuelve true si con ella se cerró la oficina,
// o sea cuando ya confirmaron todas las titulares.
func (e *Edificio) PedirCierre(titular, id string) (bool, error) {
	cerrada := false
	err := e.cambiar(func() ([]entrada, error) {
		titular = Normalizar(titular)
		o, err := e.abierta(id)
		if err != nil {
			return nil, err
		}
		if o.Tipo == TipoPersonal {
			if esTitular(o, titular) {
				return nil, ErrPersonalNoSeCierra
			}
			return nil, ErrSinPermiso
		}
		if !esTitular(o, titular) {
			return nil, ErrSinPermiso
		}
		if o.Cierre != nil && e.hace(o.Cierre.El) > diasPedido*24*time.Hour {
			o.Cierre = nil
		}
		if o.Cierre == nil {
			o.Cierre = &Cierre{Por: titular, El: e.ts()}
		}
		si := false
		for _, c := range o.Cierre.Confirmaron {
			si = si || c == titular
		}
		if !si {
			o.Cierre.Confirmaron = append(o.Cierre.Confirmaron, titular)
		}
		faltan := false
		for _, m := range o.Miembros {
			if m.Papel != PapelTitular {
				continue
			}
			ok := false
			for _, c := range o.Cierre.Confirmaron {
				ok = ok || c == m.Correo
			}
			faltan = faltan || !ok
		}
		ents := []entrada{ent(titular, "oficina.pedir-cierre", o.ID, "")}
		if !faltan {
			rev, err := e.cerrar(o, titular)
			if err != nil {
				return nil, err
			}
			cerrada = true
			ents = append(append(ents, rev...), ent(titular, "oficina.cerrar", o.ID, ""))
		}
		return ents, nil
	})
	if err != nil {
		return false, err
	}
	return cerrada, nil
}

// Reabrir devuelve una compartida cerrada hace menos de 30 días a quien era titular. Las llaves siguen revocadas.
// La oficina personal no se reabre así: vuelve sola cuando se agrega de nuevo a la persona.
func (e *Edificio) Reabrir(correo, id string) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		o := e.buscar(id)
		if o == nil || o.CerradaEl == "" || e.hace(o.CerradaEl) > diasReabrir*24*time.Hour {
			return nil, ErrNoExiste
		}
		if o.Tipo != TipoCompartida || !esTitular(o, correo) || !e.esPersona(correo) {
			return nil, ErrSinPermiso
		}
		if err := e.reabrir(o); err != nil {
			return nil, err
		}
		// Defensa: quien ya no está en el edificio no vuelve a entrar con la oficina.
		adentro := o.Miembros[:0:0]
		for _, m := range o.Miembros {
			if e.esPersona(m.Correo) {
				adentro = append(adentro, m)
			}
		}
		o.Miembros = adentro
		return []entrada{ent(correo, "oficina.reabrir", o.ID, "")}, nil
	})
}

// Vencer borra para siempre las cerradas de más de 30 días y vence los pedidos de cierre de más de 7.
// Devuelve los ids borrados y, si no pudo borrar alguna carpeta, el error (los ids igual salieron del registro).
// Después barre las carpetas de cerradas/ que ningún registro reclama. Lo de afuera de cerradas/ nunca se toca.
func (e *Edificio) Vencer() ([]string, error) {
	var borrados []string
	err := e.cambiar(func() ([]entrada, error) {
		var ents []entrada
		quedan := e.oficinas[:0:0]
		for _, o := range e.oficinas {
			switch {
			case o.CerradaEl != "" && e.hace(o.CerradaEl) > diasReabrir*24*time.Hour:
				borrados = append(borrados, o.ID)
				ents = append(ents, ent("sistema", "oficina.borrar", o.ID, ""))
				continue
			case o.Cierre != nil && e.hace(o.Cierre.El) > diasPedido*24*time.Hour:
				o.Cierre = nil
				ents = append(ents, ent("sistema", "oficina.vence-pedido-cierre", o.ID, ""))
			}
			quedan = append(quedan, o)
		}
		e.oficinas = quedan
		vivas := e.llaves[:0:0]
		for _, l := range e.llaves {
			if e.buscarEn(quedan, l.Oficina) {
				vivas = append(vivas, l)
			}
		}
		e.llaves = vivas
		e.sinVinculosDeOficinasQueNoEstan(quedan)
		return ents, nil
	})
	if err != nil {
		return nil, err
	}
	return borrados, e.barrerCerradas()
}

// carpetaCerrada reconoce el nombre de una carpeta de cerradas/: <id válido>-<AAAAMMDD>.
var carpetaCerrada = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{1,39})-(\d{8})$`)

// mismaRuta compara rutas ya limpias; en Windows no distingue mayúsculas.
func mismaRuta(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// barrerCerradas borra las carpetas de cerradas/ que ningún registro reclama, pero sólo las que tienen
// la forma <id>-<AAAAMMDD> y una fecha de hace más de 30 días (más un día de margen). Anota cada una en el log.
func (e *Edificio) barrerCerradas() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	es, err := os.ReadDir(filepath.Join(e.dir, "cerradas"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var errs []error
	for _, d := range es {
		m := carpetaCerrada.FindStringSubmatch(d.Name())
		if m == nil || !d.IsDir() {
			continue
		}
		fecha, err := time.Parse("20060102", m[2])
		if err != nil || e.ahora().Sub(fecha) <= (diasReabrir+1)*24*time.Hour {
			continue
		}
		ruta := filepath.Join(e.dir, "cerradas", d.Name())
		if !e.adentro("cerradas", ruta) {
			continue
		}
		reclamada := false
		for _, o := range e.oficinas {
			reclamada = reclamada || mismaRuta(o.Carpeta, ruta)
		}
		if reclamada {
			continue
		}
		log.Printf("edificio: se barre la carpeta cerrada sin registro %s", d.Name())
		if err := os.RemoveAll(ruta); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// MarcarSiemprePrendida la puede tocar una titular o quien administra.
func (e *Edificio) MarcarSiemprePrendida(correo, id string, si bool) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		o, err := e.abierta(id)
		if err != nil {
			return nil, err
		}
		if !e.admins[correo] && !esTitular(o, correo) {
			return nil, ErrSinPermiso
		}
		o.SiemprePrendida = si
		return []entrada{ent(correo, "oficina.siempre-prendida", o.ID, fmt.Sprint(si))}, nil
	})
}

// TocarUso anota el último uso de la oficina, a lo sumo una vez por minuto. Es un detalle: no deja auditoría.
func (e *Edificio) TocarUso(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.buscar(id)
	if o == nil || o.CerradaEl != "" {
		return
	}
	if o.UltimoUso != "" && e.hace(o.UltimoUso) < usoCadaMinuto {
		return
	}
	previo := o.UltimoUso
	o.UltimoUso = e.ts()
	if e.guardar() != nil {
		o.UltimoUso = previo
		_ = e.guardar()
	}
}

func (e *Edificio) buscarEn(l []*Oficina, id string) bool {
	for _, o := range l {
		if o.ID == id {
			return true
		}
	}
	return false
}

// Renombrar cambia el nombre de una oficina abierta. Lo hace una titular; el id no cambia nunca.
func (e *Edificio) Renombrar(correo, id, nombre string) error {
	return e.cambiar(func() ([]entrada, error) {
		correo = Normalizar(correo)
		o, err := e.abierta(id)
		if err != nil {
			return nil, err
		}
		if !esTitular(o, correo) {
			return nil, ErrSinPermiso
		}
		nombre = strings.TrimSpace(nombre)
		if nombre == "" {
			return nil, ErrNombreVacio
		}
		if len([]rune(nombre)) > 80 {
			return nil, ErrNombreLargo
		}
		o.Nombre = nombre
		return []entrada{ent(correo, "oficina.renombrar", o.ID, nombre)}, nil
	})
}

// CerradasDe devuelve las compartidas cerradas hace menos de 30 días donde la persona era titular: las que
// puede reabrir. La oficina personal no está: vuelve sola cuando se agrega de nuevo a la persona.
func (e *Edificio) CerradasDe(correo string) []Oficina {
	c := Normalizar(correo)
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Oficina{}
	for _, o := range e.oficinas {
		if o.Tipo == TipoCompartida && o.CerradaEl != "" && esTitular(o, c) && e.hace(o.CerradaEl) <= diasReabrir*24*time.Hour {
			out = append(out, copiar(*o))
		}
	}
	return out
}

// SeBorraEl dice cuándo se borra para siempre una oficina cerrada (a los 30 días de cerrarse). Vacío si no está cerrada.
func (o Oficina) SeBorraEl() string {
	t, err := time.Parse(time.RFC3339, o.CerradaEl)
	if err != nil {
		return ""
	}
	return t.Add(diasReabrir * 24 * time.Hour).UTC().Format(time.RFC3339)
}

// Admins devuelve los correos de COGO_ADMINS, ordenados.
func (e *Edificio) Admins() []string {
	out := make([]string, 0, len(e.admins))
	for a := range e.admins {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}
