package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/grpc"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/decision"
	"github.com/diegoparras/cogo/internal/portero"
	"github.com/diegoparras/cogo/internal/portero/extmcp"
)

// El portero de herramientas (Fase 5) se enciende con COGO_PORTERO_ADDR, la
// dirección gRPC donde agentgateway le pregunta a COGO (por ejemplo
// 127.0.0.1:9100). Ver internal/portero y docs/deploy.md §10e.
//
// Reglas de seguridad:
//   - exige auth en COGO: el portero identifica a cada IA por su token;
//   - exige un secreto compartido con agentgateway (COGO_PORTERO_SECRET, o
//     uno generado en .cogo/portero.secret la primera vez);
//   - fuera de loopback avisa: el canal gRPC no va cifrado, y lleva tokens.

// tiempoDelPortero es lo que COGO se da para decidir: agentgateway espera 10 s
// y, con failClosed, si no contesta, no pasa nada.
const tiempoDelPortero = 8 * time.Second

func secretoDelPortero(dir string) (string, error) {
	if s := strings.TrimSpace(os.Getenv("COGO_PORTERO_SECRET")); s != "" {
		if len(s) < 24 {
			return "", fmt.Errorf("COGO_PORTERO_SECRET es muy corto: al menos 24 caracteres")
		}
		return s, nil
	}
	ruta := ArchivoSecretoDelPortero(dir)
	if b, err := os.ReadFile(ruta); err == nil && len(strings.TrimSpace(string(b))) >= 24 {
		return strings.TrimSpace(string(b)), nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	s := hex.EncodeToString(buf)
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(ruta, []byte(s+"\n"), 0o600); err != nil {
		return "", err
	}
	return s, nil
}

// ArchivoSecretoDelPortero es donde queda el secreto generado: agentgateway lo
// lee de ahí (backendAuth.key.file).
func ArchivoSecretoDelPortero(dir string) string {
	return filepath.Join(dir, ".cogo", "portero.secret")
}

// configurarPortero arranca el servidor gRPC si corresponde. Devuelve una
// función para pararlo (nil si está apagado).
func configurarPortero(d *deps, authn *auth.Auth, cat *portero.Catalogo) (func(), error) {
	addr := strings.TrimSpace(os.Getenv("COGO_PORTERO_ADDR"))
	if addr == "" {
		return nil, nil
	}
	if !authn.Enabled() {
		return nil, fmt.Errorf("el portero de herramientas identifica a cada IA por su token: necesita COGO_MCP_TOKEN (o AUTH_MODE=federado)")
	}
	secreto, err := secretoDelPortero(d.dir)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("portero: %w", err)
	}
	if !isLoopback(addr) {
		fmt.Fprintf(os.Stderr, "  ⚠ portero en %s: el canal con agentgateway no va cifrado; usalo solo dentro de una red privada.\n", addr)
	}
	srv := grpc.NewServer(grpc.UnaryInterceptor(portero.ConSecreto(secreto)))
	extmcp.RegisterExtMcpServer(srv, servidorDelPortero(d, authn, cat))
	go func() { _ = srv.Serve(ln) }()
	fmt.Fprintf(os.Stderr, "cogo: portero de herramientas en %s (agentgateway le pregunta acá)\n", addr)
	return srv.GracefulStop, nil
}

// El catálogo es uno solo por proceso: el visor y el portero escriben el mismo.
func servidorDelPortero(d *deps, authn *auth.Auth, cat *portero.Catalogo) *portero.Servidor {
	s := portero.Nuevo(d.dir, cat)
	s.Identificar = authn.Identificar
	s.Autorizar = autorizarHerramienta(d)
	return s
}

// autorizarHerramienta es `authorize` para una llamada a una herramienta. Si la
// persona ya la aprobó en la bandeja, pasa una vez. Si COGO no la autoriza,
// queda en la bandeja y la IA tiene que repetir la MISMA llamada después.
func autorizarHerramienta(d *deps) func(ctx context.Context, quien, texto, clase string) portero.Resultado {
	return func(ctx context.Context, quien, texto, clase string) portero.Resultado {
		ctx, cancel := context.WithTimeout(auth.ConIdentidad(ctx, quien, false), tiempoDelPortero)
		defer cancel()
		ahora := time.Now().UTC()
		dec := decision.Abrir(d.dir)
		if recibo, ok := dec.AprobadaEnBandeja(texto, ahora); ok && dec.Usar(recibo, texto, quien, ahora) == nil {
			_ = appendLog(d.dir, fmt.Sprintf("portero: %q approved by the person in the inbox, receipt %s, used by %s", texto, recibo, quien))
			return portero.Resultado{Pasa: true, Recibo: recibo}
		}
		v, veredicto, err := decidirAutorizacion(ctx, d, authorizeIn{Action: texto, Class: clase, FindSupport: true})
		if err != nil {
			return portero.Resultado{Motivo: "COGO could not decide: " + err.Error()}
		}
		recibo := reciboDe(veredicto)
		if v.Autoriza {
			return portero.Resultado{Pasa: true, Recibo: recibo}
		}
		motivo := "COGO: " + veredicto
		if r, ok := asentarEnLaBandeja(d, recibo, texto); ok {
			recibo = r
			motivo += "\n\nThis call is waiting in the person's COGO inbox (receipt " + r + "). Tell the person. " +
				"If they approve it there, make the SAME call again, with the same arguments: it goes through once."
		}
		return portero.Resultado{Motivo: motivo, Recibo: recibo}
	}
}

