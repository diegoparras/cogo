package edificio

import "strings"

// permitidas son las únicas variables que recibe el proceso de una oficina común (diseño 7.7): lista de lo
// permitido, no de lo prohibido, para que una oficina no gaste las claves de otra.
var permitidas = map[string]bool{
	"PATH": true, "HOME": true, "TZ": true, "COGO_AUDIT_MAX": true, "COGO_MOTOR": true,
}

// vedadasAlHeredar son las del login y del edificio: ni siquiera la oficina que hereda el entorno las recibe.
// COGO_MODO es del edificio: si la oficina la heredara, su `cogo serve` arrancaría otro edificio.
var vedadasAlHeredar = map[string]bool{
	"COGO_MCP_TOKEN": true, "AUTH_MODE": true, "SECRET_KEY": true, "COOKIE_SECURE": true,
	"COGO_TRUSTED_PROXIES": true, "COGO_ALLOW_INSECURE": true, "COGO_ADMINS": true,
	"COGO_PORTERIA_SECRETO": true, "COGO_MODO": true,
}

func vedadaAlHeredar(clave string) bool {
	return vedadasAlHeredar[clave] || strings.HasPrefix(clave, "LOCKATUS_") || strings.HasPrefix(clave, "COGO_EDIFICIO_")
}

// Ambiente arma el entorno del proceso de una oficina a partir del del contenedor.
// COGO_VAULT sale siempre de la carpeta de la oficina. El secreto de la portería nunca va acá: lo agrega el
// Arrancador, aparte, como COGO_PORTERIA_SECRETO.
func Ambiente(o Oficina, entorno []string) []string {
	var sal []string
	for _, kv := range entorno {
		clave, _, ok := strings.Cut(kv, "=")
		if !ok || clave == "COGO_VAULT" {
			continue
		}
		if o.HeredaEntorno {
			if vedadaAlHeredar(clave) {
				continue
			}
		} else if !permitidas[clave] {
			continue
		}
		sal = append(sal, kv)
	}
	return append(sal, "COGO_VAULT="+o.Carpeta)
}
