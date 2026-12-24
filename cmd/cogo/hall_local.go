//go:build hall_local

// Prueba local del hall: NO se compila en el binario de verdad. Pone una entrada de mentira (sin Lockatus) y carga
// unas oficinas y personas de ejemplo para poder ver la pantalla. Se usa con scripts/hall-local.sh.
package main

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/edificio"
)

const galleta = "cogo_local"

func init() {
	ganchoLocal = prepararLocal
	// Acá las memorias conectadas también son locales. No va en el entorno del contenedor: una oficina no lo hereda.
	os.Setenv("COGO_HUELLAS_LOCAL", "1")
}

func prepararLocal(ed *edificio.Edificio, enc *edificio.Encargado, rutas http.Handler) (http.Handler, func(*http.Request) (string, bool)) {
	sembrar(ed, enc)
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if c := edificio.Normalizar(r.URL.Query().Get("correo")); c != "" && ed.EsPersona(c) {
			http.SetCookie(w, &http.Cookie{Name: galleta, Value: c, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
			destino, ok := auth.RutaDeVuelta(r.URL.Query().Get("volver"))
			if !ok {
				destino = "/edificio/"
			}
			http.Redirect(w, r, destino, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>Entrada de prueba</title><h1>Entrada de prueba (sin Lockatus)</h1><ul>`)
		for _, p := range ed.Personas() {
			fmt.Fprintf(w, `<li><a href="/auth/login?correo=%s&volver=%s">%s</a></li>`, url.QueryEscape(p.Correo), url.QueryEscape(r.URL.Query().Get("volver")), html.EscapeString(p.Nombre+" ("+p.Correo+")"))
		}
		fmt.Fprint(w, `</ul>`)
	})
	mux.HandleFunc("/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: galleta, Value: "", Path: "/", MaxAge: -1})
		http.Redirect(w, r, "/auth/login", http.StatusFound)
	})
	mux.Handle("/", rutas)
	persona := func(r *http.Request) (string, bool) {
		c, err := r.Cookie(galleta)
		if err != nil || !ed.EsPersona(edificio.Normalizar(c.Value)) {
			return "", false
		}
		return edificio.Normalizar(c.Value), true
	}
	return mux, persona
}

// sembrar carga el ejemplo sólo si el edificio está vacío: Diego (administra), Ana y Bruno; la oficina compartida
// «Casa» (Diego titular, Ana miembro, Bruno invitado, una llave), «Taller» de Ana (invita a Diego) con un vínculo
// que Diego tiene que aceptar, y la oficina personal de Bruno rota, para ver el estado «con problemas».
func sembrar(ed *edificio.Edificio, enc *edificio.Encargado) {
	if len(ed.Oficinas()) > 0 {
		return
	}
	const diego, ana, bruno = "diego@example.com", "ana@example.com", "bruno@example.com"
	falla := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, "hall-local: no se pudo cargar el ejemplo:", err)
			os.Exit(1)
		}
	}
	for _, p := range [][2]string{{diego, "Diego"}, {ana, "Ana"}, {bruno, "Bruno"}} {
		_, err := ed.AgregarPersona(diego, p[0], p[1])
		falla(err)
	}
	casa, err := ed.AbrirCompartida(diego, "Casa")
	falla(err)
	falla(ed.Invitar(diego, casa.ID, ana))
	falla(ed.ResponderInvitacion(ana, casa.ID, true))
	falla(ed.Invitar(diego, casa.ID, bruno))
	// Agentes de ejemplo para ver las tarjetas: dos activos (uno escribiendo, uno leyendo), uno de afuera, uno sin
	// uso, uno con un nombre que parece HTML (tiene que verse como texto) y unos cuantos más para que haya segunda página.
	nuevaLlave := func(nombre string, op edificio.OpcionesLlave) edificio.Llave {
		_, l, err := ed.CrearLlave(diego, casa.ID, nombre, op)
		falla(err)
		return l
	}
	cc := nuevaLlave("claude-code", edificio.OpcionesLlave{Vence: time.Now().AddDate(0, 3, 0).Format("2006-01-02"), Rol: edificio.RolExperto})
	sec := nuevaLlave("secretaria", edificio.OpcionesLlave{Rol: edificio.RolSecretaria})
	cx := nuevaLlave("escritorio", edificio.OpcionesLlave{Rol: edificio.RolExperto, Afuera: true, SoloLectura: true})
	nuevaLlave("sincronizador", edificio.OpcionesLlave{Afuera: true, SoloLectura: true})
	nuevaLlave("<b>x</b>", edificio.OpcionesLlave{Afuera: true})
	for i := 1; i <= 8; i++ {
		nuevaLlave(fmt.Sprintf("agente-%02d", i), edificio.OpcionesLlave{Afuera: true})
	}
	ed.AnotarUso(cc.ID, "claude-code/2.1.0", "capture")
	ed.AnotarUso(sec.ID, "SecretarIA/1.4", "recall")
	ed.AnotarUso(cx.ID, "codex-cli", "recall")
	taller, err := ed.AbrirCompartida(ana, "Taller")
	falla(err)
	falla(ed.Invitar(ana, taller.ID, diego))
	_, err = ed.ProponerVinculo(ana, taller.ID, casa.ID)
	falla(err)

	// La oficina de Bruno, rota: en lugar de su carpeta hay un archivo, así que no arranca y la portería la marca.
	var suya string
	for _, p := range ed.Personas() {
		if p.Correo == bruno {
			suya = p.Oficina
		}
	}
	if o, ok := ed.Oficina(suya); ok {
		_ = os.RemoveAll(o.Carpeta)
		_ = os.WriteFile(o.Carpeta, []byte("no soy una carpeta"), 0o644)
		go func() {
			for i := 0; i < 6; i++ {
				ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
				_, _, soltar, err := enc.Usar(ctx, o)
				cancelar()
				if err == nil {
					soltar()
				}
				time.Sleep(1500 * time.Millisecond)
			}
		}()
	}
}
