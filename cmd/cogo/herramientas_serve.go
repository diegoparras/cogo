package main

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
)

// La puerta a las herramientas para las apps de chat.
//
// Una app como ChatGPT web entra con login (OAuth) y necesita una sola
// dirección pública que le diga dónde loguearse. Esa dirección es COGO:
// https://tu-dominio/herramientas/mcp. COGO verifica la llave (que tiene que ser
// para las herramientas, no para la memoria) y le pasa el pedido a agentgateway,
// que queda adentro de tu red. agentgateway, a su vez, le vuelve a preguntar a
// COGO por cada llamada (internal/portero): la llave se verifica en los dos
// lados.
//
// Se enciende con COGO_HERRAMIENTAS_URL: cómo llega COGO a agentgateway (por
// ejemplo http://127.0.0.1:3000, o http://agentgateway:3000 en Docker).

func direccionHerramientas() (*url.URL, error) {
	v := strings.TrimSpace(os.Getenv("COGO_HERRAMIENTAS_URL"))
	if v == "" {
		return nil, nil
	}
	u, err := url.Parse(strings.TrimRight(v, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, fmt.Errorf("COGO_HERRAMIENTAS_URL tiene que ser la dirección de agentgateway, como http://127.0.0.1:3000")
	}
	if strings.TrimSpace(os.Getenv("COGO_PORTERO_ADDR")) == "" {
		return nil, fmt.Errorf("COGO_HERRAMIENTAS_URL abre la puerta a las herramientas, y sin el portero (COGO_PORTERO_ADDR) nadie las cuidaría")
	}
	return u, nil
}

// puertaHerramientas reenvía /herramientas/<resto> a <agentgateway>/<resto>,
// con streaming (las respuestas MCP pueden llegar de a poco).
func puertaHerramientas(destino *url.URL) http.Handler {
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			resto := strings.TrimPrefix(pr.In.URL.Path, "/herramientas")
			pr.SetURL(destino)
			pr.Out.URL.Path = strings.TrimRight(destino.Path, "/") + resto
			pr.Out.URL.RawPath = ""
			pr.Out.Host = destino.Host
			// La cookie del visor no tiene nada que hacer en agentgateway. El
			// Authorization sí va: agentgateway se lo reenvía a COGO, que lo
			// vuelve a verificar en cada llamada.
			pr.Out.Header.Del("Cookie")
			pr.SetXForwarded()
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "COGO: no se pudo llegar al portero de herramientas", http.StatusBadGateway)
		},
	}
	return p
}
