package edificio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// equipoDe arma una compartida «Equipo» con Ana de titular y Luis de miembro.
func equipoDe(t *testing.T, e *Edificio) string {
	t.Helper()
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	c, err := e.AbrirCompartida("ana@x.com", "Equipo")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Invitar("ana@x.com", c.ID, "luis@x.com"); err != nil {
		t.Fatal(err)
	}
	if err := e.ResponderInvitacion("luis@x.com", c.ID, true); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func crear(t *testing.T, e *Edificio, correo, id, nombre string) (string, Llave) {
	t.Helper()
	s, l, err := e.CrearLlave(correo, id, nombre, OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	return s, l
}

func TestLlaveEntraSoloASuOficina(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	s, l := crear(t, e, "ana@x.com", "ana", "agente")
	if !strings.HasPrefix(s, "cogo_") || len(s) != len("cogo_")+32 {
		t.Fatalf("secreto raro: %q", s)
	}
	if l.Hash != "" || l.Oficina != "ana" || l.Creador != "ana@x.com" {
		t.Fatalf("llave devuelta: %+v", l)
	}
	got, ok := e.VerificarLlave(s)
	if !ok || got.Oficina != "ana" || got.Nombre != "agente" || got.Hash != "" {
		t.Fatalf("verificar: %+v %v", got, ok)
	}
	if _, ok := e.VerificarLlave(s + "x"); ok {
		t.Fatal("un secreto distinto no entra")
	}
	// Quien no está adentro no crea llaves en esa oficina.
	if _, _, err := e.CrearLlave("luis@x.com", "ana", "mia", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("esperaba ErrSinPermiso: %v", err)
	}
	if _, _, err := e.CrearLlave("ana@x.com", "no-existe", "x", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrNoExiste) {
		t.Fatalf("esperaba ErrNoExiste: %v", err)
	}
	// En el disco sólo está el hash, nunca el secreto.
	b, err := os.ReadFile(filepath.Join(dir, "llaves.json"))
	if err != nil || strings.Contains(string(b), s) || !strings.Contains(string(b), hashSecreto(s)) {
		t.Fatalf("llaves.json: %v %s", err, b)
	}
	if a, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl")); strings.Contains(string(a), s) || strings.Contains(string(a), hashSecreto(s)) {
		t.Fatal("la auditoría no lleva ni secreto ni hash")
	}
	// Y sobrevive a reabrir el edificio.
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := e2.VerificarLlave(s); !ok || got.Oficina != "ana" {
		t.Fatalf("reabierto: %+v %v", got, ok)
	}
}

func TestNombreRepetido(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	persona(t, e, "luis@x.com")
	_, l := crear(t, e, "ana@x.com", "ana", "agente")
	if _, _, err := e.CrearLlave("ana@x.com", "ana", "agente", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrNombreEnUso) {
		t.Fatalf("esperaba ErrNombreEnUso: %v", err)
	}
	if _, _, err := e.CrearLlave("ana@x.com", "ana", " AGENTE ", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrNombreEnUso) {
		t.Fatalf("mayúsculas y espacios no cambian el nombre: %v", err)
	}
	if err := e.RevocarLlave("ana@x.com", l.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.CrearLlave("ana@x.com", "ana", "agente", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrNombreEnUso) {
		t.Fatalf("revocada igual ocupa el nombre: %v", err)
	}
	if _, _, err := e.CrearLlave("luis@x.com", "luis", "agente", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); err != nil {
		t.Fatalf("en otra oficina se puede: %v", err)
	}
	if _, _, err := e.CrearLlave("ana@x.com", "ana", "  ", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrNombreVacio) {
		t.Fatalf("esperaba ErrNombreVacio: %v", err)
	}
}

func TestRevocarNoBorra(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	s, l := crear(t, e, "ana@x.com", "ana", "agente")
	if err := e.RevocarLlave("ana@x.com", l.ID); err != nil {
		t.Fatal(err)
	}
	ls := e.LlavesDe("ana")
	if len(ls) != 1 || ls[0].RevocadaEl != r.t.Format("2006-01-02T15:04:05Z") || ls[0].RevocadaPor != "ana@x.com" || ls[0].Hash != "" {
		t.Fatalf("LlavesDe: %+v", ls)
	}
	if _, ok := e.VerificarLlave(s); ok {
		t.Fatal("revocada no entra")
	}
	if err := e.RevocarLlave("ana@x.com", l.ID); err != nil {
		t.Fatalf("revocar dos veces no falla: %v", err)
	}
	if err := e.RevocarLlave("ana@x.com", "lk_nada"); !errors.Is(err, ErrLlaveNoExiste) {
		t.Fatalf("esperaba ErrLlaveNoExiste: %v", err)
	}
}

func TestVencida(t *testing.T) {
	e, r, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	s, _, err := e.CrearLlave("ana@x.com", "ana", "corta", OpcionesLlave{Vence: "2026-12-03", SoloLectura: false, Alcance: nil})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.CrearLlave("ana@x.com", "ana", "mala", OpcionesLlave{Vence: "mañana", SoloLectura: false, Alcance: nil}); !errors.Is(err, ErrVenceInvalido) {
		t.Fatalf("esperaba ErrVenceInvalido: %v", err)
	}
	r.pasan(dias(2)) // 3/12: el día del vencimiento todavía entra
	if _, ok := e.VerificarLlave(s); !ok {
		t.Fatal("el último día entra")
	}
	r.pasan(dias(1)) // 4/12
	if _, ok := e.VerificarLlave(s); ok {
		t.Fatal("vencida no entra")
	}
}

func TestMiembroRevocaSoloLasSuyas(t *testing.T) {
	e, _, _ := nuevo(t)
	c := equipoDe(t, e)
	_, deAna := crear(t, e, "ana@x.com", c, "de-ana")
	_, deLuis := crear(t, e, "luis@x.com", c, "de-luis")
	if err := e.RevocarLlave("luis@x.com", deAna.ID); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("un miembro no revoca la de otro: %v", err)
	}
	if err := e.RevocarLlave("luis@x.com", deLuis.ID); err != nil {
		t.Fatalf("la suya sí: %v", err)
	}
	_, otra := crear(t, e, "luis@x.com", c, "otra-de-luis")
	if err := e.RevocarLlave("ana@x.com", otra.ID); err != nil {
		t.Fatalf("una titular revoca cualquiera: %v", err)
	}
	// Alguien de afuera no revoca nada.
	persona(t, e, "eva@x.com")
	if err := e.RevocarLlave("eva@x.com", deAna.ID); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("esperaba ErrSinPermiso: %v", err)
	}
}

