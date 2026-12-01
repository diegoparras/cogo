package main

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/oauth"
	"github.com/diegoparras/cogo/internal/tokens"
)

// El login estándar de MCP se enciende con COGO_PUBLIC_URL: la dirección por
// la que las apps de chat llegan a COGO (https://cogo.ejemplo.com). Sin ella,
// COGO sigue atendiendo con llaves emitidas a mano, como siempre.
//
// Pide que la autenticación esté encendida (COGO_MCP_TOKEN o una sesión
// federada): aprobar una conexión es de una persona, y sin auth no hay quién.

// configurarOAuth arma el servidor de autorización, o nil si está apagado.
func configurarOAuth(authn *auth.Auth, store *tokens.Store, herramientas bool) (*oauth.Server, error) {
	publica := strings.TrimRight(strings.TrimSpace(os.Getenv("COGO_PUBLIC_URL")), "/")
	if publica == "" {
		return nil, nil
	}
	if err := validarURLPublica(publica); err != nil {
		return nil, err
	}
	if !authn.Enabled() {
		return nil, fmt.Errorf("COGO_PUBLIC_URL enciende el login de las apps de chat, y aprobar una conexión es de una persona: hace falta COGO_MCP_TOKEN (o AUTH_MODE=federado)")
	}
	lector := lectorCIMDPruebas
	if lector == nil && esLoopbackURL(publica) {
		// Probando en la propia máquina (COGO en http://127.0.0.1), los clientes
		// de prueba también son locales: se aceptan. Con una dirección https
		// pública, nunca.
		lector = oauth.LectorCIMD(true)
	}
	s := oauth.New(oauth.Config{
		Issuer:        publica,
		Store:         store,
		Hoy:           func() string { return today().String() },
		EsPersona:     auth.EsAdmin,
		Perfiles:      []string{PerfilSimple, PerfilCompleto, PerfilTodo},
		PerfilPropone: PerfilSimple, // a un chat le alcanzan las cinco puertas
		LectorCIMD:    lector,
		Herramientas:  herramientas,
	})
	authn.SetDesafio(s.Desafio())
	authn.SetDesafioHerramientas(s.DesafioHerramientas())
	return s, nil
}

// lectorCIMDPruebas reemplaza al lector de documentos de clientes en las
// pruebas (que sirven el documento desde loopback). nil = el de producción.
var lectorCIMDPruebas func(string) (*oauth.Cliente, error)

// validarURLPublica: https, salvo para probar en la propia máquina.
func validarURLPublica(u string) error {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" || p.Path != "" && p.Path != "/" || p.RawQuery != "" || p.Fragment != "" {
		return fmt.Errorf("COGO_PUBLIC_URL tiene que ser una dirección base, como https://cogo.ejemplo.com")
	}
	if p.Scheme == "https" {
		return nil
	}
	if p.Scheme == "http" && esLoopbackURL(u) {
		return nil
	}
	return fmt.Errorf("COGO_PUBLIC_URL tiene que ser https: el login viaja por ahí")
}

// verificadorConAudiencia es el verificador de llaves del gate: una llave
// emitida a mano vale como siempre; una del login vale solo si se emitió para
// este /mcp (RFC 8707: COGO no acepta llaves de otra audiencia).
//
// Con las herramientas encendidas hay dos audiencias: una llave de login para
// la memoria no abre /herramientas/, y una para las herramientas solo abre eso.
func verificadorConAudiencia(store *tokens.Store, o *oauth.Server) func(secret, ruta string) (string, bool, string, bool) {
	return func(secret, ruta string) (string, bool, string, bool) {
		t, ok := store.Verify(secret, today().String())
		if !ok {
			return "", false, "", false
		}
		if t.Kind == tokens.KindOAuth {
			esperado := ""
			if o != nil {
				esperado = o.Resource()
				if strings.HasPrefix(ruta, "/herramientas/") {
					esperado = o.RecursoHerramientas()
				}
			}
			if esperado == "" || t.Resource != esperado {
				return "", false, "", false
			}
		}
		return t.Label, t.ReadOnly, t.Profile, true
	}
}

// montarOAuth registra el login en el mux, si está encendido.
func montarOAuth(mux *http.ServeMux, o *oauth.Server) {
	if o != nil {
		o.Mount(mux)
	}
}

func esLoopbackURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := p.Hostname()
	ip := net.ParseIP(h)
	return h == "localhost" || ip != nil && ip.IsLoopback()
}
