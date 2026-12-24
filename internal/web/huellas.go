package web

import (
	"errors"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/afuera"
	"github.com/diegoparras/cogo/internal/huella"
)

// Las memorias conectadas, para las titulares (cmd/cogo las cuenta como administración): cuántas huellas dejó cada
// llave y a quién se le preguntan sus pruebas. Ni el token ni la dirección salen nunca.

type memoriaVista struct {
	Llave  string `json:"llave"`
	Nombre string `json:"nombre"`
	huella.Cuenta
	Conectada bool   `json:"conectada"`
	Ultima    string `json:"ultima,omitempty"` // cuándo contestó bien por última vez, RFC3339
}

type memoriaIn struct {
	Llave     string `json:"llave"`
	Direccion string `json:"direccion"`
	Token     string `json:"token"`
}

// llaveDeMemoria acepta el nombre como se ve en el hall: "secretaria" es la llave "token:secretaria".
func llaveDeMemoria(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "root" || strings.HasPrefix(s, "token:") || strings.HasPrefix(s, "user:") {
		return s
	}
	return "token:" + s
}

func (s *Server) handleHuellas(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		errorEncargos(w, http.StatusMethodNotAllowed, "Ese pedido no se admite acá.")
		return
	}
	fuentes, err := huella.Fuentes(s.dir)
	if err != nil {
		errorEncargos(w, http.StatusInternalServerError, "No se pudo leer qué memorias están conectadas.")
		return
	}
	l := huella.Compartido(s.dir)
	deAfuera := afuera.Emisores(s.dir)
	cuentas := l.Resumen(func(llave string) bool { return deAfuera[llave] })
	llaves := []string{}
	for llave := range cuentas {
		llaves = append(llaves, llave)
	}
	for llave := range fuentes {
		if _, ok := cuentas[llave]; !ok {
			llaves = append(llaves, llave)
		}
	}
	slices.Sort(llaves)
	out := []memoriaVista{}
	for _, llave := range llaves {
		_, conectada := fuentes[llave]
		v := memoriaVista{Llave: llave, Nombre: strings.TrimPrefix(llave, "token:"), Cuenta: cuentas[llave], Conectada: conectada}
		if t := l.UltimaRespuesta(llave); conectada && !t.IsZero() {
			v.Ultima = t.UTC().Format(time.RFC3339)
		}
		out = append(out, v)
	}
	writeJSON(w, map[string]any{"memorias": out})
}

// pedidoDeMemoria corre las defensas de lo que cambia algo y lee el cuerpo. El mismo origen lo chequea la portería;
// exigir JSON frena además un formulario de otro sitio.
func pedidoDeMemoria(w http.ResponseWriter, r *http.Request, metodos ...string) (memoriaIn, bool) {
	var in memoriaIn
	if !slices.Contains(metodos, r.Method) {
		w.Header().Set("Allow", strings.Join(metodos, ", "))
		errorEncargos(w, http.StatusMethodNotAllowed, "Ese pedido no se admite acá.")
		return in, false
	}
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		errorEncargos(w, http.StatusUnsupportedMediaType, "El pedido tiene que ser JSON.")
		return in, false
	}
	if !leerEncargos(w, r, &in) {
		return in, false
	}
	if in.Llave = llaveDeMemoria(in.Llave); in.Llave == "" {
		errorEncargos(w, http.StatusBadRequest, "Falta el nombre de la llave.")
		return in, false
	}
	return in, true
}

func (s *Server) handleFuenteDeMemoria(w http.ResponseWriter, r *http.Request) {
	in, ok := pedidoDeMemoria(w, r, http.MethodPut, http.MethodDelete)
	if !ok {
		return
	}
	var err error
	if r.Method == http.MethodPut {
		err = huella.PonerFuente(s.dir, in.Llave, huella.Fuente{Direccion: strings.TrimSpace(in.Direccion), Token: strings.TrimSpace(in.Token)})
	} else {
		err = huella.SacarFuente(s.dir, in.Llave)
	}
	switch {
	case errors.Is(err, huella.ErrDireccion), errors.Is(err, huella.ErrToken):
		errorEncargos(w, http.StatusBadRequest, "No se guardó: "+err.Error()+".")
	case err != nil:
		errorEncargos(w, http.StatusInternalServerError, "No se pudo guardar. Probá de nuevo.")
	default:
		writeJSON(w, map[string]any{"ok": true})
	}
}

func (s *Server) handleProbarMemoria(w http.ResponseWriter, r *http.Request) {
	in, ok := pedidoDeMemoria(w, r, http.MethodPost)
	if !ok {
		return
	}
	// Los errores de Probar están escritos para la persona y no nombran la dirección ni el token.
	if err := huella.NuevoComprobador(s.dir, huella.Compartido(s.dir)).Probar(in.Llave); err != nil {
		errorEncargos(w, http.StatusBadRequest, "No anduvo: "+err.Error()+".")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