func TestAlcance(t *testing.T) {
	e, _, _ := nuevo(t)
	persona(t, e, "ana@x.com")
	e.HerramientasValidas([]string{"recall", "capture"})
	_, l, err := e.CrearLlave("ana@x.com", "ana", "solo-recall", OpcionesLlave{Vence: "", SoloLectura: true, Alcance: []string{"recall"}})
	if err != nil {
		t.Fatal(err)
	}
	if !l.Permite("recall") || l.Permite("capture") || !l.SoloLectura {
		t.Fatalf("alcance: %+v", l)
	}
	_, todas := crear(t, e, "ana@x.com", "ana", "todas")
	if !todas.Permite("recall") || !todas.Permite("capture") || !todas.Permite("lo-que-sea") {
		t.Fatal("alcance vacío = todas")
	}
	if _, _, err := e.CrearLlave("ana@x.com", "ana", "mala", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: []string{"recall", "inventada"}}); !errors.Is(err, ErrAlcanceInvalido) {
		t.Fatalf("esperaba ErrAlcanceInvalido: %v", err)
	}
	// Modificar lo que devolvió no cambia lo guardado.
	l.Alcance[0] = "capture"
	if got := e.LlavesDe("ana"); !got[0].Permite("recall") || got[0].Permite("capture") {
		t.Fatalf("la copia no tendría que tocar lo guardado: %+v", got[0])
	}
}

func TestIrseRevocaSusLlaves(t *testing.T) {
	e, _, _ := nuevo(t)
	c := equipoDe(t, e)
	sL, _ := crear(t, e, "luis@x.com", c, "de-luis")
	sA, _ := crear(t, e, "ana@x.com", c, "de-ana")
	sP, _ := crear(t, e, "luis@x.com", "luis", "personal")
	if err := e.Irse("luis@x.com", c); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.VerificarLlave(sL); ok {
		t.Fatal("la de quien se fue tendría que estar revocada")
	}
	if _, ok := e.VerificarLlave(sA); !ok {
		t.Fatal("la de Ana sigue")
	}
	if _, ok := e.VerificarLlave(sP); !ok {
		t.Fatal("la de su oficina personal sigue")
	}
}

