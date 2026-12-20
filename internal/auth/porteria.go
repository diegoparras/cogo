package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
)

// Los encabezados con los que la portería del edificio le pasa a una oficina
// quién llama. La oficina sólo los cree si vienen con HdrSecreto correcto.
const (
	HdrSecreto     = "X-Cogo-Secreto"
	HdrQuien       = "X-Cogo-Quien"
	HdrSoloLectura = "X-Cogo-Solo-Lectura"
	HdrTitular     = "X-Cogo-Titular"
	HdrBase        = "X-Cogo-Base"
	HdrRol         = "X-Cogo-Rol"
	HdrAfuera      = "X-Cogo-Afuera"
)

const (
	titularKey ctxKey = iota + 100
	porteriaKey
	rolKey
	afueraKey
)

// DetrasDePorteria arma la autenticación de una oficina que corre como proceso
// detrás de la portería: ella ya autenticó, la oficina sólo comprueba que el
// pedido venga de ella (el secreto) y toma de los encabezados quién llama.
func DetrasDePorteria(secreto string) *Auth {
	return &Auth{enabled: true, porteria: true, secretoPorteria: secreto}
}

// ConPorteria estampa en el contexto lo mismo que estampa el Gate de la
// portería. Está exportado para las pruebas.
func ConPorteria(ctx context.Context, caller string, readOnly, titular bool, rol string, afuera bool) context.Context {
	ctx = ConIdentidad(ctx, caller, readOnly)
	ctx = context.WithValue(ctx, titularKey, titular)
	ctx = context.WithValue(ctx, rolKey, rol)
	ctx = context.WithValue(ctx, afueraKey, afuera)
	return context.WithValue(ctx, porteriaKey, true)
}

// DetrasDePorteriaReq dice si el pedido llegó por la portería.
func DetrasDePorteriaReq(r *http.Request) bool {
	v, _ := r.Context().Value(porteriaKey).(bool)
	return v
}

// RolCtx es el rol de la llave que llama ("secretaria", "experto" o ""), tal como lo pasó la portería.
func RolCtx(ctx context.Context) string {
	v, _ := ctx.Value(rolKey).(string)
	return v
}

// AfueraCtx dice si la llave que llama es de afuera, tal como lo pasó la portería.
func AfueraCtx(ctx context.Context) bool {
	v, _ := ctx.Value(afueraKey).(bool)
	return v
}

// TitularCtx dice si quien llama es titular de la oficina, tal como lo pasó la portería.
func TitularCtx(ctx context.Context) bool {
	v, _ := ctx.Value(titularKey).(bool)
	return v
}

// SoloLecturaCtx dice si la llave que llama es de sólo lectura.
func SoloLecturaCtx(ctx context.Context) bool {
	v, _ := ctx.Value(readOnlyKey).(bool)
	return v
}

func titularReq(r *http.Request) bool {
	v, _ := r.Context().Value(titularKey).(bool)
	return v
}

// gatePorteria exige el secreto en todo camino menos /healthz y estampa el
// que llama. Sin el secreto correcto no pasa nada, ni siquiera los estáticos.
func (a *Auth) gatePorteria(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(HdrSecreto)), []byte(a.secretoPorteria)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx := ConPorteria(r.Context(), r.Header.Get(HdrQuien),
			r.Header.Get(HdrSoloLectura) == "1", r.Header.Get(HdrTitular) == "1",
			r.Header.Get(HdrRol), r.Header.Get(HdrAfuera) == "1")
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *Auth) handleMePorteria(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"enabled": true, "authenticated": true, "mode": "porteria",
		"caller": Caller(r), "titular": titularReq(r),
	})
}
