package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/diegoparras/cogo/internal/edificio"
)

// arrancadorReal lanza `cogo serve --detras-de-porteria` como proceso hijo, uno por oficina.
type arrancadorReal struct {
	exe         string // el binario de cogo (os.Executable)
	dirEdificio string // la carpeta del edificio: las oficinas que heredan el entorno no pueden leerla
}

func (a arrancadorReal) Arrancar(o edificio.Oficina, secreto string) (edificio.Proceso, error) {
	puerto, err := puertoLibre()
	if err != nil {
		return nil, err
	}
	direccion := "127.0.0.1:" + strconv.Itoa(puerto)
	args := []string{"serve", "--detras-de-porteria", "--http", direccion}
	if o.HeredaEntorno {
		// Hereda el entorno del contenedor y sus rutas de evidencia: no puede leer el edificio de los demás.
		args = append(args, "--vedar", a.dirEdificio)
	} else {
		args = append(args, "--confinar")
	}
	cmd := exec.Command(a.exe, args...)
	// Si un nieto heredó la salida y sigue vivo, Wait no se queda esperándola para siempre.
	cmd.WaitDelay = 5 * time.Second
	// El secreto va por el entorno, nunca por la línea de comandos (se vería en la lista de procesos).
	// COGO_TRUSTED_PROXIES: la oficina le cree el X-Forwarded-For sólo a la portería (loopback) para anotar la
	// IP real del cliente; Ambiente ya sacó la del contenedor, que no es para ella.
	cmd.Env = append(edificio.Ambiente(o, os.Environ()), "COGO_PORTERIA_SECRETO="+secreto, "COGO_TRUSTED_PROXIES=127.0.0.1/32")
	salida := &conPrefijo{prefijo: "[" + o.ID + "] "}
	cmd.Stdout, cmd.Stderr = salida, salida
	cmd.SysProcAttr = atributosDeHijo()
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("no se pudo lanzar la oficina: %w", err)
	}
	p := &procesoReal{cmd: cmd, direccion: direccion, hecho: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		salida.Volcar() // lo último que dijo, aunque no terminara en salto de línea
		close(p.hecho)
	}()
	return p, nil
}

// puertoLibre pide un puerto de loopback al sistema. Entre soltarlo y que lo use el hijo puede ganarlo otro
// proceso; si pasa, el hijo no llega a escuchar y la oficina se marca como caída, como cualquier otra falla.
func puertoLibre() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// procesoReal es un hijo en marcha.
type procesoReal struct {
	cmd       *exec.Cmd
	direccion string
	hecho     chan struct{}
	aviso     sync.Once
}

func (p *procesoReal) Direccion() string        { return p.direccion }
func (p *procesoReal) Termino() <-chan struct{} { return p.hecho }

// Listo espera a que /healthz conteste 200, o a que se acabe el tiempo, o a que el proceso se muera.
func (p *procesoReal) Listo(ctx context.Context) error {
	cli := &http.Client{Timeout: time.Second}
	tic := time.NewTicker(100 * time.Millisecond)
	defer tic.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+p.direccion+"/healthz", nil)
		if err != nil {
			return err
		}
		if resp, err := cli.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.hecho:
			return errors.New("el proceso terminó antes de estar listo")
		case <-tic.C:
		}
	}
}

// Apagar avisa (SIGTERM; donde no hay señales, a la fuerza) y, si al vencer la gracia sigue vivo, lo mata.
// Se puede llamar más de una vez, también a la vez.
func (p *procesoReal) Apagar(gracia time.Duration) error {
	select {
	case <-p.hecho:
		return nil
	default:
	}
	p.aviso.Do(func() {
		if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			_ = p.cmd.Process.Kill() // Windows no manda señales a un hijo
		}
	})
	t := time.NewTimer(gracia)
	defer t.Stop()
	select {
	case <-p.hecho:
		return nil
	case <-t.C:
	}
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// Volcar manda al log el renglón que quedó a medias (sin salto de línea), si lo hay.
func (c *conPrefijo) Volcar() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.resto) > 0 {
		log.Print(c.prefijo + string(bytes.TrimRight(c.resto, "\r")))
		c.resto = nil
	}
}

// conPrefijo manda al log cada línea que escribe el proceso, con el id de su oficina adelante. Esa salida no
// lleva contenido de notas, igual que la de `cogo serve` hoy.
type conPrefijo struct {
	mu      sync.Mutex
	prefijo string
	resto   []byte
}

func (c *conPrefijo) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resto = append(c.resto, b...)
	for {
		i := bytes.IndexByte(c.resto, '\n')
		if i < 0 {
			break
		}
		log.Print(c.prefijo + string(bytes.TrimRight(c.resto[:i], "\r")))
		c.resto = c.resto[i+1:]
	}
	if len(c.resto) > 64<<10 { // una línea sin fin: se corta para no crecer sin tope
		log.Print(c.prefijo + string(c.resto))
		c.resto = nil
	}
	return len(b), nil
}