func TestSacarMiembroRevocaSusLlaves(t *testing.T) {
	e, _, _ := nuevo(t)
	c := equipoDe(t, e)
	sL, _ := crear(t, e, "luis@x.com", c, "de-luis")
	if err := e.SacarMiembro("ana@x.com", c, "luis@x.com"); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.VerificarLlave(sL); ok {
		t.Fatal("tendría que estar revocada")
	}
	if ls := e.LlavesDe(c); ls[0].RevocadaPor != "ana@x.com" {
		t.Fatalf("la revocó Ana: %+v", ls[0])
	}
}

func TestSacarPersonaRevocaEnTodas(t *testing.T) {
	e, _, _ := nuevo(t)
	c := equipoDe(t, e)
	s1, _ := crear(t, e, "luis@x.com", c, "en-equipo")
	s2, _ := crear(t, e, "luis@x.com", "luis", "en-personal")
	sA, _ := crear(t, e, "ana@x.com", c, "de-ana")
	if err := e.SacarPersona("diego@x.com", "luis@x.com"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{s1, s2} {
		if _, ok := e.VerificarLlave(s); ok {
			t.Fatal("las de la persona sacada tienen que estar revocadas")
		}
	}
	if _, ok := e.VerificarLlave(sA); !ok {
		t.Fatal("la de Ana sigue")
	}
	// Al volver dentro de los 30 días, su oficina personal sigue con las llaves revocadas.
	persona(t, e, "luis@x.com")
	if _, ok := e.VerificarLlave(s2); ok {
		t.Fatal("siguen revocadas")
	}
}

func TestCerrarRevocaTodas(t *testing.T) {
	e, _, _ := nuevo(t)
	c := equipoDe(t, e)
	s, _ := crear(t, e, "luis@x.com", c, "x")
	if cerrada, err := e.PedirCierre("ana@x.com", c); err != nil || !cerrada {
		t.Fatalf("cierre: %v %v", cerrada, err)
	}
	if _, ok := e.VerificarLlave(s); ok {
		t.Fatal("cerrada no deja entrar")
	}
	if ls := e.LlavesDe(c); len(ls) != 1 || ls[0].RevocadaPor != "ana@x.com" {
		t.Fatalf("tendría que estar revocada por quien cerró: %+v", ls)
	}
	// Reabrir no las revive.
	if err := e.Reabrir("ana@x.com", c); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.VerificarLlave(s); ok {
		t.Fatal("siguen revocadas")
	}
}

func TestVerificarLlaveNoEscribeUltimoUso(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	s, _ := crear(t, e, "ana@x.com", "ana", "agente")
	e.VerificarLlave(s)
	if l := e.LlavesDe("ana")[0]; l.UltimoUso != "" {
		t.Fatalf("verificar no tendría que anotar el uso: %+v", l)
	}
	e2, _ := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if e2.LlavesDe("ana")[0].UltimoUso != "" {
		t.Fatal("tampoco en disco")
	}
}

func TestGuardadoFallidoDeshaceLaLlave(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	original := escribir
	escribir = func(p string, b []byte, m os.FileMode) error {
		if filepath.Base(p) == "personas.json" {
			return errors.New("disco lleno")
		}
		return original(p, b, m)
	}
	defer func() { escribir = original }()
	if _, _, err := e.CrearLlave("ana@x.com", "ana", "x", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil}); err == nil {
		t.Fatal("tendría que fallar")
	}
	if len(e.LlavesDe("ana")) != 0 {
		t.Fatal("la memoria tendría que volver atrás")
	}
	escribir = original
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil || len(e2.LlavesDe("ana")) != 0 {
		t.Fatalf("el disco tendría que quedar sin la llave: %v", err)
	}
}

