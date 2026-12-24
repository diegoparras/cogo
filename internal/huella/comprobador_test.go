package huella

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// terminar espera a que no quede nada por comprobar.
func terminar(t *testing.T, c *Comprobador) {
	t.Helper()
	for range 2000 {
		c.mu.Lock()
		quietos := c.activos == 0 && len(c.cola) == 0
		c.mu.Unlock()
		if quietos {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("el comprobador no terminó")
}

// cliente levanta una memoria de mentira y deja la llave "a" apuntando a ella, con una huella que la cita.
func cliente(t *testing.T, responde http.HandlerFunc) (*Comprobador, *Libro) {
	t.Helper()
	t.Setenv("COGO_HUELLAS_LOCAL", "1")
	s := httptest.NewServer(responde)
	t.Cleanup(s.Close)
	l, _, dir := libroDePrueba(t)
	if err := PonerFuente(dir, "a", Fuente{Direccion: s.URL + "/h/", Token: "tk-de-prueba"}); err != nil {
		t.Fatal(err)
	}
	h := nacer("nota:1")
	h.Prueba = "secretaria://evidencia/correo:1"
	anotar(t, l, "a", h)
	return NuevoComprobador(dir, l), l
}

func contesta(cuerpo string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, cuerpo) }
}

const siEsDeLaPersona = `{"existe":true,"de_diego":true,"limpio":true,"fecha":"2026-05-30","tipo":"correo"}`

func TestComprueba(t *testing.T) {
	casos := []struct{ nombre, cuerpo, razon string }{
		{"comprobada", siEsDeLaPersona, "comprobada"},
		{"no existe", `{"existe":false,"de_diego":false,"limpio":false,"fecha":"","tipo":""}`, "prueba_rota"},
		{"no es de la persona", `{"existe":true,"de_diego":false,"limpio":true,"fecha":"2026-05-30","tipo":"correo"}`, "prueba_ajena"},
	}
	for _, caso := range casos {
		var pedido atomic.Value
		c, l := cliente(t, func(w http.ResponseWriter, r *http.Request) {
			pedido.Store(r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization"))
			fmt.Fprint(w, caso.cuerpo)
		})
		c.Pedir("a", []string{"correo:1"})
		terminar(t, c)
		if got := pedido.Load(); got != "GET /h/correo:1 Bearer tk-de-prueba" {
			t.Errorf("%s: pidió %v", caso.nombre, got)
		}
		if e := uno(t, l, "a", "nota:1", opciones); e.Razon != caso.razon {
			t.Errorf("%s: quedó %s", caso.nombre, e.Razon)
		}
	}
}

func TestNoSePudoComprobar(t *testing.T) {
	var otra atomic.Int32
	casos := map[string]http.HandlerFunc{
		"401":        func(w http.ResponseWriter, _ *http.Request) { http.Error(w, siEsDeLaPersona, 401) },
		"404":        func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"500":        func(w http.ResponseWriter, _ *http.Request) { http.Error(w, siEsDeLaPersona, 500) },
		"enorme":     contesta(`{"existe":false,"de_diego":false,"tipo":"` + strings.Repeat("a", 5000) + `"}`),
		"no es JSON": contesta(`<html>`),
		"le falta":   contesta(`{"existe":false}`),
		"otro tipo":  contesta(`{"existe":"no","de_diego":false}`),
		"null":       contesta(`{"existe":null,"de_diego":false}`),
		"con cola":   contesta(siEsDeLaPersona + `{}`),
		"redirige": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/otro" {
				http.Redirect(w, r, "/otro", http.StatusFound)
				return
			}
			otra.Add(1)
			fmt.Fprint(w, siEsDeLaPersona)
		},
		"demora": func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		},
	}
	for nombre, responde := range casos {
		c, l := cliente(t, responde)
		if nombre == "demora" {
			c.cliente.Timeout = 100 * time.Millisecond
		}
		c.Pedir("a", []string{"correo:1"})
		terminar(t, c)
		if got := l.Pendientes("a", []string{"nota:1"}, dia); len(got) != 1 {
			t.Errorf("%s: se anotó algo", nombre)
		}
		if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "sin_chequear" {
			t.Errorf("%s: quedó %s", nombre, e.Razon)
		}
	}
	if otra.Load() != 0 {
		t.Error("siguió la redirección")
	}
}

