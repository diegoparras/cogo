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
	"strings"
	"syscall"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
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
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	ed, err := edificio.Abrir(edificio.Opciones{Dir: *dir, Admins: admins})
	if err != nil {
		return err
	}
	ed.HerramientasValidas(herramientasMCP())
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
	go prenderSiempreEncendidas(ctx, ed, enc)

	errSrv := make(chan error, 1)
	go func() { errSrv <- srv.ListenAndServe() }()
	fmt.Fprintf(os.Stderr, "cogo: edificio en %s [auth=%s] — %d administradores, carpeta %s\n", *httpAddr, authn.Mode(), len(admins), *dir)

	select {
	case err := <-errSrv:
		enc.ApagarTodas()
		return err
	case <-ctx.Done():
	}
	// Primero se apagan las oficinas (con su aviso y su espera); después se cierra la puerta.
	enc.ApagarTodas()
	cierre, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	return srv.Shutdown(cierre)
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
// clasificar (el test de seguridad exige que cada herramienta registrada esté en una de las dos listas).
func herramientasMCP() []string {
	var out []string
	for n := range toolsDeLectura {
		out = append(out, n)
	}
	for n := range toolsDeEscritura {
		out = append(out, n)
	}
	return out
}

// migrarAlEdificio es el paso desde el COGO de hoy (diseño 7.11): si el edificio todavía no tiene nada, el
// /vault de hoy pasa a ser la oficina personal del dueño (COGO_DUENO_DEL_VAULT, o el primer admin) y sus
// tokens pasan a ser llaves de esa oficina. La carpeta es COGO_VAULT, o /vault; si no existe, no migra nada.
// Un tokens.json roto o un dueño que no es admin son un error: el edificio no arranca sin las llaves.
func migrarAlEdificio(ed *edificio.Edificio, admins []string) error {
	vault := strings.TrimSpace(os.Getenv("COGO_VAULT"))
	if vault == "" {
		vault = "/vault"
	}
	info, err := os.Stat(vault)
	switch {
	case errors.Is(err, os.ErrNotExist):
		log.Printf("edificio: no hay carpeta de vault en %s: no se migra nada (COGO_VAULT)", vault)
		return nil
	case err != nil:
		return fmt.Errorf("no se pudo mirar la carpeta del vault %s: %w", vault, err)
	case !info.IsDir():
		log.Printf("edificio: %s no es una carpeta: no se migra nada (COGO_VAULT)", vault)
		return nil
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
