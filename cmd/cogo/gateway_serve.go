package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/gateway"
	"github.com/diegoparras/cogo/internal/jev"
	"github.com/diegoparras/cogo/internal/llm"
)

// La puerta de los modelos (Fase 2) se enciende con la llave de algún
// proveedor: COGO_GW_ANTHROPIC_KEY, COGO_GW_OPENAI_KEY, COGO_GW_XAI_KEY,
// COGO_GW_OPENROUTER_KEY, o COGO_GW_OLLAMA_URL. Las llaves viven solo en el
// servidor: las herramientas usan su token de COGO.
//
// La puerta gasta tus llaves, así que nunca queda abierta: sin auth, solo en
// loopback, aunque COGO_ALLOW_INSECURE diga otra cosa.

func configurarPuerta(dir, addr string, authn *auth.Auth) (*gateway.Gateway, *gateway.Almacen, error) {
	ups, err := gateway.DesdeEntorno(os.Getenv)
	if err != nil || len(ups) == 0 {
		return nil, nil, err
	}
	if !authn.Enabled() && !isLoopback(addr) {
		return nil, nil, fmt.Errorf("la puerta de los modelos gasta tus llaves de proveedor: fuera de loopback necesita COGO_MCP_TOKEN (o AUTH_MODE=federado)")
	}
	alm := gateway.AbrirAlmacen(dir)
	g := gateway.New(ups, alm.Anotar, auth.Caller)
	g.UsarMejoras(mejorasDeLaPuerta(dir, jev.FromEnv(), guardProvider(dir)))
	return g, alm, nil
}

// mejorasDeLaPuerta lee los modos del modo deidad en cada pedido (puerta.*).
func mejorasDeLaPuerta(dir string, cj *jev.Cliente, modelo llm.Provider) *gateway.Mejoras {
	jj := juezJev{cj}
	jm := gateway.JuezModelo{}
	if modelo != nil && modelo.Available() {
		jm.Completar = modelo.Complete
	}
	return &gateway.Mejoras{
		Modo: func(m string) gateway.Modo {
			return gateway.Modo(pars.Texto("puerta." + m))
		},
		Ruteo:     gateway.LeerRuteo(dir),
		Confianza: func() float64 { return float64(pars.Entero("puerta.ruteo_confianza")) / 100 },
		Juez: func() gateway.Juez {
			eleccion := pars.Texto("puerta.juez")
			if (eleccion == "auto" || eleccion == "jev") && cj.Disponible() {
				return jj
			}
			if (eleccion == "auto" || eleccion == "modelo") && jm.Completar != nil {
				return jm
			}
			return nil
		},
	}
}

// juezJev pregunta con un choice, con abstención. Usa el cliente directo y no
// el caché de juicios: los pedidos de la puerta no se guardan en disco.
type juezJev struct{ c *jev.Cliente }

func (j juezJev) EsSimple(ctx context.Context, texto string) (bool, float64, bool) {
	if texto == "" {
		return false, 0, false
	}
	res, _, err := j.c.Preguntar(ctx, map[string]any{"request": texto}, map[string]jev.Pregunta{
		"q": {Type: "choice", Instructions: map[string]any{"question": gateway.PreguntaRuteo}, Criteria: gateway.CriteriosRuteo},
	})
	if err != nil {
		return false, 0, false
	}
	r, ok := res["q"]
	if !ok || r.Type != "choice" || (r.Choice != "simple" && r.Choice != "complex") {
		return false, 0, false
	}
	conf := r.Confidence
	if p, ok := r.Probabilities[r.Choice]; ok {
		conf = p
	}
	return r.Choice == "simple", conf, true
}

// resumenDeGasto es lo que el visor muestra: lo gastado en los últimos días,
// con los precios de .cogo/precios.json.
func resumenDeGasto(dir string, alm *gateway.Almacen) func(dias int) any {
	return func(dias int) any {
		desde := time.Now().UTC().AddDate(0, 0, -dias)
		return gateway.Resumir(alm.Leer(desde), gateway.LeerPrecios(dir), desde)
	}
}
