#!/usr/bin/env bash
# Levanta el edificio de COGO con datos de ejemplo para ver el hall en el navegador.
#
#   bash scripts/hall-local.sh            # compila y deja corriendo (Ctrl+C para parar)
#
# Corre en el docker de WSL (nunca Docker Desktop). El puerto 8099 queda publicado en Windows.
# No hay Lockatus: la entrada es de mentira y existe sólo en el binario que arma este script
# (-tags hall_local); el binario de verdad no la trae.
set -euo pipefail

PUERTO="${PUERTO:-8099}"
RAIZ="$(cd "$(dirname "$0")/.." && pwd)"
# Si lo corrés desde Windows (Git Bash), lo reenvía al docker de WSL.
if [ "${COGO_EN_WSL:-}" != "1" ] && command -v wsl >/dev/null 2>&1 && ! grep -qi microsoft /proc/version 2>/dev/null; then
  RUTA_WSL="$(wsl -d Ubuntu wslpath -a "$(cygpath -m "$RAIZ" 2>/dev/null || echo "$RAIZ")" | tr -d '\r')"
  export MSYS2_ARG_CONV_EXCL="*"
  exec wsl -d Ubuntu env COGO_EN_WSL=1 PUERTO="$PUERTO" bash "$RUTA_WSL/scripts/hall-local.sh"
fi

echo "Entrá a:  http://localhost:${PUERTO}/auth/login   (elegí a Diego, Ana o Bruno)"
echo "Diego administra el edificio; Ana y Bruno son personas comunes."
echo "Llave raíz (por si querés probar la API con curl -H 'Authorization: Bearer ...'): raiz-de-prueba"
echo

exec docker run --rm $([ -t 0 ] && echo -it) --name cogo-hall-local \
  -p "127.0.0.1:${PUERTO}:${PUERTO}" \
  -v "${RAIZ}:/src:ro" -v cogo-gomod:/go/pkg/mod -v cogo-gobuild:/root/.cache/go-build \
  -e COGO_ADMINS=diego@example.com \
  -e COGO_MCP_TOKEN=raiz-de-prueba \
  -e COGO_VAULT=ninguno \
  -w /src golang:1.26 \
  sh -c "go build -buildvcs=false -tags hall_local -o /tmp/cogo ./cmd/cogo && exec /tmp/cogo edificio --http 0.0.0.0:${PUERTO} --dir /tmp/edificio"
