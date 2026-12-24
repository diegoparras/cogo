package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/edificio"
)

// ganchoLocal lo llena, sólo al compilar con -tags hall_local, la prueba local del hall (scripts/hall-local.sh):
// entrada de mentira para ver la pantalla sin Lockatus. En el binario de verdad queda en nil.
var ganchoLocal func(ed *edificio.Edificio, enc *edificio.Encargado, rutas http.Handler) (http.Handler, func(*http.Request) (string, bool))

// cmdEdificio corre el edificio de oficinas: la portería que autentica, rutea y le pasa cada pedido al
// proceso de la oficina que corresponde. Es el proceso que se publica; las oficinas son sus hijos.
func cmdEdificio(args []string) error {
	fs := flag.NewFlagSet("edificio", flag.ExitOnError)
	httpAddr := fs.String("http", ":8080", "dirección donde escucha la portería")
	dir := fs.String("dir", "/edificio", "carpeta del edificio (personas, oficinas, llaves, auditoría)")
	_ = fs.Parse(args)

	admins := adminsDelEntorno()
	if len(admins) == 0 {
		return errors.New("el edificio necesita COGO_ADMINS: los correos, separados por coma, de quienes lo administran")
	}
	// Antes de crear nada: la carpeta del edificio y el vault no pueden quedar uno adentro del otro (el vault
	// cargaría las notas de todas las oficinas como propias, y el encierro dejaría pasar sus archivos).
	if err := comprobarAnidadas(*dir, vaultDelEntorno()); err != nil {
		return err
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	if err := comprobarVolumen(*dir, dispositivoDe); err != nil {
		return err
	}
	ed, err := edificio.Abrir(edificio.Opciones{Dir: *dir, Admins: admins})
	if err != nil {
		return err
	}
	ed.HerramientasValidas(herramientasMCP())
	ed.HerramientasDeLectura(herramientasDeLecturaMCP())
	if err := migrarAlEdificio(ed, admins); err != nil {
		return err
	}

	authn, err := auth.FromEnv(context.Background())
	if err != nil {
		return err
	}
	if !authn.Enabled() {
		return errors.New("el edificio necesita entrar con Lockatus (AUTH_MODE=federado y LOCKATUS_*) y/o COGO_MCP_TOKEN")
	}
	authn.SetPermitido(ed.EsPersona)
	if err := checkExposure(*httpAddr, authn); err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	enc := edificio.NuevoEncargado(arrancadorReal{exe: exe, dirEdificio: ed.Dir()}, edificio.OpcionesEncargado{})

	rutasAuth := http.NewServeMux()
	authn.RegisterRoutes(rutasAuth)
	var auth http.Handler = rutasAuth
	persona := authn.Sesion
	if ganchoLocal != nil { // sólo existe en el binario de prueba (-tags hall_local); en el de verdad es nil
		auth, persona = ganchoLocal(ed, enc, rutasAuth)
	}
	p := nuevaPorteria(opcionesPorteria{
		Edificio: ed, Encargado: enc, Raiz: os.Getenv("COGO_MCP_TOKEN"), Auth: auth,
		Persona: persona,
	})
	h := securityHeaders(p, os.Getenv("COOKIE_SECURE") == "1")

	srv := &http.Server{Addr: *httpAddr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer parar()

	go relojDelEdificio(ctx, ed, enc)
	go bajarActividadCada(ctx, ed, 5*time.Minute)
	go prenderSiempreEncendidas(ctx, ed, enc)

	errSrv := make(chan error, 1)
	go func() { errSrv <- srv.ListenAndServe() }()
	fmt.Fprintf(os.Stderr, "cogo: edificio en %s [auth=%s] — %d administradores, carpeta %s\n", *httpAddr, authn.Mode(), len(admins), *dir)

	select {
	case err := <-errSrv:
		enc.ApagarTodas()
		bajarActividad(ed)
		return err
	case <-ctx.Done():
	}
	// Primero se apagan las oficinas (con su aviso y su espera); después se cierra la puerta.
	enc.ApagarTodas()
	cierre, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	errCierre := srv.Shutdown(cierre)
	// Recién con la puerta cerrada se baja la actividad: ningún pedido nuevo anota después.
	bajarActividad(ed)
	return errCierre
}

// adminsDelEntorno lee COGO_ADMINS: correos separados por coma.
func adminsDelEntorno() []string {
	var out []string
	for _, c := range strings.Split(os.Getenv("COGO_ADMINS"), ",") {
		if c = edificio.Normalizar(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// herramientasMCP son los nombres de herramientas que un alcance puede nombrar: todas las que COGO sabe
// clasificar (el test de seguridad exige que cada herramienta registrada esté en una de las tres listas).
func herramientasMCP() []string {
	var out []string
	for n := range toolsDeLectura {
		out = append(out, n)
	}
	for n := range toolsDeEscritura {
		out = append(out, n)
	}
	for n := range toolsMixtas {
		out = append(out, n)
	}
	return out
}

// herramientasDeLecturaMCP son las herramientas que no escriben: con ellas el hall distingue a quien está
// escribiendo de quien sólo consulta.
func herramientasDeLecturaMCP() []string {
	var out []string
	for n := range toolsDeLectura {
		out = append(out, n)
	}
	// Las mixtas (`encargo`) nunca escriben notas: para el hall son lectura.
	for n := range toolsMixtas {
		out = append(out, n)
	}
	return out
}

// bajarActividad pasa a disco la actividad de las llaves. Un error se loguea sin contenido: lo anotado queda en
// memoria para el próximo intento.
func bajarActividad(ed *edificio.Edificio) {
	if err := ed.BajarActividad(); err != nil {
		log.Printf("edificio: no se pudo guardar la actividad de las llaves: %v", err)
	}
}

// bajarActividadCada guarda la actividad de las llaves cada tanto, hasta que se apaga el edificio.
func bajarActividadCada(ctx context.Context, ed *edificio.Edificio, cada time.Duration) {
	tic := time.NewTicker(cada)
	defer tic.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tic.C:
			bajarActividad(ed)
		}
	}
}

// vaultNinguno es el permiso explícito para una instalación nueva, sin vault de hoy: COGO_VAULT=ninguno.
const vaultNinguno = "ninguno"

// vaultDelEntorno es la carpeta del vault de hoy: COGO_VAULT, o /vault (lo que declara la imagen).
func vaultDelEntorno() string {
	if v := strings.TrimSpace(os.Getenv("COGO_VAULT")); v != "" {
		return v
	}
	return "/vault"
}

func esSinVault(v string) bool { return strings.EqualFold(strings.TrimSpace(v), vaultNinguno) }

// comprobarAnidadas no deja arrancar si la carpeta del edificio y la del vault son la misma o una cae adentro
// de la otra (con los enlaces simbólicos resueltos, igual que el encierro). Con COGO_VAULT=ninguno no hay vault.
func comprobarAnidadas(dirEdificio, vault string) error {
	if esSinVault(vault) {
		return nil
	}
	if core.SeSuperponen(dirEdificio, vault) {
		return fmt.Errorf("la carpeta del edificio (%s) y la del vault (%s, COGO_VAULT) son la misma o una está adentro de la otra: "+
			"las notas de todas las oficinas se leerían como notas de la oficina del vault. Poné el edificio en una carpeta aparte "+
			"(por ejemplo, --dir /edificio con el vault en /vault)", dirEdificio, vault)
	}
	return nil
}

// comprobarVolumen: con COGO_EDIFICIO_EXIGIR_VOLUMEN=1 (la imagen de Docker la declara), la carpeta del edificio
// tiene que vivir en un volumen o en una carpeta montada, no en la capa del contenedor: ahí se pierde con cada
// redeploy, y con ella las personas, las oficinas, las llaves y la marca de migración. Se sabe porque su st_dev
// es el mismo que el de `/`. COGO_EDIFICIO_EFIMERO=1 lo permite a propósito (una prueba). Fuera de Docker (sin la
// variable) no cambia nada; y donde no hay st_dev, tampoco.
func comprobarVolumen(dir string, dispositivo func(string) (uint64, error)) error {
	if os.Getenv("COGO_EDIFICIO_EXIGIR_VOLUMEN") != "1" || os.Getenv("COGO_EDIFICIO_EFIMERO") == "1" {
		return nil
	}
	raiz, err := dispositivo("/")
	if errors.Is(err, errSinDispositivo) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo ver en qué disco está la raíz para revisar el volumen del edificio: %w", err)
	}
	del, err := dispositivo(dir)
	if errors.Is(err, errSinDispositivo) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo ver en qué disco está la carpeta del edificio %s: %w", dir, err)
	}
	if raiz == del {
		return fmt.Errorf("la carpeta del edificio (%s) no es un volumen: vive en la capa del contenedor y se perdería en el próximo redeploy "+
			"(personas, oficinas, llaves y la marca de migración). Montá un volumen o una carpeta del servidor en %s; "+
			"si es una prueba y querés perderlo todo a propósito, poné COGO_EDIFICIO_EFIMERO=1", dir, dir)
	}
	return nil
}

// migrarAlEdificio es el paso desde el COGO de hoy (diseño 7.11): si el edificio todavía no tiene la marca de
// migración, el vault de hoy pasa a ser la oficina personal del dueño (COGO_DUENO_DEL_VAULT, o el primer admin)
// y sus tokens pasan a ser llaves de esa oficina. La carpeta es COGO_VAULT, o /vault.
//
// Sin la marca, el vault tiene que ser un vault de verdad: una carpeta que existe y tiene .cogo/. Si no, no se
// arranca: en Docker un /vault vacío es lo que queda cuando no se montó el volumen real, y migrar así dejaría la
// marca puesta y las llaves afuera para siempre. Una instalación nueva, sin vault, lo dice con COGO_VAULT=ninguno.
// Con la marca no se mira el vault (sólo se avisa, fuerte, si en su tokens.json quedan llaves que el edificio no
// tiene). Un tokens.json roto o un dueño que no es admin son un error: el edificio no arranca sin las llaves.
func migrarAlEdificio(ed *edificio.Edificio, admins []string) error {
	vault := vaultDelEntorno()
	if ed.Migrado() {
		avisarLlavesQueFaltan(ed, vault)
		return nil
	}
	if esSinVault(vault) {
		if err := ed.MarcarSinVault(); err != nil {
			return fmt.Errorf("no se pudo escribir la marca de migración: %w", err)
		}
		log.Printf("edificio: COGO_VAULT=ninguno: instalación nueva, sin vault de hoy; no se migra nada")
		return nil
	}
	info, err := os.Stat(vault)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("la carpeta del vault %s (COGO_VAULT) no existe. Si tenías COGO de antes, montá ahí el volumen del vault de siempre "+
			"y volvé a arrancar; si es una instalación nueva, sin vault, poné COGO_VAULT=ninguno", vault)
	case err != nil:
		return fmt.Errorf("no se pudo mirar la carpeta del vault %s: %w", vault, err)
	case !info.IsDir():
		return fmt.Errorf("el vault %s (COGO_VAULT) no es una carpeta. Apuntalo al vault de siempre o, si es una instalación nueva, "+
			"poné COGO_VAULT=ninguno", vault)
	}
	if i, err := os.Stat(filepath.Join(vault, ".cogo")); err != nil || !i.IsDir() {
		return fmt.Errorf("la carpeta del vault %s (COGO_VAULT) no tiene .cogo/: no parece un vault de COGO. En Docker, así queda un /vault vacío "+
			"cuando no se montó el volumen real: montalo y volvé a arrancar. Si es una instalación nueva, sin vault, poné COGO_VAULT=ninguno; "+
			"si es una carpeta de notas que COGO nunca usó, creale una carpeta .cogo adentro", vault)
	}
	dueno := edificio.Normalizar(os.Getenv("COGO_DUENO_DEL_VAULT"))
	if dueno == "" {
		dueno = admins[0]
	}
	hecho, err := ed.Migrar(vault, dueno)
	if err != nil {
		return fmt.Errorf("pasar el COGO de hoy al edificio: %w", err)
	}
	if hecho {
		log.Printf("edificio: el vault %s pasó a ser la oficina de %s", vault, dueno)
	} else {
		log.Printf("edificio: el vault %s ya estaba migrado: no se toca nada", vault)
	}
	return nil
}