func TestVencerSueltaLasLlavesDeLasBorradas(t *testing.T) {
	e, r, _ := nuevo(t)
	c := equipoDe(t, e)
	crear(t, e, "ana@x.com", c, "x")
	crear(t, e, "ana@x.com", "ana", "y")
	if _, err := e.PedirCierre("ana@x.com", c); err != nil {
		t.Fatal(err)
	}
	r.pasan(dias(31))
	if _, err := e.Vencer(); err != nil {
		t.Fatal(err)
	}
	if len(e.LlavesDe(c)) != 0 || len(e.LlavesDe("ana")) != 1 {
		t.Fatalf("tendrían que irse sólo las de la borrada: %+v / %+v", e.LlavesDe(c), e.LlavesDe("ana"))
	}
}

func TestLlavesALaVez(t *testing.T) {
	e, _, dir := nuevo(t)
	persona(t, e, "ana@x.com")
	var wg sync.WaitGroup
	var mu sync.Mutex
	var ok, enUso, otro int
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := e.CrearLlave("ana@x.com", "ana", "x", OpcionesLlave{Vence: "", SoloLectura: false, Alcance: nil})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrNombreEnUso):
				enUso++
			default:
				otro++
			}
		}()
	}
	wg.Wait()
	if ok != 1 || enUso != 19 || otro != 0 {
		t.Fatalf("ok=%d enUso=%d otro=%d", ok, enUso, otro)
	}
	e2, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil || len(e2.LlavesDe("ana")) != 1 {
		t.Fatalf("llaves.json tiene que leerse sano con una llave: %v %+v", err, e2.LlavesDe("ana"))
	}
}

func TestLlavesViejasQuedanDeLaCasa(t *testing.T) {
	dir := t.TempDir()
	viejo := `[{"id":"lk_a","oficina":"ana","nombre":"vieja","creador":"ana@x.com","hash":"h","creada":"2026-12-01T10:00:00Z"}]`
	if err := os.WriteFile(filepath.Join(dir, "llaves.json"), []byte(viejo), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := Abrir(Opciones{Dir: dir, Admins: []string{"diego@x.com"}})
	if err != nil {
		t.Fatal(err)
	}
	ls := e.LlavesDe("ana")
	if len(ls) != 1 || ls[0].Rol != "" || ls[0].Afuera || ls[0].Programa != "" {
		t.Fatalf("llave vieja: %+v", ls)
	}
}

func TestCrearLlaveTitularEligeRolYAfuera(t *testing.T) {
	e, _, _ := nuevo(t)
	id := equipoDe(t, e)
	_, l, err := e.CrearLlave("ana@x.com", id, "sec", OpcionesLlave{Rol: RolSecretaria, Afuera: false})
	if err != nil || l.Rol != RolSecretaria || l.Afuera {
		t.Fatalf("titular: %+v %v", l, err)
	}
	_, l, err = e.CrearLlave("ana@x.com", id, "ext", OpcionesLlave{Rol: RolExperto, Afuera: true})
	if err != nil || l.Rol != RolExperto || !l.Afuera {
		t.Fatalf("titular: %+v %v", l, err)
	}
	if _, _, err := e.CrearLlave("ana@x.com", id, "mal", OpcionesLlave{Rol: "jefe"}); err == nil {
		t.Fatal("un rol inventado no se acepta")
	}
}

func TestCrearLlaveMiembroNaceSinRolYDeAfuera(t *testing.T) {
	e, _, _ := nuevo(t)
	id := equipoDe(t, e)
	_, l, err := e.CrearLlave("luis@x.com", id, "mia", OpcionesLlave{Rol: RolExperto, Afuera: false})
	if err != nil || l.Rol != "" || !l.Afuera {
		t.Fatalf("miembro: %+v %v", l, err)
	}
}

func TestCambiarLlaveSoloTitulares(t *testing.T) {
	e, _, _ := nuevo(t)
	id := equipoDe(t, e)
	_, l, _ := e.CrearLlave("luis@x.com", id, "mia", OpcionesLlave{})
	rol, no := RolExperto, false
	if err := e.CambiarLlave("luis@x.com", id, l.ID, CambioLlave{Rol: &rol}); !errors.Is(err, ErrSinPermiso) {
		t.Fatalf("miembro: %v", err)
	}
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Rol: &rol, Afuera: &no}); err != nil {
		t.Fatal(err)
	}
	for _, x := range e.LlavesDe(id) {
		if x.ID == l.ID && (x.Rol != RolExperto || x.Afuera) {
			t.Fatalf("no cambió: %+v", x)
		}
	}
	if err := e.CambiarLlave("ana@x.com", id, "lk_nada", CambioLlave{Rol: &rol}); !errors.Is(err, ErrLlaveNoExiste) {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestCambiarLlaveRolInvalido(t *testing.T) {
	e, _, _ := nuevo(t)
	id := equipoDe(t, e)
	_, l, _ := e.CrearLlave("ana@x.com", id, "k", OpcionesLlave{})
	mal := "jefe"
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Rol: &mal}); err == nil {
		t.Fatal("rol inválido tiene que dar error")
	}
	e.HerramientasValidas([]string{"recall"})
	al := []string{"inventada"}
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Alcance: &al}); !errors.Is(err, ErrAlcanceInvalido) {
		t.Fatalf("alcance: %v", err)
	}
	ok := []string{"recall"}
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Alcance: &ok}); err != nil {
		t.Fatal(err)
	}
}