func TestUnaCaidaNoCambiaLoComprobado(t *testing.T) {
	var caido atomic.Bool
	c, l := cliente(t, func(w http.ResponseWriter, _ *http.Request) {
		if caido.Load() {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, siEsDeLaPersona)
	})
	c.Pedir("a", []string{"correo:1"})
	terminar(t, c)
	caido.Store(true)
	c.Pedir("a", []string{"correo:1"})
	terminar(t, c)
	if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "comprobada" {
		t.Fatalf("quedó %s", e.Razon)
	}
}

func TestNoConectaAPrivadas(t *testing.T) {
	var llegaron atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { llegaron.Add(1) }))
	defer s.Close()
	c := NuevoComprobador(t.TempDir(), nil)
	// Con el certificado del servidor de prueba, lo único que frena es la IP.
	c.cliente.Transport.(*http.Transport).TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig
	f := Fuente{Direccion: s.URL, Token: "tk"}
	if _, err := c.comprobar(f, "correo:1"); err == nil || llegaron.Load() != 0 {
		t.Fatal("se conectó a loopback")
	}
	t.Setenv("COGO_HUELLAS_LOCAL", "1")
	c.comprobar(f, "correo:1")
	if llegaron.Load() != 1 {
		t.Fatal("la prueba no probaba nada: tampoco llega abierto")
	}

	for ip, publica := range map[string]bool{
		"127.0.0.1": false, "::1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "fe80::1%eth0": false, "fd00::1": false, "100.64.0.1": false, "100.127.255.255": false,
		"0.0.0.0": false, "0.1.2.3": false, "::": false, "224.0.0.1": false, "255.255.255.255": false,
		"::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "64:ff9b::a00:1": false,
		"93.184.216.34": true, "100.128.0.1": true, "2606:4700::1111": true,
	} {
		if got := esPublica(netip.MustParseAddr(ip)); got != publica {
			t.Errorf("%s: pública %v", ip, got)
		}
	}
}

func TestElTokenNoSaleEnElLog(t *testing.T) {
	var salida bytes.Buffer
	var mu sync.Mutex
	log.SetOutput(escritor(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return salida.Write(p)
	}))
	defer log.SetOutput(os.Stderr)
	c, _ := cliente(t, contesta(`<html>`))
	c.Pedir("a", []string{"correo:1"})
	terminar(t, c)
	if s := salida.String(); strings.Contains(s, "tk-de-prueba") || strings.Contains(s, "127.0.0.1") {
		t.Fatalf("salió en el log: %s", s)
	}
}

type escritor func([]byte) (int, error)

func (e escritor) Write(p []byte) (int, error) { return e(p) }

func TestColaAcotada(t *testing.T) {
	c := NuevoComprobador(t.TempDir(), nil)
	c.activos = aLaVez // como si todos estuvieran ocupados
	refs := make([]string, 1500)
	for i := range refs {
		refs[i] = fmt.Sprintf("correo:%d", i)
	}
	ini := time.Now()
	c.Pedir("a", refs)
	c.Pedir("a", refs)
	if len(c.cola) != topeCola || time.Since(ini) > time.Second {
		t.Fatalf("en cola %d", len(c.cola))
	}
}