// avisarLlavesQueFaltan: con la marca puesta, si el tokens.json del vault tiene llaves cuyo hash no está en las
// del edificio (el vault estaba mal montado en el primer arranque, o alguien creó llaves con un `serve` suelto),
// esos agentes no entran. Se grita en el log en cada arranque: cuántas y sus ids, nunca el hash ni el secreto.
func avisarLlavesQueFaltan(ed *edificio.Edificio, vault string) {
	if esSinVault(vault) {
		return
	}
	if i, err := os.Stat(filepath.Join(vault, ".cogo")); err != nil || !i.IsDir() {
		return
	}
	faltan, err := ed.LlavesDeHoyQueFaltan(vault)
	if err != nil {
		log.Printf("edificio: no se pudo revisar el tokens.json de %s: %v", vault, err)
		return
	}
	if len(faltan) == 0 {
		return
	}
	ids := faltan
	if len(ids) > 20 {
		ids = ids[:20]
	}
	log.Printf("edificio: ATENCIÓN: %d llave(s) de %s/.cogo/tokens.json no están en el edificio y esos agentes reciben 401 (ids: %s). "+
		"Si el vault estaba mal montado cuando se migró, mirá docs/deploy.md §17; si las creaste con un `serve` suelto, creá las llaves de nuevo en el hall",
		len(faltan), vault, strings.Join(ids, ", "))
}

