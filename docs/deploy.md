# COGO — Deploy (la guía completa, sin vueltas)

Todo lo que necesitás para poner COGO a andar y mantenerlo: en tu compu, en un
servidor, o para todo un equipo. Está pensado para que **no tengas que adivinar
nada** — cada variable, cada volumen, cada modo, explicado en criollo.

> Si solo querés probarlo en 2 minutos, andá directo a **[§2 Local](#2-local-en-tu-compu-2-minutos)**.
> Si querés el detalle del **modelo de amenaza** y el endurecimiento nivel banco,
> está en **[seguridad.md](seguridad.md)**. Este documento es el operativo completo.

---

## 1. El modelo mental (leé esto primero, son 6 líneas)

- **COGO es un solo binario Go** (imagen Docker `scratch`, ~12 MB) que es **tres
  cosas a la vez**: el **visor web**, el **servidor MCP** (para tus agentes) y el
  **CLI**. No hay base de datos, no hay runtime, no hay dependencias.
- **El vault manda.** Tu memoria es una carpeta de archivos `.md`. Es la **única
  fuente de verdad**: portable, diffeable, sobrevive a que COGO muera. Todo lo
  demás es caché reconstruible. **Persistí esa carpeta y respaldala** (§7).
- **COGO se niega a arrancar público sin auth.** Si lo ponés en `0.0.0.0` sin
  token ni SSO, **no levanta** — a propósito, para que tu vault no termine en
  internet por descuido (§4, §14).

---

## 2. Local (en tu compu, 2 minutos)

### Con Docker (recomendado)

```bash
docker run -d --name cogo -p 127.0.0.1:8095:8080 \
  -v cogo-vault:/vault -e COGO_ALLOW_INSECURE=1 \
  ghcr.io/diegoparras/cogo
```

Abrí **<http://localhost:8095>**. Listo — ves tu vault, capturás y editás notas,
todo desde la web, **cero terminal**.

Qué dice cada parte:

| Parte | Qué hace |
|---|---|
| `-d` | corre en segundo plano |
| `-p 127.0.0.1:8095:8080` | publica **solo en tu máquina** (`8095` afuera → `8080` adentro); nadie de tu red lo ve |
| `-v cogo-vault:/vault` | guarda las notas en un volumen para que **no se borren** |
| `-e COGO_ALLOW_INSECURE=1` | "sé que es local, no me pidas token" — **solo para loopback** |

Apagar: `docker stop cogo`. Prender: `docker start cogo`.

> **Windows + Git Bash:** si el vault sale **vacío**, es que Git Bash convirtió
> `-e COGO_VAULT=/vault` en una ruta de Windows. Corré el comando desde
> **PowerShell**, o prefijalo con `MSYS_NO_PATHCONV=1` (ver [§14](#14-problemas-comunes)).

### Sin Docker (un solo binario)

```bash
cogo serve -http 127.0.0.1:8080 -vault ./vault
```

Un binario estático, sin runtime. `cogo init -vault ./vault` primero si el vault
no existe.

---

## 3. Servidor con EasyPanel (recomendado para usarlo desde cualquier lado)

EasyPanel **no se lleva bien con docker-compose** — **no** uses el tipo "Compose".
Usá el tipo **App**, que es más simple y le pone HTTPS solo.

**Antes:** generá un token largo y guardalo. A esto le decimos **TU-TOKEN**:

```bash
openssl rand -hex 32
```

### 3.1 Crear la app
1. En tu proyecto de EasyPanel → **+ Add Service → App**.
2. Nombre, p. ej. `cogo`.

### 3.2 De dónde sale la imagen (elegí una)
- **Desde el código (la más simple, siempre funciona):** **Source → GitHub**, repo
  `diegoparras/cogo`, branch `main`, **Build → Dockerfile**. EasyPanel construye
  solo. **Usá esta si dudás.**
- **Desde imagen:** **Source → Docker Image**, pegá `ghcr.io/diegoparras/cogo:latest`.
  Requiere que el paquete GHCR esté **público** (GitHub → repo → Packages → `cogo`
  → Package settings → Change visibility → Public).

### 3.3 Variables de entorno
Pestaña **Environment** (cambiá `TU-TOKEN`):

```
COGO_MCP_TOKEN=TU-TOKEN
COOKIE_SECURE=1
```

(`COGO_VAULT=/vault` ya viene por defecto.)

### 3.4 Que las notas NO se borren al actualizar (¡importante!)
Pestaña **Mounts → Add Mount**:
- Tipo: **Volume** · Nombre: `cogo-vault` · Mount path: **`/vault`**

> Sin este paso, **cada actualización te borra las notas.**

### 3.4.1 Una sola instancia por vault

COGO está pensado para que **un vault lo escriba un solo COGO**. No hace falta
que hagas nada: es lo que EasyPanel hace por default con una app de una réplica.

Vale la pena saber por qué, porque hay un momento en que deja de ser obvio: un
**despliegue rodante** levanta el contenedor nuevo antes de bajar el viejo, y por
unos segundos hay dos COGO con el mismo volumen montado.

Ese caso está cubierto. Las escrituras del registro de eventos toman un cerrojo
del sistema operativo, así que dos procesos sobre el mismo volumen se turnan en
vez de pisarse los números de secuencia. Se libera solo si un proceso muere, y
si algún día el registro quedara trabado de verdad, la escritura falla en cinco
segundos con un mensaje que lo dice — no se cuelga.

Lo que **no** está cubierto es dos máquinas distintas contra un NFS compartido:
ahí los cerrojos de red no son confiables. Si necesitás varias instancias, dales
un vault a cada una y federalas; no compartas el volumen.

### 3.5 Dominio + HTTPS
Pestaña **Domains → Add Domain**: tu dominio, **Port `8080`** (el interno de COGO).
EasyPanel le pone el certificado Let's Encrypt solo.

### 3.6 Deploy y entrar
**Deploy** → esperá el verde → abrí tu dominio. COGO te **pide el token** → pegá
`TU-TOKEN`. Adentro.

---

## 4. VPS a mano

Dos formas, de más a menos segura. La regla es apilar capas (el detalle está en
[seguridad.md](seguridad.md)).

### 4.1 Loopback + túnel (la más segura — el `/mcp` nunca ve internet)

```bash
# en el VPS:
docker run -d --name cogo -p 127.0.0.1:8080:8080 \
  -v cogo-vault:/vault -e COGO_MCP_TOKEN=TU-TOKEN \
  ghcr.io/diegoparras/cogo

# en tu compu (túnel SSH):
ssh -N -L 8080:127.0.0.1:8080 usuario@tu-vps
```

Abrí <http://localhost:8080>. (Con WireGuard/Tailscale es igual de bueno.)

### 4.2 Reverse proxy con TLS + token

Atá COGO a loopback y ponele **Caddy** (o nginx) adelante con Let's Encrypt:

```bash
docker run -d --name cogo -p 127.0.0.1:8080:8080 \
  -v cogo-vault:/vault -e COGO_MCP_TOKEN=TU-TOKEN -e COOKIE_SECURE=1 \
  ghcr.io/diegoparras/cogo
```

`Caddyfile`:

```
cogo.tu-dominio {
    reverse_proxy 127.0.0.1:8080
}
```

Caddy resuelve el HTTPS solo. `COOKIE_SECURE=1` activa cookies seguras + HSTS.

---

## 5. Federado (SSO para un equipo, vía Lockatus)

Para que un equipo entre con **login OIDC** en vez de un token compartido. Requiere
un proveedor OIDC (Lockatus, el de la Suite Escriba).

```bash
AUTH_MODE=federado
LOCKATUS_ISSUER=https://lockatus.tu-dominio      # debe ser alcanzable desde el navegador
LOCKATUS_CLIENT_ID=cogo
LOCKATUS_REDIRECT_URI=https://cogo.tu-dominio/auth/callback
SECRET_KEY=<algo-fijo-y-largo>                   # ¡FIJO! si no, las sesiones se caen al reiniciar
COOKIE_SECURE=1
```

- Registrá la app `cogo` en Lockatus con ese `redirect_uri`.
- **`SECRET_KEY` tiene que ser fija.** Si la dejás vacía, COGO usa una aleatoria por
  arranque y **todas las sesiones se invalidan cada reinicio**.
- **Token y SSO componen.** Poné `AUTH_MODE=federado` **y** `COGO_MCP_TOKEN`
  juntos: los **humanos** entran por Lockatus (SSO) y los **agentes** (Claude Code)
  por **Bearer token**. En la pantalla de login hay además un *"o entrá con un token
  de acceso"*.

> **Honestidad:** en federado, **todo usuario autenticado ve todo el vault** — no
> hay ACL por nota ni aislamiento por usuario. Si necesitás compartimentar, corré
> vaults separados.

---

## 6. Referencia completa de variables de entorno

Ninguna es obligatoria en local. Agrupadas por función.

### Núcleo

| Variable | Default | Qué hace |
|---|---|---|
| `COGO_VAULT` | `/vault` (Docker) · `./vault` (CLI) | carpeta del vault. En Docker ya viene puesta. |
| `COGO_ALLOW_INSECURE` | — | `1` = permití servir sin auth en interfaz pública. **Solo si el puerto ya está firewalleado/túnel.** |
| `COOKIE_SECURE` | — | `1` bajo TLS: cookies `Secure` + header HSTS. Ponelo detrás de HTTPS. |
| `COGO_JEV_API_KEY` | — | clave de [TypeSafe AI](https://typesafe.ai). Con esto y `jev.activo` encendido en el modo deidad, Jev juzga pertinencia del respaldo, clase de acción, nivel de cada cita, checks, contradicciones y tácticas. Solo baja, nunca sube (manual §27b). |
| `COGO_JEV_MODEL` | `jev-latest` | versión del modelo; para reproducir evaluaciones, fijar una. |
| `COGO_JEV_URL` | `https://api.typesafe.ai/v1/systemone` | endpoint; solo para gateways. |
| `COGO_TRUSTED_PROXIES` | — | CIDRs (separados por coma) desde los que se acepta `X-Forwarded-For`. Sin esto, detrás de un proxy **todo el mundo es la IP del proxy**: el rate limit frena a todos juntos y la auditoría no identifica a nadie. Para un contenedor detrás del proxy del mismo host: `10.0.0.0/8,172.16.0.0/12,192.168.0.0/16`. Nunca se le cree al header si el socket no viene de una red declarada. |

### Autenticación

| Variable | Default | Qué hace |
|---|---|---|
| `COGO_MCP_TOKEN` | — | token Bearer raíz (bootstrap/break-glass). Prende el **modo token**. |
| `COGO_GW_ANTHROPIC_KEY` · `_OPENAI_KEY` · `_XAI_KEY` · `_OPENROUTER_KEY` | — | llaves de proveedor: encienden la **puerta de los modelos** (ver §10c). Viven solo en el servidor. `COGO_GW_<NOMBRE>_URL` cambia la dirección. |
| `COGO_GW_OLLAMA_URL` | — | Ollama por la puerta (no pide llave), p. ej. `http://ollama:11434`. |
| `COGO_PORTERO_ADDR` | — | dirección gRPC donde agentgateway le pregunta a COGO antes de cada herramienta (p. ej. `127.0.0.1:9100`). Prende el **portero de herramientas** (ver §10e). Necesita auth. |
| `COGO_HERRAMIENTAS_URL` | — | cómo llega COGO a agentgateway (p. ej. `http://agentgateway:3000`). Abre `https://tu-dominio/herramientas/mcp`: la puerta pública a las herramientas, con login para las apps de chat. Necesita `COGO_PORTERO_ADDR`. |
| `COGO_PORTERO_HOST` | `COGO_PORTERO_ADDR` | cómo llega agentgateway a COGO, si no es la misma dirección donde escucha (en Docker: `cogo:9100`). |
| `COGO_PORTERO_SECRET` | generado | secreto compartido con agentgateway (24+ caracteres). Si no está, COGO genera uno en `.cogo/portero.secret`. |
| `COGO_PORTERO_<SERVICIO>_KEY` | — | la llave de cada herramienta (p. ej. `COGO_PORTERO_GITHUB_KEY`). COGO la pone solo en los pedidos que deja pasar. |
| `COGO_PUBLIC_URL` | — | dirección pública con https (`https://tu-dominio`). Prende el **login estándar de MCP** para las apps de chat (ver §10b). Necesita `COGO_MCP_TOKEN` o `AUTH_MODE=federado`. |
| `AUTH_MODE` | `standalone` | `federado` prende el login OIDC (Lockatus). |
| `LOCKATUS_ISSUER` | — | URL del proveedor OIDC (debe ser alcanzable desde el **navegador**). |
| `LOCKATUS_CLIENT_ID` | — | id de la app registrada en Lockatus. |
| `LOCKATUS_REDIRECT_URI` | — | `https://tu-cogo/auth/callback`. |
| `SECRET_KEY` | aleatoria | firma la cookie de sesión (federado). **Fijala** o las sesiones se caen al reiniciar. |

### Modelo IA (opcional — detecta contradicciones y potencia el Guard)

| Variable | Default | Qué hace |
|---|---|---|
| `COGO_LLM_BASE_URL` | — | endpoint OpenAI-compatible (OpenRouter, Ollama, DeepSeek…). |
| `COGO_LLM_MODEL` | — | id del modelo (`deepseek/deepseek-chat`, `qwen2.5:7b`…). |
| `COGO_LLM_API_KEY` | — | la key. **Nunca la commitees** — solo por env/secret. |
| `COGO_LLM_REFERER` | — | header `HTTP-Referer` para atribución en OpenRouter (opcional). |
| `COGO_LLM_STRONG_BASE_URL` | — | modelo **fuerte e independiente** para el *steelman* del Guard (Tier 2). |
| `COGO_LLM_STRONG_MODEL` | — | id del modelo fuerte. |
| `COGO_LLM_STRONG_API_KEY` | — | key del modelo fuerte. |
| `COGO_EMBED_MODEL` | — | modelo de **embeddings** (ej. `text-embedding-3-small`) — prende la **búsqueda semántica** del tool `search` (por significado, no por palabra). Reusa el mismo base/key del LLM; cachea en `.cogo/embeddings.json`. Opcional. |
| `COGO_AUDIT_MAX` | `5000` | tope de entradas del registro de auditoría (`.cogo/audit.jsonl`): se **auto-recorta** a las últimas N para no crecer sin fin. `0` = sin límite. También podés descargar/vaciar/borrar registros desde el visor (menú ⋮ → *Auditoría MCP*). |
| `COGO_R2_ENDPOINT` | — | endpoint S3 de **Cloudflare R2** (ej. `https://<account>.r2.cloudflarestorage.com`). Prende el store de **artefactos** por contenido (`stash` / evidencia `artifact://<sha>`); sin esto, los artefactos van a disco (`<vault>/.cogo/artifacts`). |
| `COGO_R2_BUCKET` | `cogo` | bucket de R2 para los artefactos. |
| `COGO_R2_ACCESS_KEY_ID` | — | Access Key ID del **R2 API Token** (permiso *Object Read & Write*). |
| `COGO_R2_SECRET_ACCESS_KEY` | — | Secret Access Key del R2 API Token. Por env/secret, **nunca** commitear. |
| `COGO_R2_REGION` | `auto` | región S3; para R2 es `auto`. |
| `COGO_GITHUB_TOKEN` | — | PAT de GitHub (**solo lectura de repos**) para verificar evidencia citada como `github://owner/repo@ref/path:línea`. Sin token funciona igual para repos **públicos**, con el límite anónimo de GitHub (60 req/h); con token son 5000/h y alcanza los repos privados. **Es lo que le devuelve los dientes al motor de color en la nube**: sin esto, un COGO hosteado no puede verificar ninguna cita a un archivo, porque no tiene tu working copy. |
| `COGO_GITHUB_API` | `https://api.github.com` | base de la API, para GitHub Enterprise. |

> Podés configurar el modelo IA **desde el visor** (menú ⋮ → *Ajustes · Modelo IA*)
> en vez de env vars: se guarda en `<vault>/.cogo/llm.json` (gitignoreado, texto
> plano — cifrá el disco del VPS).

### Accesorios de la Suite

| Variable | Default | Qué hace |
|---|---|---|
| `ANONIMAL_URL` | — | prende el **scrub** (saca secretos/PII antes de persistir). **Fail-closed.** |
| `ANONIMAL_TOKEN` | — | token del servicio Anonimal. |
| `COGO_EVIDENCE_ROOT` | — | raíz **global** para resolver refs de evidencia relativas (ver §9; en Docker, ruta **del contenedor**). |

---

## 7. Persistencia y respaldo (no pierdas tus notas)

### Qué se guarda dónde
- **`<vault>/*.md`** — tus notas. La verdad. Esto es lo que importa.
- **`<vault>/.cogo/`** — estado local reconstruible/secreto: `tokens.json` (hasheados),
  `llm.json` (config del modelo), `contradictions.json`, `history/`, `trash/`,
  `audit.jsonl`, `usage.json`, `evidence-roots.json`, `mandate.json`.

Por eso el **volumen va montado en `/vault`** (no en una subcarpeta): incluye las
notas *y* el estado.

### Verificar de verdad (el runner)

La imagen no tiene shell: el hosteado **no ejecuta checks**. Se ejecutan donde
vive el código y se empujan:

```bash
cogo run <nota> <check>                       # en la máquina del repo, contra el vault local
cogo sync -url https://tu-dominio -token $COGO_MCP_TOKEN
```

`sync` exige el token **raíz** (o una sesión OIDC): un token emitido no puede
importar ejecuciones. Manual §28.

### Respaldo (tres formas)
1. **Desde el visor** — menú ⋮ → **Exportar (backup)** → baja un
   `cogo-vault-<fecha>.zip` con **todas las notas y el estado**: el registro de
   eventos, la historia por nota, permisos, parámetros, contradicciones, sellos,
   artefactos y la papelera. Quedan afuera los secretos (`tokens.json`,
   `llm.json`), la auditoría (lleva IPs y no hace falta para restaurar) y los
   embeddings (caché derivable). Así el zip es portable y **no lleva secretos**.
2. **Por API** — `GET /api/export` (mismo zip; requiere auth).
3. **A mano** — copiá la carpeta del vault, o el volumen Docker:
   ```bash
   docker run --rm -v cogo-vault:/v -v "$PWD:/out" busybox \
     tar czf /out/cogo-backup.tgz -C /v .
   ```

### Restaurar
Descomprimí los `.md` en la carpeta del vault (o en el volumen) y reiniciá COGO.
Como el vault es la fuente de verdad, con eso alcanza — COGO recomputa los colores
al leer.

---

## 8. Tokens por app (menú ⋮ → Conexiones MCP)

Además del `COGO_MCP_TOKEN` raíz, desde el visor emitís **tokens con nombre**, uno
por app/agente:

- Cada token se **revoca solo**, sin tocar los demás.
- Se guardan **hasheados** (sha256) en `.cogo/tokens.json`; el texto plano se
  muestra **una sola vez**.
- Opcionales: **vencimiento** (30/90 días, 1 año) y **solo lectura** (un token
  read-only solo puede `pack`/`search`/`open`; las escrituras se rechazan con 403).
- Al emitir uno, COGO te da la **config lista para el `.mcp.json`** con ese token.

Administrarlos exige estar autenticado (root o SSO); un token read-only no puede.

---

## 9. Raíces de evidencia por proyecto (menú ⋮ → Raíces de evidencia)

COGO puede **verificar que una cita de evidencia apunta a algo real** (un archivo
que existe). Para refs **relativas** (`cmd/main.go`) necesita saber contra qué
carpeta resolverlas. Como cada proyecto vive en su repo, la raíz es **por proyecto**:

- Configuralas en el visor (o en `.cogo/evidence-roots.json`), con un **default
  global** de reserva (o la env `COGO_EVIDENCE_ROOT`).
- Una ref que **no resuelve** (archivo borrado) deja de contar para el color — así
  un verde no se apoya en una cita rota.

> **En Docker**, las rutas son las **del contenedor**. Si querés que COGO vea tus
> repos, montalos (`-v /mis/repos:/repos`) y usá `/repos/...` como raíz.

---

## 10. Conectar tus agentes (MCP)

**Lo más rápido — `cogo install`** cablea el `.mcp.json` por vos (mergea sin pisar
otros servers):

```bash
cogo install                                   # stdio local (este binario + ./vault)
cogo install --http https://tu-dominio/mcp --token TU-TOKEN --claude   # remoto + CLAUDE.md
cogo install --http https://tu-dominio/mcp --token TU-TOKEN --hooks --project tienda
#   ↑ además escribe .claude/settings.local.json: Claude Code corre `cogo hook`
#     solo (pack al empezar; authorize antes de lo costoso o irreversible).
#     Va al .local porque lleva la ruta del binario y el token.
cogo install -agent codex --http https://tu-dominio/mcp --token TU-TOKEN --hooks --project tienda
#   ↑ Codex: .codex/config.toml + .codex/hooks.json, sin el token.
#     Codex lo lee de COGO_TOKEN: definila donde arrancás Codex.
cogo install -agent cursor --http https://tu-dominio/mcp --token TU-TOKEN --hooks --project tienda
#   ↑ Cursor: .cursor/mcp.json con ${env:COGO_TOKEN} + .cursor/hooks.json.
cogo install --http https://tu-dominio/mcp --token TU-TOKEN --hooks --via-mcp --project tienda
#   ↑ sin el binario: los hooks llaman a authorize y recall del servidor.
#     Claude Code y Codex; Cursor no tiene hooks de ese tipo.
```

**Local (stdio), a mano** — sin red, cada sesión levanta su COGO:

```json
{ "mcpServers": { "cogo": { "command": "cogo", "args": ["serve", "-vault", "./vault"] } } }
```

**Remoto (HTTP + Bearer)**:

```json
{ "mcpServers": { "cogo": {
    "type": "http",
    "url": "https://tu-dominio/mcp",
    "headers": { "Authorization": "Bearer TU-TOKEN" } } } }
```

### El archivo que le enseña el protocolo al agente (AGENTS.md / CLAUDE.md)

Que el agente esté conectado no significa que sepa **usar** COGO. Generá el archivo
bootstrap que se lo explica (consultar antes de actuar, obedecer el color, capturar
lo verificado):

- **Desde el visor:** menú ⋮ → **Instrucciones para agentes** → elegí `AGENTS.md`
  o `CLAUDE.md`, con o sin instantánea de la memoria → **copiar** o **descargar**.
- **Desde el CLI:** `cogo agents --claude --http https://tu-dominio/mcp > CLAUDE.md`

Poné ese archivo en la raíz de tu repo y el agente arranca sabiendo el protocolo.

---

## 10b. Las apps de chat (ChatGPT, Claude, Grok en la web)

Las apps de chat no mandan una llave: se conectan con el **login estándar de MCP**
(OAuth 2.1, especificación 2026-07-28). Para encenderlo, poné la dirección
pública de COGO, con https:

```
COGO_PUBLIC_URL=https://tu-dominio
COGO_MCP_TOKEN=TU-TOKEN      # o AUTH_MODE=federado: aprobar es de una persona
```

En la app, agregá un **conector personalizado (MCP)** con `https://tu-dominio/mcp`
(o `https://tu-dominio/herramientas/mcp` para tus herramientas, §10e).

**En ChatGPT** (web, diciembre de 2026; el modo desarrollador ya no existe):
`chatgpt.com/plugins` → **+** → *Add custom MCP server* → nombre y *Server URL*
→ autenticación **OAuth**, y si ofrece elegir cómo se identifica la app, **CIMD**
(COGO no ofrece registro dinámico) → *I understand and want to continue* →
*Create as a plugin* → instalalo. En un chat se usa con **@** y el nombre. ChatGPT
pide confirmar cada herramienta que no se declara de solo lectura
(`readOnlyHint`). Si cambian las herramientas, *refresh* en los detalles del
plugin. En un espacio de trabajo, los permisos del administrador mandan.
La app te manda a COGO, que pregunta: *"¿Dejás que ChatGPT use COGO? Va a ver 5
herramientas"*. Elegís el perfil y tocás **Permitir**. El permiso aparece en
Conexiones MCP como "por login" y se revoca igual que cualquier token.

Qué hace COGO, y qué no:

- **Solo código de autorización con PKCE S256.** Nada de flujo implícito,
  contraseñas ni clientes con secreto.
- **Clientes por CIMD.** La app se identifica con una URL https que la describe,
  y COGO solo la deja volver a las direcciones que figuran ahí. Para bajar ese
  documento no toca direcciones internas, no sigue redirecciones y corta a los
  64 KB y a los 5 segundos. El registro dinámico (RFC 7591) quedó obsoleto en
  2026-07-28 y no se ofrece.
- **La llave sirve solo para este COGO** (audiencia, RFC 8707), y la respuesta
  dice quién la emitió (`iss`, RFC 9207).
- **Las llaves duran poco.** La de acceso, una hora. La de renovación rota en
  cada uso, así que la vieja deja de servir. Todo se guarda por hash.
- **Aprueba una persona:** la llave raíz o una sesión, nunca la llave de un
  agente. La pantalla de permiso no se puede embeber en otra página.

Probando en tu máquina (`COGO_PUBLIC_URL=http://127.0.0.1:8080`), COGO acepta
clientes de prueba locales. Con una dirección https, nunca.

---

## 10c. La puerta de los modelos (medir lo que gastás)

Con la llave de algún proveedor en el servidor, los pedidos de tus herramientas
a los modelos pueden pasar por COGO, que los mide: tokens, caché, modelo y
quién. Es el modo sombra: COGO mide y no cambia nada. La pestaña **Gasto** del
visor muestra la semana y los últimos 30 días.

```
COGO_GW_ANTHROPIC_KEY=sk-ant-...    # la llave real: no sale del servidor
COGO_GW_OPENAI_KEY=sk-...
COGO_GW_OLLAMA_URL=http://ollama:11434
```

Cada herramienta apunta a la puerta y usa **su token de COGO** como llave:

| herramienta | cómo |
|---|---|
| Claude Code | `ANTHROPIC_BASE_URL=https://tu-dominio/gw/anthropic` y `ANTHROPIC_AUTH_TOKEN=<token de COGO>` |
| estilo OpenAI | dirección base `https://tu-dominio/gw/openai/v1`, llave = token de COGO |
| Ollama | dirección base `https://tu-dominio/gw/ollama/v1`, llave = token de COGO |

- **Solo números.** No se guarda ni el pedido ni la respuesta: una línea por pedido
  en `.cogo/gateway/AAAA-MM.jsonl`.
- **Precios.** COGO no los trae de fábrica: cambian, y un precio inventado es un
  ahorro inventado. Dos caminos:
  - **De Tokedex** (catálogo de Artificial Analysis, MIT): botón *Traer precios
    de Tokedex* en Gasto, o `cogo precios tokedex -vault /vault` (con `-archivo
    catalog.json` si el servidor no sale a internet). Cada precio queda con su
    fuente y su fecha de revisión. Solo de Anthropic, OpenAI y xAI directo: un
    revendedor (Bedrock, Azure, OpenRouter) cobra otro precio. `COGO_TOKEDEX_URL`
    cambia de dónde se baja.
  - **A mano**, en `.cogo/precios.json`, en dólares por millón de tokens, con el
    prefijo del modelo:
    `{"claude-sonnet": {"entrada": 3, "salida": 15, "cache_lectura": 0.3, "cache_escritura": 3.75}}`.
    Un precio cargado a mano no se pisa nunca al traer los de Tokedex.
- **La única modificación.** A un pedido estilo OpenAI con stream le agrega
  `stream_options.include_usage`: sin eso, el proveedor no informa el uso.
- **Nunca queda abierta.** Gasta tus llaves: fuera de loopback necesita
  `COGO_MCP_TOKEN` o `AUTH_MODE=federado`.
- **Con suscripción (Claude Pro/Max, ChatGPT), no.** La puerta es para uso con
  llave de API.

### Gastar menos, con prueba (modo deidad → «La puerta»)

Hay dos mejoras, las dos **apagadas** de fábrica. Cada una tiene tres modos:
`apagado`, `experimento` y `encendido`. En **experimento**, los pedidos se
reparten por turnos: unos van sin la mejora (la base) y otros con ella. La
pestaña **Gasto → Mejoras a prueba** compara los dos grupos: costo por pedido,
cuánto salió del caché, pedidos con error y respuestas cortadas por límite de
tokens. Con menos de 30 pedidos por grupo, o sin precios, dice que faltan datos
en vez de adivinar. Recién cuando dice «conviene», pasala a `encendido`.

- **Marcar el caché** (`puerta.cache`, solo Anthropic). Si la herramienta no
  marcó nada, COGO marca las instrucciones y la última herramienta con
  `cache_control`. No cambia lo que se le pide al modelo. Si la herramienta ya
  marca (Claude Code lo hace), COGO no toca nada.
- **Lo simple, al modelo barato** (`puerta.ruteo`). Necesita un mapa en
  `.cogo/ruteo.json`, del modelo caro al barato:
  `{"claude-opus-5-5": "claude-haiku-5-5"}`. Con los precios de Tokedex
  traídos, la pestaña Gasto **sugiere** el mapa: para cada modelo que usás, los
  más baratos del mismo proveedor que rinden al menos la mitad en el
  Intelligence Index de Artificial Analysis, con su costo por tarea; *Probar con
  lo simple* agrega la regla. Si uno es más inteligente **y** más barato, lo
  marca: ahí conviene cambiar el modelo en la herramienta, no rutear. Un juez lee **solo el último
  mensaje** y, si dice «simple» con la seguridad mínima
  (`puerta.ruteo_confianza`, 80% por defecto), el pedido va al barato. Si duda,
  tarda más de 3 segundos o falla, va el modelo pedido. El juez (`puerta.juez`)
  es Jev (`COGO_JEV_API_KEY`) o el modelo de `COGO_LLM_*`. Para algo sensible,
  usá un modelo local (Ollama): Jev es un servicio externo. Ojo: cambiar de
  modelo a mitad de una conversación pierde el caché, y el experimento lo mide.
- **Decisions de OpenAI, todavía no.** No hay una forma pública y verificada del
  pedido. COGO no inventa un contrato: entra cuando OpenAI la publique.
- **Lo que la puerta no sabe.** Si la tarea salió bien, eso lo sabés vos. Las
  señales de calidad solo atajan lo evidente (errores y respuestas cortadas).

---

## 10d. Tu bandeja (lo único que necesita que decidas)

La pestaña **Tu bandeja** junta lo que espera a una persona. Es una superficie
del dueño: un token de IA no puede leerla ni contestarla (`/api/bandeja` y
`/api/contradictions` son rutas de administración).

- **Disputas.** Dos notas se contradicen. Si son de dos IAs distintas, decidís
  con un botón: *tiene razón A*, *tiene razón B*, *las dos valen* (no era una
  contradicción; no vuelve a marcarse) o *ninguna*. Lo que pierde se retira:
  sigue en disco, pero sale del camino. Para detectar contradicciones hace falta
  un modelo o Jev (botón **Revisar ahora**).
- **A quién creerle.** Cada fallo queda en `.cogo/fallos.jsonl`. COGO cuenta
  cuántas disputas ganó cada IA y en qué tema, con un piso estadístico que no
  opina con menos de 5. Es información para vos: no cambia ningún color.
- **Permisos.** Si una IA pide hacer algo que COGO no autoriza y su app no sabe
  preguntarte (ChatGPT web, por ejemplo), el pedido espera acá hasta 24 horas.
  Si lo aprobás, la IA reintenta con la misma acción y el recibo, y pasa **una
  sola vez** en la media hora siguiente. Con otra acción no sirve.

### Una segunda opinión antes de lo irreversible

Apagada de fábrica (`consenso.activo` en el modo deidad). Cuando COGO autorizaría
algo sin vuelta atrás, primero les pregunta a los modelos de `consenso.modelos`
(por ejemplo `openai:gpt-6-mini, ollama:llama4`; usan las llaves de la puerta) si
ven una razón concreta para no hacerlo. Si uno objeta, la decisión pasa a vos,
con la objeción. Si todos dicen que sí, nada cambia. Lo que cuesta aparece en
Gasto como «COGO (segunda opinión)». Conviene usar modelos de otra casa que la
IA que trabaja: los de una misma familia se equivocan juntos.

---

## 10e. Tus herramientas (el portero)

Tus herramientas —GitHub, n8n, una API tuya— se conectan una vez y las usan
todas tus IAs, a través de **agentgateway** (el portero, Apache-2.0). Antes de
cada llamada el portero le pregunta a COGO; COGO contesta con la misma regla que
`authorize`.

**Encenderlo:**

1. En COGO: `COGO_PORTERO_ADDR=127.0.0.1:9100` (con auth encendida). Las llaves
   van como `COGO_PORTERO_GITHUB_KEY=…`, una por servicio.
2. En el visor, pestaña **Herramientas**: conectá cada servidor MCP, o convertí
   una API (abajo).
3. `cogo portero config -vault /vault > agentgateway.yaml` (o «Ver la
   configuración» en el visor), y arrancá agentgateway con ese archivo.
4. Tus IAs se conectan con **su token de COGO**. Lo recomendado es que entren
   por COGO: con `COGO_HERRAMIENTAS_URL` apuntando a agentgateway, la dirección
   es `https://tu-dominio/herramientas/mcp` y agentgateway no queda expuesto. Si
   no, a agentgateway directo (`http://…:3000/mcp`).

**Las apps de chat (ChatGPT, Claude en la web).** Entran con login, como a la
memoria (§10b), pero a `https://tu-dominio/herramientas/mcp`. Hace falta
`COGO_PUBLIC_URL` y `COGO_HERRAMIENTAS_URL`. La app pide permiso, vos lo
aprobás en COGO, y la llave que recibe sirve **solo para las herramientas**: no
abre tu memoria, y una llave de la memoria no abre las herramientas. COGO la
verifica dos veces: en la puerta y en cada llamada, cuando agentgateway le
pregunta. En **Permisos por IA**, la app se llama como su nombre («ChatGPT»).
Desde un chat, conviene aprobar sobre todo herramientas que leen: una escritura
que pasa por tu bandeja necesita que la app repita exactamente la misma
llamada, y un chat no siempre lo hace.

**Tokens de solo lectura.** Usan las herramientas que leen; las que escriben,
nunca.

**Con Docker** (COGO y agentgateway en el mismo `docker-compose.yml`):

```yaml
services:
  cogo:
    image: ghcr.io/diegoparras/cogo:latest
    ports: ["8095:8080"]
    environment:
      COGO_MCP_TOKEN: ${COGO_MCP_TOKEN}
      COGO_PORTERO_ADDR: 0.0.0.0:9100     # escucha dentro de la red de Docker
      COGO_PORTERO_HOST: cogo:9100        # así lo encuentra agentgateway
      COGO_HERRAMIENTAS_URL: http://agentgateway:3000   # así lo encuentra COGO
      COGO_PUBLIC_URL: https://tu-dominio # para el login de las apps de chat
      COGO_PORTERO_GITHUB_KEY: ${GITHUB_TOKEN}
    volumes:
      - cogo-vault:/vault
      - portero:/portero                  # lo que agentgateway necesita leer
  agentgateway:
    image: cr.agentgateway.dev/agentgateway:v1.8.0
    command: ["-f", "/portero/agentgateway.yaml"]
    # Sin ports: tus IAs entran por COGO (https://tu-dominio/herramientas/mcp).
    volumes:
      - portero:/portero:ro
    depends_on: [cogo]
volumes:
  cogo-vault:
  portero:
```

El puerto 9100 **no** se publica: solo lo ve agentgateway. Primero levantá COGO
(`docker compose up -d cogo`), conectá las herramientas en el visor, exportá
(`docker compose exec cogo /cogo portero config -vault /vault -salida /portero
-dueno 65532`; 65532 es el usuario de la imagen de agentgateway) y recién
entonces `docker compose up -d agentgateway`. Cada vez que conectes o quites un
servicio, exportá de nuevo y `docker compose restart agentgateway`.

**Lo que hace COGO en cada pedido:**

- **Cuarentena.** Toda herramienta nueva espera tu aprobación: hasta entonces
  ninguna IA la ve en el listado ni la puede llamar. Si una aprobada cambia lo
  que dice de sí misma (su descripción o sus parámetros), vuelve sola a
  cuarentena.
- **Leer pasa; escribir pregunta.** Cada herramienta tiene una clase: *solo lee*,
  *escribe*, *costosa* o *sin vuelta atrás*. Sale de su nombre, de sus
  anotaciones y, en una API convertida, del método HTTP (GET lee, POST/PUT/PATCH
  escribe, DELETE sin vuelta atrás). La podés cambiar. Lo que no es lectura pasa
  por `authorize`: si no hay respaldo, la llamada queda en **Tu bandeja**; si la
  aprobás, la misma llamada (mismos argumentos) pasa una vez.
- **Qué IA usa qué.** Cada servicio puede limitarse a algunas IAs.
- **Las llaves las pone COGO.** La configuración de agentgateway no lleva
  ninguna llave. Cuando COGO deja pasar, le saca al pedido el token de la IA y
  le pone la llave de ese servicio, y solo la de ese servicio.
- **Solo números.** En `.cogo/portero/` queda quién llamó a qué y qué se
  decidió, nunca los argumentos ni las respuestas.
- **Si COGO no contesta, no pasa nada** (`failClosed`). El portero espera 10
  segundos; COGO se da 8.

**Convertir una API.** Con descripción OpenAPI, pegala y guardala. Sin ella,
pegá la documentación y el modelo de COGO arma un borrador que revisás antes de
guardar: no inventa endpoints, y cada operación necesita su `operationId` (es el
nombre de la herramienta). Si la documentación trae algo que parece una llave,
no se manda al modelo. La descripción queda en `.cogo/apis/`.

**Seguridad del canal.** El portero y COGO se hablan por gRPC con un secreto
compartido. Ese canal no va cifrado: mantenelo en loopback o dentro de una red
privada (la misma red de Docker, por ejemplo).

**Verificado y por verificar.** El contrato (`ext_mcp.proto`) es el de
agentgateway, copiado tal cual, y la configuración generada valida contra su
esquema oficial. Falta probarlo con agentgateway corriendo: que el secreto
viaje como `Authorization: Bearer` desde `backendAuth.key`, que la llave con
nombre (`mcpGuardrails.cogo_llave_<servicio>`) llegue a la transformación de
cada servicio, y que el listado filtrado se vea bien en cada app.

---

## 11. Modelo IA (opcional)

COGO anda **perfecto sin modelo** — es 100% determinista. El modelo solo suma:
detectar **contradicciones** entre notas (aparecen rojas en el visor **y en el MCP**)
y los **tiers opcionales del Guard**.

- Prendelo por env (§6) o desde *Ajustes · Modelo IA* en el visor.
- **Gasto casi nulo:** modelo **local (Ollama)** para el Guard; el *steelman* (Tier 2)
  apagado salvo que lo pidas. Vía MCP, **solo `guard` gasta tokens**; todo lo demás
  es determinista (0 tokens). El gasto lo ves en el menú (**≈ N tokens IA**).

---

## 12. Salud, logs y actualización

- **Health check:** `GET /healthz` → `ok`, o **503** con el motivo si el vault
  no se puede leer o el registro de eventos no abre (antes decía `ok` pasara lo
  que pasara). Usalo en EasyPanel/Kubernetes/uptime. La imagen trae su propio
  `HEALTHCHECK` (`cogo health`, porque en `scratch` no hay curl).
- **Logs:** `docker logs -f cogo`. Al arrancar dice el modo de auth y el vault.
- **Actualizar:**
  - **EasyPanel:** botón **Deploy** / **Rebuild**. Las notas quedan (volumen).
  - **Docker a mano:** `docker pull ghcr.io/diegoparras/cogo` y recreá el
    contenedor con el **mismo** `-v cogo-vault:/vault`.

---

## 13. Auditoría (quién llamó a qué)

COGO deja una traza **append-only** de cada llamada MCP y cada escritura por API en
`.cogo/audit.jsonl`: **quién** (`root` / `user:<email>` / `token:<label>`), qué
herramienta, cuándo y desde qué IP. La ves en el menú ⋮ → **Auditoría MCP** (o `GET
/api/audit`; es admin-only). Sirve para saber qué agente tocó qué.

---

## 14. Problemas comunes

| Síntoma | Causa y solución |
|---|---|
| **La app no arranca / crashea en el server** | Te falta `COGO_MCP_TOKEN` (o SSO). COGO **se niega** a estar público sin auth. Ponelo y redeployá. |
| **Perdí las notas al actualizar** | No montaste el volumen en **`/vault`** (§3.4). |
| **En Docker el vault sale vacío (Windows/Git Bash)** | Git Bash mangeó `-e COGO_VAULT=/vault` a una ruta de Windows. Usá **PowerShell**, o prefijá el comando con **`MSYS_NO_PATHCONV=1`**. El `-v "...:/vault"` no se rompe, solo el `-e`. |
| **Las sesiones se caen cada reinicio (federado)** | `SECRET_KEY` no está fija (§5). Ponele un valor fijo y largo. |
| **El visor me pide un token** | Es el esperado en modo token. Pegá el `COGO_MCP_TOKEN` (o uno emitido). |
| **El login OIDC no vuelve / falla** | `LOCKATUS_ISSUER` debe ser alcanzable **desde el navegador** (no `host.docker.internal`), y el `redirect_uri` debe coincidir con el registrado. |
| **EasyPanel pide health check** | Path: `/healthz`. |

---

## 15. Endurecimiento (nivel banco)

Las capas, el modelo de amenaza y lo que COGO **no** hace (limitaciones honestas)
están en **[seguridad.md](seguridad.md)**. En resumen: no expongas el puerto (túnel
o proxy TLS), token o SSO siempre, `SECRET_KEY` fija, disco cifrado, y el scrub
(`ANONIMAL_URL`) prendido para que no queden secretos en las notas. Ya vienen de
fábrica: rate-limit por IP (afuera del gate) **y por token** (adentro: detrás de
un proxy todos son la misma IP, y un agente desbocado con un token no tiene que
vaciarle el cupo a los demás), security headers, y comparación de token en
tiempo constante.

---

## 16. Verificar autenticidad (cadena de suministro)

Cada imagen publicada lleva **procedencia SLSA** + una **firma keyless de Sigstore
(cosign)**, así que podés probar que salió del CI de este repo y no de otro lado.

**La imagen** (firma + procedencia):
```bash
IMG=ghcr.io/diegoparras/cogo
cosign verify "$IMG" \
  --certificate-identity-regexp "https://github.com/diegoparras/cogo/.github/workflows/.+" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
gh attestation verify oci://$IMG --repo diegoparras/cogo   # procedencia SLSA
```

**Los binarios** (en las releases por tag): cada release trae `SHA256SUMS` +
`SHA256SUMS.sig` + `SHA256SUMS.pem`, y al lado de cada binario su
`cogo-<os>-<arch>.mcpb`, el paquete para Claude Desktop, que también entra en los
checksums. Verificás el checksum firmado y después el binario:
```bash
cosign verify-blob --signature SHA256SUMS.sig --certificate SHA256SUMS.pem \
  --certificate-identity-regexp "https://github.com/diegoparras/cogo/.+" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com SHA256SUMS
sha256sum -c SHA256SUMS
```

> Esto es la respuesta honesta al falso positivo de antivirus: el binario no está
> firmado con un cert de Windows/Apple (cuesta plata), pero **sí** con Sigstore,
> que es verificable por cualquiera y prueba el origen.
