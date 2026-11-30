package main

import (
	"fmt"
	"os"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/gateway"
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
	return gateway.New(ups, alm.Anotar, auth.Caller), alm, nil
}

// resumenDeGasto es lo que el visor muestra: lo gastado en los últimos días,
// con los precios de .cogo/precios.json.
func resumenDeGasto(dir string, alm *gateway.Almacen) func(dias int) any {
	return func(dias int) any {
		desde := time.Now().UTC().AddDate(0, 0, -dias)
		return gateway.Resumir(alm.Leer(desde), gateway.LeerPrecios(dir), desde)
	}
}
