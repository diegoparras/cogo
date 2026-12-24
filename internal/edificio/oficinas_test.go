package edificio

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type reloj struct{ t time.Time }

func (r *reloj) ahora() time.Time      { return r.t }
func (r *reloj) pasan(d time.Duration) { r.t = r.t.Add(d) }
func dias(n int) time.Duration         { return time.Duration(n) * 24 * time.Hour }

func nuevo(t *testing.T, admins ...string) (*Edificio, *reloj, string) {
	t.Helper()
	dir := t.TempDir()
	r := &reloj{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	if len(admins) == 0 {
		admins = []string{"diego@x.com"}
	}
	e, err := Abrir(Opciones{Dir: dir, Admins: admins, Ahora: r.ahora})
	if err != nil {
		t.Fatal(err)
	}
	return e, r, dir
}

func persona(t *testing.T, e *Edificio, correo string) Persona {
	t.Helper()
	p, err := e.AgregarPersona("diego@x.com", correo, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func existe(p string) bool { _, err := os.Stat(p); return err == nil }

func TestAgregarPersonaCreaSuOficina(t *testing.T) {
	e, _, dir := nuevo(t)
	p, err := e.AgregarPersona("diego@x.com", "ana@x.com", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if p.Oficina != "ana" || p.Nombre != "Ana" {
		t.Fatalf("persona: %+v", p)
	}
	o, ok := e.Oficina("ana")
	if !ok || o.Tipo != TipoPersonal || len(o.Miembros) != 1 || o.Miembros[0].Papel != PapelTitular || o.Miembros[0].Correo != "ana@x.com" {
		t.Fatalf("oficina: %+v", o)
	}
	if !existe(filepath.Join(dir, "oficinas", "ana")) {
		t.Fatal("falta la carpeta")
	}
	// Un segundo "ana" en otro dominio recibe -2.
	p2 := persona(t, e, "ana@y.com")
	if p2.Oficina != "ana-2" {
		t.Fatalf("id: %s", p2.Oficina)
	}
	// Quien no administra no agrega.
	if _, err := e.AgregarPersona("ana@x.com", "luis@x.com", "L"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("esperaba ErrSinPermiso: %v", err)
	}
	// Y se vuelve a abrir desde el disco.
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil || len(e2.Personas()) != 2 {
		t.Fatalf("reabrir: %v %v", err, e2.Personas())
	}
}

func TestCorreoSinMayusculas(t *testing.T) {
	e, _, _ := nuevo(t, "DIEGO@x.com")
	if !e.EsAdmin("diego@X.com") || !e.EsPersona(" Diego@x.com ") {
		t.Fatal("el admin con mayúsculas tiene que ser admin")
	}
	if _, err := e.AgregarPersona("Diego@X.com", " Ana@X.com ", "Ana"); err != nil {
		t.Fatal(err)
	}
	if !e.EsPersona("ana@x.com") || !e.EsPersona("ANA@X.COM") {
		t.Fatal("misma persona con otras mayúsculas")
	}
	if _, err := e.AgregarPersona("diego@x.com", "ANA@x.com", "Otra"); !errors.Is(err, ErrYaEsPersona) {
		t.Fatalf("esperaba ErrYaEsPersona: %v", err)
	}
	if p := e.Personas()[0]; p.Correo != "ana@x.com" {
		t.Fatalf("se guardó sin normalizar: %s", p.Correo)
	}
	// También en invitar, aceptar, papel e irse.
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ANA@x.com", "Equipo")
	if err := e.Invitar("Ana@X.com", c.ID, "LUIS@x.com"); err != nil {
		t.Fatal(err)
	}
	if err := e.ResponderInvitacion("Luis@X.com", c.ID, true); err != nil {
		t.Fatal(err)
	}
	if p, ok := e.PapelEn("LUIS@x.com", c.ID); !ok || p != PapelMiembro {
		t.Fatal("luis tiene que ser miembro")
	}
	if err := e.Irse("LUIS@X.COM", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.PapelEn("luis@x.com", c.ID); ok {
		t.Fatal("luis se fue")
	}
}

func TestIDsConTrampa(t *testing.T) {
	for _, id := range []string{"..", "a/b", "Diego", "-a", strings.Repeat("a", 41), "", "a", "a b", "a..b/", "../x"} {
		if IDValido(id) {
			t.Errorf("%q no debería ser válido", id)
		}
	}
	for _, id := range []string{"ab", "diego", "a-b-2", strings.Repeat("a", 40)} {
		if !IDValido(id) {
			t.Errorf("%q debería ser válido", id)
		}
	}
	e, _, dir := nuevo(t)
	if _, ok := e.Oficina("../x"); ok {
		t.Fatal("no debería existir")
	}
	// Un oficinas.json con un id con trampa no se carga.
	if err := os.WriteFile(filepath.Join(dir, "oficinas.json"), []byte(`[{"id":"../x","carpeta":"/tmp"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Abrir(Opciones{Dir: dir}); err == nil {
		t.Fatal("tendría que rechazar el id inválido")
	}
	// Un correo raro no arma un id raro.
	e3, _, _ := nuevo(t)
	p, err := e3.AgregarPersona("diego@x.com", "../../etc@x.com", "")
	if err != nil || !IDValido(p.Oficina) {
		t.Fatalf("%v %q", err, p.Oficina)
	}
	// Una compartida con nombre largo y raro.
	o, err := e3.AbrirCompartida("diego@x.com", "../Ñandú  "+strings.Repeat("x", 80))
	if err != nil || !IDValido(o.ID) {
		t.Fatalf("%v %q", err, o.ID)
	}
}

func TestPersonalNoInvita(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	if err := e.Invitar("ana@x.com", "ana", "luis@x.com"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("esperaba ErrSinPermiso: %v", err)
	}
	if _, err := e.PedirCierre("ana@x.com", "ana"); !errors.Is(err, ErrPersonalNoSeCierra) {
		t.Fatalf("la personal no se cierra: %v", err)
	}
}

func TestInvitacionSoloAlAceptar(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	persona(t, e, "eva@x.com")
	c, err := e.AbrirCompartida("ana@x.com", "Equipo")
	if err != nil {
		t.Fatal(err)
	}
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.Invitar("ana@x.com", c.ID, "eva@x.com")
	if _, ok := e.PapelEn("luis@x.com", c.ID); ok {
		t.Fatal("sin aceptar no hay papel")
	}
	if err := e.Invitar("ana@x.com", c.ID, "luis@x.com"); !errors.Is(err, ErrYaInvitada) {
		t.Fatalf("esperaba ErrYaInvitada: %v", err)
	}
	if err := e.ResponderInvitacion("luis@x.com", c.ID, true); err != nil {
		t.Fatal(err)
	}
	if p, ok := e.PapelEn("luis@x.com", c.ID); !ok || p != PapelMiembro {
		t.Fatal("tendría que ser miembro")
	}
	if err := e.ResponderInvitacion("eva@x.com", c.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.PapelEn("eva@x.com", c.ID); ok {
		t.Fatal("la rechazada no da papel")
	}
	if err := e.ResponderInvitacion("eva@x.com", c.ID, true); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("sin invitación no se acepta: %v", err)
	}
	if o, _ := e.Oficina(c.ID); len(o.Invitaciones) != 0 {
		t.Fatalf("quedaron invitaciones: %+v", o.Invitaciones)
	}
}

func TestInvitarSoloPersonasDelEdificio(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	if err := e.Invitar("ana@x.com", c.ID, "nadie@x.com"); !errors.Is(err, ErrNoEsPersona) {
		t.Fatalf("esperaba ErrNoEsPersona: %v", err)
	}
	// Quien administra por entorno sí está en el edificio.
	if err := e.Invitar("ana@x.com", c.ID, "diego@x.com"); err != nil {
		t.Fatal(err)
	}
}

func TestMiembroNoInvita(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	persona(t, e, "eva@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	if err := e.Invitar("luis@x.com", c.ID, "eva@x.com"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("esperaba ErrSinPermiso: %v", err)
	}
	if err := e.CambiarPapel("luis@x.com", c.ID, "luis@x.com", PapelTitular); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro no se asciende solo: %v", err)
	}
	if err := e.SacarMiembro("luis@x.com", c.ID, "ana@x.com"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro no saca: %v", err)
	}
	// Una titular sí puede pasar a miembro a titular y volverlo.
	if err := e.CambiarPapel("ana@x.com", c.ID, "luis@x.com", PapelTitular); err != nil {
		t.Fatal(err)
	}
	if err := e.CambiarPapel("luis@x.com", c.ID, "ana@x.com", PapelMiembro); err != nil {
		t.Fatal(err)
	}
	if err := e.CambiarPapel("luis@x.com", c.ID, "luis@x.com", PapelMiembro); !errors.Is(err, ErrUltimaTitular) {
		t.Fatalf("esperaba ErrUltimaTitular: %v", err)
	}
	if err := e.CambiarPapel("luis@x.com", c.ID, "ana@x.com", Papel("jefe")); !errors.Is(err, ErrPapelInvalido) {
		t.Fatalf("esperaba ErrPapelInvalido: %v", err)
	}
	if err := e.SacarMiembro("luis@x.com", c.ID, "ana@x.com"); err != nil {
		t.Fatal(err)
	}
}

func TestUltimaTitularNoSeVa(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	if err := e.Irse("ana@x.com", c.ID); !errors.Is(err, ErrUltimaTitular) {
		t.Fatalf("esperaba ErrUltimaTitular: %v", err)
	}
	if err := e.Irse("luis@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.Irse("ana@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	o, _ := e.Oficina(c.ID)
	if o.CerradaEl == "" {
		t.Fatal("sola, irse la cierra")
	}
	if existe(filepath.Join(dir, "oficinas", c.ID)) || !existe(filepath.Join(dir, "cerradas", c.ID+"-20261201")) {
		t.Fatal("la carpeta tendría que estar en cerradas")
	}
	if err := e.Irse("ana@x.com", "ana"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("de la personal no se va: %v", err)
	}
}

func TestCierreEsperaATodas(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	e.CambiarPapel("ana@x.com", c.ID, "luis@x.com", PapelTitular)

	if _, err := e.PedirCierre("eva@x.com", c.ID); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("esperaba ErrSinPermiso: %v", err)
	}
	if cerrada, err := e.PedirCierre("ana@x.com", c.ID); err != nil || cerrada {
		t.Fatalf("la primera sólo deja el pedido: %v %v", cerrada, err)
	}
	// Repetir no cuenta doble.
	if cerrada, _ := e.PedirCierre("ana@x.com", c.ID); cerrada {
		t.Fatal("la misma titular dos veces no cierra")
	}
	if cerrada, err := e.PedirCierre("LUIS@x.com", c.ID); err != nil || !cerrada {
		t.Fatalf("la segunda cierra: %v %v", cerrada, err)
	}

	// Un pedido de hace 8 días vence.
	d, _ := e.AbrirCompartida("ana@x.com", "Otro")
	e.Invitar("ana@x.com", d.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", d.ID, true)
	e.CambiarPapel("ana@x.com", d.ID, "luis@x.com", PapelTitular)
	e.PedirCierre("ana@x.com", d.ID)
	r.pasan(dias(8))
	if ids, _ := e.Vencer(); len(ids) != 0 {
		t.Fatalf("no se borró nada: %v", ids)
	}
	if o, _ := e.Oficina(d.ID); o.Cierre != nil {
		t.Fatal("el pedido tendría que haber vencido")
	}
	// Y uno vencido que se vuelve a pedir arranca de cero.
	if cerrada, _ := e.PedirCierre("luis@x.com", d.ID); cerrada {
		t.Fatal("el pedido vencido no vale")
	}
}

func TestReabrirDentroDe30(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	nota := filepath.Join(dir, "oficinas", c.ID, "nota.md")
	if err := os.WriteFile(nota, []byte("mis notas"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.Irse("ana@x.com", c.ID)
	carpeta := filepath.Join(dir, "cerradas", c.ID+"-20261201")
	if !existe(carpeta) {
		t.Fatal("falta la cerrada")
	}
	if err := e.Reabrir("luis@x.com", c.ID); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("sólo una ex titular reabre: %v", err)
	}
	r.pasan(dias(29))
	if err := e.Reabrir("ana@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	if o, _ := e.Oficina(c.ID); o.CerradaEl != "" || !existe(filepath.Join(dir, "oficinas", c.ID)) {
		t.Fatal("tendría que estar abierta y con su carpeta")
	}
	if b, err := os.ReadFile(nota); err != nil || string(b) != "mis notas" {
		t.Fatalf("las notas tienen que volver: %q %v", b, err)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "cerradas")); len(es) != 0 {
		t.Fatalf("cerradas/ tendría que quedar vacía: %v", es)
	}
	if _, ok := e.PapelEn("ana@x.com", c.ID); !ok {
		t.Fatal("ana vuelve a ser titular")
	}

	// A los 31 días, se borra.
	e.Irse("ana@x.com", c.ID)
	r.pasan(dias(31))
	if err := e.Reabrir("ana@x.com", c.ID); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("a los 31 no se reabre: %v", err)
	}
	if ids, _ := e.Vencer(); len(ids) != 1 || ids[0] != c.ID {
		t.Fatalf("Vencer: %v", ids)
	}
	if _, ok := e.Oficina(c.ID); ok {
		t.Fatal("tendría que haber desaparecido")
	}
	if existe(filepath.Join(dir, "cerradas", c.ID+"-"+r.t.Add(-dias(31)).Format("20060102"))) {
		t.Fatal("la carpeta tendría que haberse borrado")
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "cerradas")); len(es) != 0 {
		t.Fatalf("quedó algo en cerradas: %v", es)
	}
}

func TestSacarPersona(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	persona(t, e, "eva@x.com")

	// Ana es la única titular de "Equipo", con Luis y Eva adentro (Luis entró antes).
	eq, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", eq.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", eq.ID, true)
	e.Invitar("ana@x.com", eq.ID, "eva@x.com")
	e.ResponderInvitacion("eva@x.com", eq.ID, true)
	// Ana sola en "Sola".
	so, _ := e.AbrirCompartida("ana@x.com", "Sola")
	// Ana invitó a alguien que no contestó.
	e.Invitar("luis@x.com", eq.ID, "eva@x.com") // da error (no titular): no importa
	// Ana es miembro de una de Luis, con invitación pendiente en otra.
	lu, _ := e.AbrirCompartida("luis@x.com", "De Luis")
	e.Invitar("luis@x.com", lu.ID, "ana@x.com")

	if err := e.SacarPersona("ana@x.com", "eva@x.com"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("sólo administra quien administra: %v", err)
	}
	if err := e.SacarPersona("diego@x.com", "nadie@x.com"); !errors.Is(err, ErrNoEsPersona) {
		t.Fatalf("esperaba ErrNoEsPersona: %v", err)
	}
	if err := e.SacarPersona("diego@x.com", "ANA@x.com"); err != nil {
		t.Fatal(err)
	}
	if e.EsPersona("ana@x.com") {
		t.Fatal("ana ya no es persona")
	}
	// Su personal, cerrada.
	if o, _ := e.Oficina("ana"); o.CerradaEl == "" || existe(filepath.Join(dir, "oficinas", "ana")) {
		t.Fatal("su personal tendría que estar cerrada")
	}
	// La compartida con más gente: sale de ahí y pasa a titular el más antiguo (Luis).
	o, _ := e.Oficina(eq.ID)
	if _, ok := e.PapelEn("ana@x.com", eq.ID); ok {
		t.Fatal("ana tendría que haber salido de Equipo")
	}
	if p, _ := e.PapelEn("luis@x.com", eq.ID); p != PapelTitular || o.CerradaEl != "" {
		t.Fatalf("luis tendría que ser titular: %v", p)
	}
	if p, _ := e.PapelEn("eva@x.com", eq.ID); p != PapelMiembro {
		t.Fatalf("eva sigue de miembro: %v", p)
	}
	// La que tenía sola, se cierra.
	if o, _ := e.Oficina(so.ID); o.CerradaEl == "" {
		t.Fatal("Sola tendría que cerrarse")
	}
	// La invitación pendiente se va.
	if o, _ := e.Oficina(lu.ID); len(o.Invitaciones) != 0 {
		t.Fatal("la invitación pendiente de ana tendría que irse")
	}
	// Se guardó.
	e2, _ := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if e2.EsPersona("ana@x.com") {
		t.Fatal("el disco no refleja que se la sacó")
	}
}

func TestVuelveDentroDe30(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	nota := filepath.Join(dir, "oficinas", "ana", "nota.md")
	if err := os.WriteFile(nota, []byte("mis notas"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.SacarPersona("diego@x.com", "ana@x.com")
	r.pasan(dias(10))
	p, err := e.AgregarPersona("diego@x.com", "ana@x.com", "Ana")
	if err != nil || p.Oficina != "ana" {
		t.Fatalf("tendría que reabrir la misma: %v %+v", err, p)
	}
	if o, _ := e.Oficina("ana"); o.CerradaEl != "" || !existe(filepath.Join(dir, "oficinas", "ana")) {
		t.Fatal("la personal tendría que estar abierta")
	}
	if p, _ := e.PapelEn("ana@x.com", "ana"); p != PapelTitular {
		t.Fatal("ana vuelve a ser titular de la suya")
	}
	if b, err := os.ReadFile(nota); err != nil || string(b) != "mis notas" {
		t.Fatalf("las notas tienen que volver: %q %v", b, err)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "cerradas")); len(es) != 0 {
		t.Fatalf("cerradas/ tendría que quedar vacía: %v", es)
	}

	// A los 40 días, otra.
	e.SacarPersona("diego@x.com", "ana@x.com")
	r.pasan(dias(40))
	p, err = e.AgregarPersona("diego@x.com", "ana@x.com", "Ana")
	if err != nil || p.Oficina != "ana-2" {
		t.Fatalf("tendría que crear otra: %v %+v", err, p)
	}
	if !existe(filepath.Join(dir, "oficinas", "ana-2")) {
		t.Fatal("falta la carpeta de la nueva")
	}
}

func TestAdminPorEntornoNoSeSaca(t *testing.T) {
	e, _, _ := nuevo(t, "diego@x.com", "SOCIA@x.com")
	if err := e.SacarPersona("diego@x.com", "socia@x.com"); !errors.Is(err, ErrAdminPorEntorno) {
		t.Fatalf("esperaba ErrAdminPorEntorno: %v", err)
	}
	if err := e.SacarPersona("diego@x.com", "diego@X.com"); !errors.Is(err, ErrAdminPorEntorno) {
		t.Fatalf("esperaba ErrAdminPorEntorno: %v", err)
	}
	if !e.EsPersona("socia@x.com") {
		t.Fatal("sigue adentro")
	}
}

func TestNoSeMueveLaCarpetaDeAfuera(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	afuera := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(afuera, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(afuera, "nota.md"), []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Una compartida cuya carpeta está fuera de Dir, como la de Diego.
	e.mu.Lock()
	e.oficinas = append(e.oficinas, &Oficina{ID: "raiz", Nombre: "Raíz", Tipo: TipoCompartida, Carpeta: afuera, DeLaRaiz: true,
		Creada: e.ts(), Miembros: []Miembro{{Correo: "ana@x.com", Papel: PapelTitular, Desde: e.ts()}}})
	e.mu.Unlock()

	if cerrada, err := e.PedirCierre("ana@x.com", "raiz"); err != nil || !cerrada {
		t.Fatalf("%v %v", cerrada, err)
	}
	o, _ := e.Oficina("raiz")
	if o.CerradaEl == "" || o.Carpeta != afuera || !existe(filepath.Join(afuera, "nota.md")) {
		t.Fatalf("la carpeta de afuera no se mueve: %+v", o)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "cerradas")); len(es) != 0 {
		t.Fatalf("no tendría que haber nada en cerradas: %v", es)
	}
	// Ni al reabrir, ni al borrar para siempre.
	if err := e.Reabrir("ana@x.com", "raiz"); err != nil {
		t.Fatal(err)
	}
	e.PedirCierre("ana@x.com", "raiz")
	r.pasan(dias(31))
	if ids, _ := e.Vencer(); len(ids) != 1 || ids[0] != "raiz" {
		t.Fatalf("Vencer: %v", ids)
	}
	if !existe(filepath.Join(afuera, "nota.md")) {
		t.Fatal("la carpeta de afuera nunca se borra")
	}
}

func TestAuditoriaAnota(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	e.CambiarPapel("ana@x.com", c.ID, "luis@x.com", PapelTitular)
	e.MarcarSiemprePrendida("diego@x.com", c.ID, true)
	e.PedirCierre("ana@x.com", c.ID)
	e.SacarMiembro("ana@x.com", c.ID, "luis@x.com")
	e.Irse("ana@x.com", c.ID)
	r.pasan(dias(31))
	e.Vencer()
	e.SacarPersona("diego@x.com", "ana@x.com")

	f, err := os.Open(filepath.Join(dir, "auditoria.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	vistos := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var x map[string]string
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			t.Fatalf("renglón malo %q: %v", sc.Text(), err)
		}
		if x["el"] == "" || x["quien"] == "" || x["que"] == "" {
			t.Fatalf("renglón incompleto: %v", x)
		}
		vistos[x["que"]] = true
	}
	for _, que := range []string{"persona.agregar", "oficina.abrir", "oficina.invitar", "invitacion.aceptar", "oficina.papel",
		"oficina.siempre-prendida", "oficina.pedir-cierre", "oficina.sacar-miembro", "oficina.irse", "oficina.cerrar",
		"oficina.borrar", "persona.sacar"} {
		if !vistos[que] {
			t.Errorf("falta %q en la auditoría", que)
		}
	}
	if st, _ := os.Stat(filepath.Join(dir, "auditoria.jsonl")); st.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("permisos: %v", st.Mode())
	}
}

func TestTocarUsoUnaVezPorMinuto(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	e.TocarUso("ana")
	o1, _ := e.Oficina("ana")
	r.pasan(30 * time.Second)
	e.TocarUso("ana")
	if o, _ := e.Oficina("ana"); o.UltimoUso != o1.UltimoUso || o1.UltimoUso == "" {
		t.Fatal("no tendría que haberse guardado de nuevo")
	}
	r.pasan(31 * time.Second)
	e.TocarUso("ana")
	if o, _ := e.Oficina("ana"); o.UltimoUso == o1.UltimoUso {
		t.Fatal("tendría que haberse actualizado")
	}
	e.TocarUso("../x") // no explota
}

func TestConcurrente(t *testing.T) {
	e, _, dir := nuevo(t)
	for _, c := range []string{"ana@x.com", "luis@x.com", "eva@x.com", "pepe@x.com"} {
		persona(t, e, c)
	}
	var wg sync.WaitGroup
	for _, c := range []string{"ana@x.com", "luis@x.com", "eva@x.com", "pepe@x.com"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				o, err := e.AbrirCompartida(c, "Equipo")
				if err != nil {
					t.Error(err)
					return
				}
				e.TocarUso(o.ID)
				e.OficinasDe(c)
			}
		}()
	}
	wg.Wait()
	ids := map[string]bool{}
	for _, o := range e.Oficinas() {
		if ids[o.ID] {
			t.Fatalf("id repetido %s", o.ID)
		}
		ids[o.ID] = true
	}
	e2, err := Abrir(Opciones{Dir: dir})
	if err != nil || len(e2.Oficinas()) != 24 {
		t.Fatalf("%v %d", err, len(e2.Oficinas()))
	}
}

func TestSacarPersonaLaSacaDeLasCerradas(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	e.CambiarPapel("ana@x.com", c.ID, "luis@x.com", PapelTitular)
	e.PedirCierre("ana@x.com", c.ID)
	if cerrada, _ := e.PedirCierre("luis@x.com", c.ID); !cerrada {
		t.Fatal("tendría que haberse cerrado")
	}
	if err := e.SacarPersona("diego@x.com", "luis@x.com"); err != nil {
		t.Fatal(err)
	}
	o, _ := e.Oficina(c.ID)
	if indiceMiembro(&o, "luis@x.com") >= 0 {
		t.Fatal("luis tendría que haber salido también de la cerrada")
	}
	if err := e.Reabrir("ana@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.PapelEn("luis@x.com", c.ID); ok {
		t.Fatal("luis no vuelve a entrar")
	}
	// Vuelve meses después: sin invitación no tiene nada.
	persona(t, e, "luis@x.com")
	if _, ok := e.PapelEn("luis@x.com", c.ID); ok {
		t.Fatal("luis tendría que necesitar invitación")
	}
	if cerrada, _ := e.PedirCierre("ana@x.com", c.ID); !cerrada {
		t.Fatal("ana sola tendría que poder cerrar")
	}
}

func TestReabrirDescartaALosQueYaNoEstan(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Irse("ana@x.com", c.ID)
	e.mu.Lock()
	o := e.buscar(c.ID)
	o.Miembros = append(o.Miembros, Miembro{Correo: "fantasma@x.com", Papel: PapelTitular, Desde: e.ts()})
	e.mu.Unlock()
	if err := e.Reabrir("ana@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.PapelEn("fantasma@x.com", c.ID); ok {
		t.Fatal("quien no está en el edificio no vuelve")
	}
}

func TestGuardadoAMediasVuelveAlEstadoAnterior(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	falla := true
	original := escribir
	escribir = func(p string, b []byte, m os.FileMode) error {
		if falla && filepath.Base(p) == "personas.json" {
			return errors.New("disco lleno")
		}
		return original(p, b, m)
	}
	defer func() { escribir = original }()

	if _, err := e.AgregarPersona("diego@x.com", "luis@x.com", "Luis"); err == nil {
		t.Fatal("tendría que fallar")
	}
	if e.EsPersona("luis@x.com") {
		t.Fatal("la memoria tendría que haber vuelto atrás")
	}
	if existe(filepath.Join(dir, "oficinas", "luis")) {
		t.Fatal("la carpeta nueva tendría que haberse sacado")
	}
	falla = false
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := e2.Oficina("luis"); ok || e2.EsPersona("luis@x.com") || len(e2.Oficinas()) != 1 {
		t.Fatalf("el disco tendría que tener el estado anterior: %+v", e2.Oficinas())
	}
}

func TestFalloDeAuditoriaNoDeshaceNiFalla(t *testing.T) {
	e, _, dir := nuevo(t)
	if err := os.Mkdir(filepath.Join(dir, "auditoria.jsonl"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := e.AgregarPersona("diego@x.com", "ana@x.com", "Ana")
	if err != nil || p.Correo != "ana@x.com" {
		t.Fatalf("la operación salió bien: %v %+v", err, p)
	}
	if !e.EsPersona("ana@x.com") {
		t.Fatal("el cambio tiene que quedar")
	}
}

func TestVencerBarreLasCarpetasSinRegistro(t *testing.T) {
	e, r, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Irse("ana@x.com", c.ID)
	huerfana := filepath.Join(dir, "cerradas", "vieja-20200101")
	if err := os.MkdirAll(huerfana, 0o755); err != nil {
		t.Fatal(err)
	}
	r.pasan(dias(31))
	ids, err := e.Vencer()
	if err != nil || len(ids) != 1 {
		t.Fatalf("%v %v", ids, err)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "cerradas")); len(es) != 0 {
		t.Fatalf("tendría que quedar vacía: %v", es)
	}
}

func TestPedidoDeCierreVencidoNoSuma(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	e.CambiarPapel("ana@x.com", c.ID, "luis@x.com", PapelTitular)
	e.PedirCierre("ana@x.com", c.ID)
	r.pasan(dias(8))
	// Sin llamar a Vencer: la confirmación de Ana de hace 8 días no vale.
	if cerrada, err := e.PedirCierre("luis@x.com", c.ID); err != nil || cerrada {
		t.Fatalf("no tendría que cerrar: %v %v", cerrada, err)
	}
	if cerrada, _ := e.PedirCierre("ana@x.com", c.ID); !cerrada {
		t.Fatal("con las dos vigentes sí cierra")
	}
}

func TestSacarPersonaUnicaMiembroDeCerradaNoPanica(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Sola")
	e.Irse("ana@x.com", c.ID)
	if err := e.SacarPersona("diego@x.com", "ana@x.com"); err != nil {
		t.Fatal(err)
	}
	if e.EsPersona("ana@x.com") {
		t.Fatal("ana tendría que estar sacada")
	}
	if o, _ := e.Oficina(c.ID); len(o.Miembros) != 0 || o.CerradaEl == "" {
		t.Fatalf("la cerrada queda sin miembros: %+v", o)
	}
}

func TestSacarPersonaAscendeDentroDeUnaCerrada(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	persona(t, e, "eva@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Equipo")
	e.Invitar("ana@x.com", c.ID, "luis@x.com")
	e.ResponderInvitacion("luis@x.com", c.ID, true)
	r.pasan(time.Hour)
	e.Invitar("ana@x.com", c.ID, "eva@x.com")
	e.ResponderInvitacion("eva@x.com", c.ID, true)
	// Ana, única titular con más miembros, no se puede ir: se cierra con el pedido.
	if cerrada, _ := e.PedirCierre("ana@x.com", c.ID); !cerrada {
		t.Fatal("tendría que cerrarse")
	}
	if err := e.SacarPersona("diego@x.com", "ana@x.com"); err != nil {
		t.Fatal(err)
	}
	o, _ := e.Oficina(c.ID)
	if i := indiceMiembro(&o, "luis@x.com"); i < 0 || o.Miembros[i].Papel != PapelTitular {
		t.Fatalf("luis, el más antiguo, tendría que ser titular: %+v", o.Miembros)
	}
	if i := indiceMiembro(&o, "eva@x.com"); o.Miembros[i].Papel != PapelMiembro {
		t.Fatal("eva sigue de miembro")
	}
}

func TestBarridoDeCerradasSoloPorFormaYFecha(t *testing.T) {
	e, _, dir := nuevo(t)
	// El reloj está en 2026-12-01.
	hacer := func(n string) string {
		p := filepath.Join(dir, "cerradas", n)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	reciente := hacer("ana-20261129") // hace 2 días, sin registro
	rara := hacer("Cosa Rara")        // sin la forma
	sinFecha := hacer("ana-2026")     // sin la forma
	vieja := hacer("pepe-20261020")   // hace 42 días, sin registro
	registrada := hacer("eva-20261001")
	// Registrada con una ruta sucia (barra final).
	e.mu.Lock()
	e.oficinas = append(e.oficinas, &Oficina{ID: "eva", Nombre: "Eva", Tipo: TipoCompartida, CerradaEl: e.ts(),
		Carpeta: registrada + string(filepath.Separator) + "." + string(filepath.Separator)})
	e.mu.Unlock()
	if _, err := e.Vencer(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{reciente, rara, sinFecha, registrada} {
		if !existe(p) {
			t.Errorf("no tendría que haberse borrado %s", filepath.Base(p))
		}
	}
	if existe(vieja) {
		t.Error("la vieja sin registro tendría que haberse borrado")
	}
}

func TestRenombrarSoloLaTitular(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, err := e.AbrirCompartida("ana@x.com", "Casa")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Invitar("ana@x.com", c.ID, "luis@x.com"); err != nil {
		t.Fatal(err)
	}
	if err := e.ResponderInvitacion("luis@x.com", c.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.Renombrar("luis@x.com", c.ID, "Mía"); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro no renombra: %v", err)
	}
	if err := e.Renombrar("ana@x.com", c.ID, "   "); !errors.Is(err, ErrNombreVacio) {
		t.Fatalf("sin nombre: %v", err)
	}
	if err := e.Renombrar("ana@x.com", c.ID, strings.Repeat("a", 81)); !errors.Is(err, ErrNombreLargo) {
		t.Fatalf("nombre largo: %v", err)
	}
	if err := e.Renombrar("ana@x.com", c.ID, " Casa grande "); err != nil {
		t.Fatal(err)
	}
	o, _ := e.Oficina(c.ID)
	if o.Nombre != "Casa grande" || o.ID != c.ID {
		t.Fatalf("el nombre cambia y el id no: %+v", o)
	}
}

func TestCerradasDeSonLasQueLaPersonaPuedeReabrir(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, _ := e.AbrirCompartida("ana@x.com", "Casa")
	if got := e.CerradasDe("ana@x.com"); len(got) != 0 {
		t.Fatalf("abierta no cuenta: %v", got)
	}
	if _, err := e.PedirCierre("ana@x.com", c.ID); err != nil {
		t.Fatal(err)
	}
	got := e.CerradasDe(" ANA@x.com ")
	if len(got) != 1 || got[0].ID != c.ID {
		t.Fatalf("ana la puede reabrir: %v", got)
	}
	if got[0].SeBorraEl() == "" {
		t.Fatal("tiene que decir cuándo se borra")
	}
	if got := e.CerradasDe("luis@x.com"); len(got) != 0 {
		t.Fatalf("luis no era titular: %v", got)
	}
	r.pasan(dias(31))
	if got := e.CerradasDe("ana@x.com"); len(got) != 0 {
		t.Fatalf("pasados los 30 días ya no: %v", got)
	}
}

func TestAuditoriaDevuelveLoUltimoPrimero(t *testing.T) {
	e, _, _ := nuevo(t)
	if rs, err := e.Auditoria(10); err != nil || len(rs) != 0 {
		t.Fatalf("sin archivo no hay nada: %v %v", rs, err)
	}
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	e.Registrar("token:x", "llave.herramienta-rechazada", "ana", "recall")
	rs, err := e.Auditoria(2)
	if err != nil || len(rs) != 2 {
		t.Fatalf("pedí 2: %v %v", rs, err)
	}
	if rs[0].Que != "llave.herramienta-rechazada" || rs[1].Que != "persona.agregar" || rs[1].A != "luis@x.com" {
		t.Fatalf("el más nuevo primero: %+v", rs)
	}
	todos, _ := e.Auditoria(0)
	if len(todos) != 3 {
		t.Fatalf("sin tope trae todo: %d", len(todos))
	}
}

// Leer la auditoría no puede quedar esperando el candado general: el hall la pide seguido y el archivo puede
// ser grande. Anotar es sólo agregar con O_APPEND, así que leer y anotar a la vez es seguro.
func TestAuditoriaSeLeeSinElCandadoGeneral(t *testing.T) {
	e, _, _ := nuevo(t)
	e.Registrar("token:x", "prueba", "ana", "uno")
	e.mu.Lock() // alguien más está cambiando el edificio
	listo := make(chan error, 1)
	go func() { _, err := e.Auditoria(10); listo <- err }()
	select {
	case err := <-listo:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Error("Auditoria se quedó esperando el candado general")
	}
	e.mu.Unlock()
}

func TestAuditoriaSeLeeMientrasSeAnota(t *testing.T) {
	e, _, _ := nuevo(t)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			e.Registrar("token:x", "prueba", "ana", "x")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			if _, err := e.Auditoria(20); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
	if rs, _ := e.Auditoria(0); len(rs) != 200 {
		t.Errorf("se esperaban 200 renglones y hay %d", len(rs))
	}
}