// relojDelEdificio cada minuto apaga las oficinas quietas y vence lo que ya venció (cerradas viejas, pedidos).
func relojDelEdificio(ctx context.Context, ed *edificio.Edificio, enc *edificio.Encargado) {
	tic := time.NewTicker(time.Minute)
	defer tic.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tic.C:
			enc.Revisar()
			if borradas, err := ed.Vencer(); err != nil {
				log.Printf("edificio: al vencer lo viejo: %v", err)
			} else if len(borradas) > 0 {
				log.Printf("edificio: se borraron para siempre las oficinas %s", strings.Join(borradas, ", "))
			}
		}
	}
}

// prenderSiempreEncendidas prende al arrancar las oficinas marcadas «siempre prendida», en segundo plano para
// no frenar el arranque. Si una se cae después, se vuelve a prender con el próximo pedido.
func prenderSiempreEncendidas(ctx context.Context, ed *edificio.Edificio, enc *edificio.Encargado) {
	for _, o := range ed.Oficinas() {
		if !o.SiemprePrendida || o.CerradaEl != "" {
			continue
		}
		go func() {
			_, _, soltar, err := enc.Usar(ctx, o)
			if err != nil {
				log.Printf("edificio: no se pudo prender la oficina %s: %v", o.ID, err)
				return
			}
			soltar()
		}()
	}
}