// cmdPortero: `cogo portero config` arma la configuración de agentgateway.
//
// Sin -salida la imprime, con las rutas del vault: sirve cuando COGO y
// agentgateway corren en la misma máquina, con el mismo usuario.
//
// Con -salida escribe en esa carpeta todo lo que agentgateway necesita leer
// —agentgateway.yaml, el secreto y las APIs convertidas— con las rutas de esa
// carpeta. Es para Docker: la carpeta es un volumen que comparten los dos
// contenedores y que agentgateway monta en la misma ruta. -dueno le da los
// archivos al usuario de agentgateway (siguen siendo 0600: solo él los lee).
func cmdPortero(args []string) error {
	if len(args) == 0 || args[0] != "config" {
		return fmt.Errorf("uso: cogo portero config [-vault dir] [-puerto 3000] [-cogo host:puerto] [-salida dir] [-dueno uid]")
	}
	fs := flag.NewFlagSet("portero config", flag.ExitOnError)
	dir := fs.String("vault", "vault", "vault directory")
	puerto := fs.Int("puerto", 3000, "where agentgateway listens for your AIs")
	cogo := fs.String("cogo", "", "how agentgateway reaches COGO's gatekeeper (default: COGO_PORTERO_HOST, else COGO_PORTERO_ADDR), e.g. cogo:9100")
	salida := fs.String("salida", "", "write agentgateway.yaml, the shared secret and the APIs into this folder (for Docker)")
	dueno := fs.Int("dueno", -1, "with -salida: give the files to this uid (agentgateway's user), keeping them 0600")
	_ = fs.Parse(args[1:])
	abs, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	secreto, err := secretoDelPortero(abs)
	if err != nil {
		return err
	}
	o := portero.OpcionesConfig{Puerto: *puerto, DireccionCOGO: direccionParaAgentgateway(*cogo),
		ArchivoSecreto: ArchivoSecretoDelPortero(abs), Vault: abs}
	cat := portero.Abrir(abs)
	if *salida == "" {
		y, err := portero.Config(cat, o, os.Getenv)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(y)
		return err
	}
	return exportarPortero(cat, o, secreto, abs, *salida, *dueno)
}

// direccionParaAgentgateway: la dirección donde COGO escucha (0.0.0.0:9100)
// no siempre es la que usa agentgateway para llegar (cogo:9100 en Docker).
func direccionParaAgentgateway(flag string) string {
	for _, v := range []string{flag, os.Getenv("COGO_PORTERO_HOST"), os.Getenv("COGO_PORTERO_ADDR")} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func exportarPortero(cat *portero.Catalogo, o portero.OpcionesConfig, secreto, vault, salida string, dueno int) error {
	dst, err := filepath.Abs(salida)
	if err != nil {
		return err
	}
	apis := filepath.Join(dst, "apis")
	if err := os.MkdirAll(apis, 0o700); err != nil {
		return err
	}
	o.ArchivoSecreto = filepath.Join(dst, "portero.secret")
	o.DirAPIs = apis
	y, err := portero.Config(cat, o, os.Getenv)
	if err != nil {
		return err
	}
	escritos := []string{dst, apis}
	escribir := func(ruta string, b []byte) error {
		if err := os.WriteFile(ruta, b, 0o600); err != nil {
			return err
		}
		escritos = append(escritos, ruta)
		return nil
	}
	if err := escribir(o.ArchivoSecreto, []byte(secreto+"\n")); err != nil {
		return err
	}
	for _, sv := range cat.Servicios() {
		if sv.Tipo != portero.TipoOpenAPI {
			continue
		}
		b, err := os.ReadFile(filepath.Join(portero.DirAPIs(vault), filepath.Base(sv.Esquema)))
		if err != nil {
			return fmt.Errorf("la API %s: %w", sv.Nombre, err)
		}
		if err := escribir(filepath.Join(apis, filepath.Base(sv.Esquema)), b); err != nil {
			return err
		}
	}
	if err := escribir(filepath.Join(dst, "agentgateway.yaml"), y); err != nil {
		return err
	}
	if dueno >= 0 {
		for _, r := range escritos {
			if err := os.Chown(r, dueno, dueno); err != nil {
				return fmt.Errorf("no pude darle %s al usuario %d: %w", r, dueno, err)
			}
		}
	}
	fmt.Fprintf(os.Stderr, "cogo: configuración del portero en %s (agentgateway -f %s)\n", dst, filepath.Join(dst, "agentgateway.yaml"))
	return nil
}
