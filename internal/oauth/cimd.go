package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Cliente es lo que COGO sabe de una aplicación por su documento CIMD (Client
// ID Metadata Document): la URL que es su client_id describe quién es y a qué
// direcciones se puede volver.
type Cliente struct {
	ID        string   `json:"client_id"`
	Nombre    string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	AuthToken string   `json:"token_endpoint_auth_method"`
}

// PermiteRedirect: la dirección tiene que estar EXACTA en el documento, y ser
// https o de loopback (la especificación no permite otra cosa).
func (c *Cliente) PermiteRedirect(u string) bool {
	if !redirectAceptable(u) {
		return false
	}
	for _, r := range c.Redirects {
		if r == u {
			return true
		}
	}
	return false
}

func redirectAceptable(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Fragment != "" || p.Host == "" {
		return false
	}
	if p.Scheme == "https" {
		return true
	}
	h := p.Hostname()
	return p.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "::1")
}

const (
	cimdMaxBytes = 64 << 10
	cimdTimeout  = 5 * time.Second
	cimdCache    = 10 * time.Minute
)

// LectorCIMD devuelve el lector de documentos de clientes. Con permitirLocal en
// false (producción) solo baja https y nunca de una IP privada, de loopback o
// de enlace local: un client_id es una URL que elige quien se conecta, y sin
// esto COGO se volvería una puerta para tocar la red interna (SSRF). No sigue
// redirecciones, corta a 64 KB y a los 5 segundos, y recuerda lo leído diez
// minutos.
func LectorCIMD(permitirLocal bool) func(string) (*Cliente, error) {
	dialer := &net.Dialer{Timeout: cimdTimeout}
	transporte := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !permitirLocal {
				host, _, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, err
				}
				for _, ip := range ips {
					if ipInterna(ip.IP) {
						return nil, fmt.Errorf("el documento del cliente apunta a una dirección interna")
					}
				}
			}
			return dialer.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout: cimdTimeout,
	}
	hc := &http.Client{
		Timeout:       cimdTimeout,
		Transport:     transporte,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var mu sync.Mutex
	cache := map[string]struct {
		c     *Cliente
		vence time.Time
	}{}
	return func(clientID string) (*Cliente, error) {
		if err := validarClientID(clientID, permitirLocal); err != nil {
			return nil, err
		}
		mu.Lock()
		if e, ok := cache[clientID]; ok && time.Now().Before(e.vence) {
			mu.Unlock()
			return e.c, nil
		}
		mu.Unlock()
		resp, err := hc.Get(clientID)
		if err != nil {
			return nil, fmt.Errorf("no pude leer el documento de la aplicación: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("el documento de la aplicación respondió %s", resp.Status)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, cimdMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(b) > cimdMaxBytes {
			return nil, errors.New("el documento de la aplicación es demasiado grande")
		}
		var c Cliente
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, errors.New("el documento de la aplicación no es JSON válido")
		}
		if c.ID != clientID {
			return nil, errors.New("el documento dice ser de otra aplicación (client_id distinto)")
		}
		if strings.TrimSpace(c.Nombre) == "" || len(c.Redirects) == 0 {
			return nil, errors.New("al documento le faltan client_name o redirect_uris")
		}
		if c.AuthToken != "" && c.AuthToken != "none" {
			return nil, errors.New("COGO solo atiende clientes públicos (token_endpoint_auth_method none)")
		}
		mu.Lock()
		cache[clientID] = struct {
			c     *Cliente
			vence time.Time
		}{&c, time.Now().Add(cimdCache)}
		mu.Unlock()
		return &c, nil
	}
}

// validarClientID: una URL https con ruta (la especificación lo exige). En
// pruebas, permitirLocal acepta http de loopback.
func validarClientID(id string, permitirLocal bool) error {
	p, err := url.Parse(id)
	if err != nil || p.Host == "" || p.Fragment != "" || p.User != nil {
		return errors.New("client_id no es una URL válida")
	}
	if p.Path == "" || p.Path == "/" {
		return errors.New("client_id tiene que tener una ruta (p. ej. https://app.ejemplo/cliente.json)")
	}
	if p.Scheme == "https" {
		return nil
	}
	if permitirLocal && p.Scheme == "http" {
		return nil
	}
	return errors.New("client_id tiene que ser https")
}

func ipInterna(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()
}
