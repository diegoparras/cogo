package huella

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Cada es cada cuánto se vuelve a comprobar una prueba.
const Cada = 24 * time.Hour

const (
	aLaVez       = 4
	entrePedidos = 100 * time.Millisecond // hasta 10 por segundo
	topeCola     = 1000
	topeEspera   = 5 * time.Second
	topeCuerpo   = 4 << 10
)

// Las redes que no son de internet y que netip no reconoce como privadas: CGNAT, "esta red" y NAT64.
var redesCerradas = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("64:ff9b::/96"),
}

func esPublica(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() &&
		!slices.ContainsFunc(redesCerradas, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// soloPublicas mira la IP a la que se está por conectar, ya resuelto el nombre.
func soloPublicas(_, direccion string, _ syscall.RawConn) error {
	if local() {
		return nil
	}
	ap, err := netip.ParseAddrPort(direccion)
	if err != nil || !esPublica(ap.Addr()) {
		return errors.New("huella: esa red no se puede usar")
	}
	return nil
}

type pedido struct{ quien, ref string }

// Comprobador pregunta por las pruebas en segundo plano. Sólo tiene goroutines mientras hay cola.
type Comprobador struct {
	dir     string
	libro   *Libro
	cliente *http.Client

	mu      sync.Mutex
	cola    []pedido
	estan   map[pedido]bool // en cola o preguntándose
	activos int
	proximo time.Time // cuándo puede salir el próximo pedido
}

// NuevoComprobador anota en `libro` lo que contesten las memorias conectadas en `dir`.
func NuevoComprobador(dir string, libro *Libro) *Comprobador {
	return &Comprobador{
		dir:   dir,
		libro: libro,
		estan: map[pedido]bool{},
		cliente: &http.Client{
			Timeout: topeEspera,
			// Sin Proxy: por uno, la IP que se mira no sería la del destino.
			Transport: &http.Transport{
				DialContext:     (&net.Dialer{Control: soloPublicas}).DialContext,
				IdleConnTimeout: time.Minute,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Pedir encola sin esperar. Lo que no entra se vuelve a pedir en otra consulta.
func (c *Comprobador) Pedir(quien string, refs []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ref := range refs {
		p := pedido{quien, ref}
		if len(c.cola) >= topeCola || c.estan[p] || !reRef.MatchString(ref) {
			continue
		}
		c.estan[p] = true
		c.cola = append(c.cola, p)
	}
	for range min(len(c.cola), aLaVez-c.activos) {
		c.activos++
		go c.trabajar()
	}
}

func (c *Comprobador) trabajar() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.cola) > 0 {
		p := c.cola[0]
		c.cola = c.cola[1:]
		sale := time.Now()
		if c.proximo.After(sale) {
			sale = c.proximo
		}
		c.proximo = sale.Add(entrePedidos)
		c.mu.Unlock()
		time.Sleep(time.Until(sale))
		c.atender(p)
		c.mu.Lock()
		delete(c.estan, p)
	}
	c.activos--
}

func (c *Comprobador) atender(p pedido) {
	fuentes, err := Fuentes(c.dir)
	if err != nil {
		log.Printf("huella: %v", err)
		return
	}
	f, ok := fuentes[p.quien]
	if !ok {
		return
	}
	preguntada := c.libro.ahora()
	if r, err := c.comprobar(f, p.ref); err == nil {
		if err := c.libro.anotarPrueba(p.quien, p.ref, r, preguntada); err != nil {
			log.Printf("huella: no se pudo anotar una prueba: %v", err)
		}
	}
}

// Por qué no se pudo saber. Se le muestran a la persona, así que no nombran ni la dirección ni el token.
var (
	ErrSinFuente      = errors.New("esa llave no tiene una memoria conectada")
	ErrNoLlega        = errors.New("no se pudo llegar a la memoria: revisá la dirección")
	ErrTokenRechazado = errors.New("la memoria no aceptó el token")
	ErrRespuesta      = errors.New("la memoria contestó algo que no se entiende: revisá la dirección")
)

// Probar pregunta ahora por una referencia inventada, sólo para saber si la memoria de esa llave contesta.
func (c *Comprobador) Probar(quien string) error {
	fuentes, err := Fuentes(c.dir)
	if err != nil {
		return err
	}
	f, ok := fuentes[quien]
	if !ok {
		return ErrSinFuente
	}
	if _, err := c.comprobar(f, "prueba:conexion"); err != nil {
		return err
	}
	c.libro.mu.Lock()
	defer c.libro.mu.Unlock()
	return c.libro.contestoLocked(quien)
}

// comprobar pregunta por una referencia. Con error no se anota nada. Los errores de la red se cambian por los de
// arriba porque nombran la dirección.
func (c *Comprobador) comprobar(f Fuente, ref string) (Prueba, error) {
	if validarDireccion(f.Direccion) != nil {
		return Prueba{}, ErrNoLlega
	}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(f.Direccion, "/")+"/"+ref, nil)
	if err != nil {
		return Prueba{}, ErrNoLlega
	}
	req.Header.Set("Authorization", "Bearer "+f.Token)
	resp, err := c.cliente.Do(req)
	if err != nil {
		return Prueba{}, ErrNoLlega
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return Prueba{}, ErrTokenRechazado
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, topeCuerpo+1))
	if err != nil || resp.StatusCode != http.StatusOK || len(b) > topeCuerpo {
		return Prueba{}, ErrRespuesta
	}
	var r struct {
		Existe  *bool `json:"existe"`
		DeDiego *bool `json:"de_diego"`
	}
	if json.Unmarshal(b, &r) != nil || r.Existe == nil || r.DeDiego == nil {
		return Prueba{}, ErrRespuesta
	}
	return Prueba{Existe: *r.Existe, DeLaPersona: *r.DeDiego}, nil
}