func TestRitmo(t *testing.T) {
	var mu sync.Mutex
	var horas []time.Time
	c, _ := cliente(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		horas = append(horas, time.Now())
		mu.Unlock()
		fmt.Fprint(w, siEsDeLaPersona)
	})
	ini := time.Now()
	c.Pedir("a", []string{"correo:1", "correo:2", "correo:3", "correo:4", "correo:5", "correo:1"})
	terminar(t, c)
	// Cinco sin repetir, a una cada 100 ms como mucho: la última no sale antes de los 400.
	if len(horas) != 5 || time.Since(ini) < 400*time.Millisecond {
		t.Fatalf("%d pedidos en %v", len(horas), time.Since(ini))
	}
}

func TestSinFuenteNoPide(t *testing.T) {
	c, l := cliente(t, contesta(siEsDeLaPersona))
	c.Pedir("b", []string{"correo:1"})
	terminar(t, c)
	if got := l.uso.Pruebas["b"]; len(got) != 0 {
		t.Fatalf("anotó %v", got)
	}
}

// La respuesta vale desde que se preguntó: si la huella cambió mientras tanto, nace vieja.
func TestCambioMientrasPregunta(t *testing.T) {
	var libro atomic.Pointer[Libro]
	var r *reloj
	c, l := cliente(t, func(w http.ResponseWriter, _ *http.Request) {
		r.pasar(time.Second)
		h := nacer("nota:1")
		h.Accion, h.Prueba = "confirmar", "secretaria://evidencia/correo:1"
		if _, _, err := libro.Load().Anotar("a", []Huella{h}); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"existe":false,"de_diego":false}`)
	})
	r = nuevoReloj()
	l.ahora = r.ahora
	libro.Store(l)
	c.Pedir("a", []string{"correo:1"})
	terminar(t, c)
	if e := uno(t, l, "a", "nota:1", opciones); e.Razon != "sin_chequear" {
		t.Fatalf("quedó %s", e.Razon)
	}
}

func TestProbar(t *testing.T) {
	casos := []struct {
		nombre string
		status int
		cuerpo string
		quiero error
	}{
		{"anda", 200, siEsDeLaPersona, nil},
		{"anda aunque no exista", 200, `{"existe":false,"de_diego":false}`, nil},
		{"token", 401, ``, ErrTokenRechazado},
		{"token sin permiso", 403, ``, ErrTokenRechazado},
		{"otra cosa", 200, `<html>`, ErrRespuesta},
		{"caída", 503, ``, ErrRespuesta},
	}
	for _, caso := range casos {
		c, l := cliente(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(caso.status)
			fmt.Fprint(w, caso.cuerpo)
		})
		if err := c.Probar("a"); err != caso.quiero {
			t.Errorf("%s: %v", caso.nombre, err)
		}
		if contesto := !l.UltimaRespuesta("a").IsZero(); contesto != (caso.quiero == nil) {
			t.Errorf("%s: contestó %v", caso.nombre, contesto)
		}
		if got := l.Pendientes("a", []string{"nota:1"}, dia); len(got) != 1 {
			t.Errorf("%s: probar no comprueba nada", caso.nombre)
		}
		if err := c.Probar("otra"); err != ErrSinFuente {
			t.Errorf("sin conectar: %v", err)
		}
	}
	c, _ := cliente(t, contesta(siEsDeLaPersona))
	t.Setenv("COGO_HUELLAS_LOCAL", "") // ya guardada como http local, ahora no se puede llegar
	if err := c.Probar("a"); err != ErrNoLlega {
		t.Errorf("sin llegar: %v", err)
	}
}

func TestUltimaRespuesta(t *testing.T) {
	l, r, dir := libroDePrueba(t)
	if !l.UltimaRespuesta("a").IsZero() {
		t.Fatal("nunca contestó")
	}
	if err := l.AnotarPrueba("a", "correo:1", Prueba{}); err != nil {
		t.Fatal(err)
	}
	if got := Abrir(dir, r.ahora).UltimaRespuesta("a"); !got.Equal(r.ahora()) {
		t.Fatalf("quedó %v", got)
	}
}