func TestCambiarLlaveQuedaEnLaAuditoria(t *testing.T) {
	e, _, dir := nuevo(t)
	id := equipoDe(t, e)
	e.HerramientasValidas([]string{"recall"})
	_, l, _ := e.CrearLlave("ana@x.com", id, "agente-x", OpcionesLlave{Afuera: true})
	rol, no, al := RolExperto, false, []string{"recall"}
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Rol: &rol, Afuera: &no, Alcance: &al}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl"))
	for _, que := range []string{"llave.rol", "llave.afuera", "llave.alcance"} {
		if !strings.Contains(string(b), que) {
			t.Errorf("falta %s en la auditoría: %s", que, b)
		}
	}
	if !strings.Contains(string(b), "agente-x") || !strings.Contains(string(b), "experto") {
		t.Errorf("tiene que llevar el nombre y el valor: %s", b)
	}
}

func TestCambiarLlaveRevocadaNo(t *testing.T) {
	e, _, _ := nuevo(t)
	id := equipoDe(t, e)
	_, l, _ := e.CrearLlave("ana@x.com", id, "k", OpcionesLlave{})
	if err := e.RevocarLlave("ana@x.com", l.ID); err != nil {
		t.Fatal(err)
	}
	rol := RolExperto
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Rol: &rol}); !errors.Is(err, ErrLlaveNoExiste) {
		t.Fatalf("revocada: %v", err)
	}
}

func TestCambiarLlaveSinCambioNoEscribeNiAudita(t *testing.T) {
	e, _, dir := nuevo(t)
	id := equipoDe(t, e)
	_, l, _ := e.CrearLlave("ana@x.com", id, "k", OpcionesLlave{Rol: RolExperto, Afuera: true})
	auditoria := func() string {
		b, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl"))
		return string(b)
	}
	antes := auditoria()
	var escrituras int
	orig := escribir
	escribir = func(ruta string, b []byte, m os.FileMode) error { escrituras++; return orig(ruta, b, m) }
	defer func() { escribir = orig }()

	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{}); err != nil {
		t.Fatal(err)
	}
	igual, si := RolExperto, true
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Rol: &igual, Afuera: &si}); err != nil {
		t.Fatal(err)
	}
	if escrituras != 0 {
		t.Errorf("sin cambio no se escribe a disco: %d escrituras", escrituras)
	}
	if auditoria() != antes {
		t.Errorf("sin cambio no se audita: %s", auditoria())
	}
}

// El mismo alcance en otro orden no es un cambio: no se audita.
func TestCambiarLlaveAlcanceEnOtroOrdenNoCambia(t *testing.T) {
	e, _, dir := nuevo(t)
	id := equipoDe(t, e)
	e.HerramientasValidas([]string{"recall", "search"})
	_, l, _ := e.CrearLlave("ana@x.com", id, "k", OpcionesLlave{Alcance: []string{"recall", "search"}})
	otro := []string{"search", "recall"}
	if err := e.CambiarLlave("ana@x.com", id, l.ID, CambioLlave{Alcance: &otro}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "auditoria.jsonl"))
	if strings.Contains(string(b), "llave.alcance") {
		t.Fatalf("el mismo alcance en otro orden no se audita: %s", b)
	}
}
