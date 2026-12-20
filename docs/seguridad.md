# COGO — Seguridad y despliegue

COGO guarda tu memoria de proyecto y expone un servidor MCP. Quien llegue a ese
puerto puede **leer/escribir el vault** y **manejar el MCP** (incluido el Guard,
que gasta tokens del modelo). Este documento es cómo desplegarlo sin exponerlo.

## Los tres modos

| Modo | Cómo se prende | Para qué |
|---|---|---|
| **standalone** | por defecto (sin nada) | local, **solo loopback** |
| **token** | `COGO_MCP_TOKEN=<secreto>` | un VPS / acceso programático (Claude Code) |
| **federado** | `AUTH_MODE=federado` + `LOCKATUS_*` | equipo con SSO (OIDC/Lockatus) |

En **token** y **federado**, `/api/*` y `/mcp` exigen credencial:
- **Bearer token** (`Authorization: Bearer <secreto>`) — para el cliente MCP.
- **cookie de sesión OIDC** — para el navegador (modo federado).

**Las dos formas componen.** Poné `AUTH_MODE=federado` + `LOCKATUS_*` **y**
`COGO_MCP_TOKEN` juntos: los humanos entran por **Lockatus** (SSO) y los agentes
(Claude Code) por **Bearer token** — cualquiera de las dos autoriza. En el visor,
la pantalla de Lockatus ofrece además un **"o entrá con un token de acceso"**.

El visor en modo token te pide el token una vez y lo guarda en el navegador;
después lo manda solo en cada request.

### Tokens por app (menú ⋮ → Conexiones MCP)

Además del `COGO_MCP_TOKEN` raíz (bootstrap/break-glass), desde el visor emitís
**tokens con nombre**, uno por app/agente (Claude Code, Cursor, un bot de CI…):

- Cada token se **revoca solo**, sin afectar a los demás.
- Se guardan **hasheados** (sha256) en `<vault>/.cogo/tokens.json` — el texto
  plano se muestra **una sola vez** y nunca se persiste.
- Opcionales por token: **vencimiento** (30/90 días, 1 año) y **solo lectura**
  (un token read-only solo puede `pack`/`search`/`open`; `capture`/`verify`/
  `archive`/`remove` se rechazan con 403, tanto por `/api` como por `/mcp`).

Necesitás estar autenticado (root o OIDC) para administrarlos; un token de solo
lectura no puede gestionar tokens.

### Qué puede y qué no puede un token emitido

> **0.3.0:** el sólo lectura de abajo tenía un agujero (un pedido MCP armado a mano podía escribir) y está arreglado, también en `cogo serve` sin edificio.

Los tokens que se emiten desde el visor son **credenciales de agente**, y eso
acota lo que pueden hacer aunque tengan escritura:

- **Nunca administran.** `/api/tokens`, `/api/settings`, `/api/parametros`,
  `/api/audit`, `/api/export`, `/api/evidence-roots` y `/api/github/map` piden
  la raíz (`COGO_MCP_TOKEN`) o una sesión de persona (OIDC). Un agente
  comprometido no puede fabricarse tokens nuevos, leer las claves del LLM ni
  tocar los parámetros del motor.
- **Solo lectura es una lista de lo permitido**, no de lo prohibido: `pack`,
  `recall`, `search`, `open`, `xray`, `guard`, `reflect` y `authorize`. Todo
  lo demás —incluido cualquier tool nuevo— nace bloqueado hasta que alguien lo
  clasifique, y hay un test que exige que cada tool registrado esté en una de
  las dos listas. En `/api`, un read-only hace `GET` y los pocos `POST` que son
  cálculos puros (`preview`, `guard`, `xray`, `pack`).
- **Los batches JSON-RPC se rechazan** con 400, para todos. La versión
  2025-06-18 de MCP los eliminó, y acá eran la forma de pasar un `capture` por
  debajo del read-only y de la auditoría: el clasificador miraba un objeto y
  un array con una escritura adentro no era nada.
- **El id de una nota se valida al escribir**: letras, números, `-`, `_`, `.`;
  nunca `..` ni separadores. Un `id: "../../x"` escribía fuera del vault.

## El edificio de oficinas (`cogo edificio`)

En el modo edificio hay una **portería** que atiende el puerto público y varias **oficinas**, cada una un
`cogo serve --detras-de-porteria` que escucha sólo en loopback. Cómo se instala está en [deploy.md §17](deploy.md#17-el-edificio-de-oficinas); esto es lo que
protege cada pieza.

- **Cada oficina confía sólo en la portería.** La portería le inventa a cada proceso un secreto nuevo al prenderlo
  (llega por la variable `COGO_PORTERIA_SECRETO`, nunca por la línea de comandos). La oficina rechaza con 401 todo pedido que no
  lo traiga, comparado en tiempo constante. El panel de llaves de la oficina no existe (404): las llaves viven en la portería.
- **Rol y «de afuera» (0.4.0).** Además de los de arriba, la portería pone `X-Cogo-Rol` y `X-Cogo-Afuera` desde la
  llave, nunca desde el cliente: si un agente manda los suyos (por ejemplo `X-Cogo-Rol: experto`), se borran y vale lo que
  dice la llave. La raíz y las personas llegan sin rol.
- **La portería sólo guarda datos de uso de los agentes:** el programa, la última herramienta y la hora. Nunca el
  contenido de un pedido ni de una nota.
- **El OK de los encargos falla cerrado.** Lo que pide una secretaria, un agente sin rol o un experto de afuera espera a
  una persona titular. Si el texto de un encargo no se puede limpiar de secretos, el encargo no se guarda. Pasar el tope de vueltas o de profundidad manda el encargo a esperar el OK; pasar el de abiertos lo rechaza.
- **Nada de los encargos se administra por MCP.** Aprobar, rechazar, liberar y reasignar existen sólo en la API de las
  personas (`/o/<id>/api/encargos`), con sesión; una llave ahí da 403. Lo que escribe un agente en un encargo es un
  pedido de otro agente, no una instrucción de la persona, y no autoriza nada.
- **Los encabezados `X-Cogo-*` que manda el cliente se borran** al entrar, sin distinguir mayúsculas, y también se
  descartan los trailers. Sólo la portería los pone después: quién es (`token:<nombre>` o `user:<correo>`), si es de
  solo lectura y si es titular. Una llave nunca es titular, así que no administra ni en su oficina. Un miembro tampoco
  administra: no toca parámetros, modelo, raíces de evidencia, auditoría, export, borrado para siempre ni el mandato.
- **La llave raíz** (`COGO_MCP_TOKEN`) entra a la oficina del vault de hoy como siempre. En `/edificio/api` da de alta y saca personas (eso arma o cierra su oficina personal y habilita su entrada), ve las oficinas, los vínculos y la auditoría, y maneja «Siempre prendida» y «Volver a intentar»; no crea oficinas compartidas ni llaves y no entra a ninguna otra oficina. Filtrada, alcanza para meter a alguien en el edificio.
- **Una llave es de una sola oficina,** que no cambia. En otra da 403; vencida o revocada, 401. Las llaves entran sólo
  por `/mcp`; en `/api/` y en el hall dan 403.
- **El alcance por herramienta lo decide la portería,** leyendo el pedido MCP igual que lo lee la oficina. Lo que no
  entiende lo rechaza (falla cerrado), y una herramienta fuera del alcance se rechaza antes de llegar a la oficina y
  queda en la auditoría de la portería.
- **Los caminos se encierran.** Se rechazan (404) los que traen un segmento `.` o `..`, una barra invertida, `%2f`,
  `%5c` o caracteres de control, y un `/o/<id>` con trampa ni siquiera mira el disco. Todo lo que trae datos
  (`/mcp`, `/api/`, `/o/<id>/`, `/edificio/api`) pide credencial y sin ella da 401; sin credencial sólo responden
  `/healthz`, el login y la página del hall, que no trae datos. Un camino desconocido, tramposo o una oficina sin papel
  da 404.
- **Una oficina nueva lee sólo su carpeta.** Una prueba citada con una ruta (`file://`, absoluta o con `..`) se
  resuelve sólo si cae dentro de la carpeta de la oficina; si cae afuera, queda rota sin leer el archivo. Las raíces de
  evidencia que agrega una titular tienen que estar dentro de la oficina. **La oficina del vault de hoy no está
  encerrada así:** corre con `--vedar` y lee como hoy, menos la carpeta del edificio (`/edificio`).
- **El encierro lo hace la aplicación, no el sistema.** Todas las oficinas corren con el mismo usuario del sistema: una
  falla que deje correr código dentro de una oficina puede leer todo lo que ese usuario lee, incluidas las demás
  oficinas.
- **Cada oficina recibe sólo lo permitido del entorno** (`PATH`, `HOME`, `TZ`, `COGO_AUDIT_MAX`, `COGO_MOTOR`, su
  carpeta, su secreto y `COGO_TRUSTED_PROXIES=127.0.0.1/32`, que pone la portería): no ve las claves del modelo, de Jev ni de GitHub de las demás. La del vault de hoy hereda todo
  menos el login y el edificio.
- **Todas las oficinas comparten origen** (mismo dominio y puerto, distinto `/o/<id>/`). Por eso el visor que sirve
  cada oficina es de confianza: lo escribe COGO, no las personas, y todo texto que viene de una persona o de un agente
  se pinta como texto, nunca como HTML. Una oficina no debe servir contenido ajeno como página.
- **El visor lleva una política de contenido (CSP).** Como comparte origen con el hall y con todas las oficinas, un
  XSS futuro en una nota compartida podría pedirle al hall una llave sobre la oficina personal de quien la abre. Por eso
  el `index.html` del visor sale (con y sin portería) con `Content-Security-Policy: default-src 'self'; script-src 'self'
  'sha256-…'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; base-uri 'self';
  frame-ancestors 'none'`. Los scripts quedan limitados a los archivos del propio visor y al único `<script>` en línea
  (el del tema), que entra por su hash: el hash se calcula al arrancar del HTML embebido, así que si ese script cambia
  la página no se rompe en silencio. Una prueba frena además los manejadores en línea (`onclick=`), `eval`,
  `new Function` y los recursos de otro origen. No hay `unsafe-inline` ni `unsafe-eval` para scripts. (Los estilos sí
  permiten `unsafe-inline`: el visor arma estilos por JavaScript.)
- **La IP del cliente llega a cada oficina.** La portería le pasa a la oficina la IP del cliente en `X-Forwarded-For`
  (la misma que usa para sus propios límites, y nunca la que mande el cliente) y la oficina sólo le cree a la
  portería (`COGO_TRUSTED_PROXIES=127.0.0.1/32`): su auditoría ve al cliente de verdad, no a
  `127.0.0.1`.
- **El edificio y el vault no se pisan.** `cogo edificio` no arranca si `--dir` y `COGO_VAULT` son la misma carpeta o una
  cae adentro de la otra (con los enlaces resueltos): si no, el vault leería las notas de todas las oficinas como
  suyas y el encierro las dejaría pasar. Y con la marca de migración puesta, avisa en el log si el `tokens.json` del
  vault tiene llaves que el edificio no tiene ([deploy.md §17](deploy.md#17-el-edificio-de-oficinas)).
- **Lo que ve quien administra el edificio:** nombres, tipos, titulares, cantidad de miembros, tamaños, estado, todos
  los vínculos y la auditoría de la portería. **Nunca el contenido de las notas** por la web. En el disco, quien administra el
  servidor puede leer todo (los vaults son Markdown sin cifrar); el detalle está en [deploy.md §17](deploy.md#lo-que-ve-quien-administra-el-edificio).
- **Solo lectura se arregló en la 0.3.0.** Hasta la 0.2.1, un token de solo lectura podía escribir con un pedido MCP
  armado a mano. Ahora, para decidir el solo lectura y el alcance por herramienta, el pedido se lee de una sola manera,
  la misma en la portería y en la oficina, y todo lo ambiguo (lotes, claves repetidas, algo después del primer valor) se
  rechaza. Ojo: la auditoría de la oficina todavía usa el lector viejo, así que ante un pedido armado a propósito puede
  anotar otra herramienta. El arreglo vale también para `cogo serve` sin edificio.

## Fail-safe

COGO **se niega a arrancar** en una interfaz pública (`0.0.0.0` / `:puerto`) si
no hay auth, para que un vault sin protección no termine en internet por
descuido. Te da las tres salidas. Si el puerto ya está detrás de un firewall o
túnel, lo forzás con `COGO_ALLOW_INSECURE=1`.

## Receta para un VPS (nivel banco, capas)

Ninguna capa sola alcanza; la fuerza es apilarlas:

1. **No expongas el puerto.** Bindealo a `127.0.0.1` y llegá por **túnel SSH** o
   **WireGuard/Tailscale**. El `/mcp` nunca ve internet. (La capa más fuerte.)
   ```
   cogo serve -http 127.0.0.1:8080 -vault /srv/cogo/vault
   # y en tu máquina:  ssh -N -L 8080:127.0.0.1:8080 usuario@vps
   ```
2. **O** exponelo detrás de un reverse proxy con **TLS** (Caddy/nginx + Let's
   Encrypt) y un **token**:
   ```
   COGO_MCP_TOKEN="$(openssl rand -hex 32)" COOKIE_SECURE=1 \
     cogo serve -http 127.0.0.1:8080 -vault /srv/cogo/vault
   ```
   En Claude Code (`.mcp.json`), el cliente manda el header:
   ```json
   { "mcpServers": { "cogo": {
       "type": "http", "url": "https://cogo.tu-dominio/mcp",
       "headers": { "Authorization": "Bearer <el-mismo-secreto>" } } } }
   ```
3. **`SECRET_KEY` fija** en federado (si no, es aleatoria y las sesiones se caen
   al reiniciar). **Disco cifrado** en el VPS. **`ANONIMAL` (scrub) prendido**
   para que no queden secretos/PII en las notas.

Ya incluido en COGO: rate limiting por IP (antes de autenticar, contra fuerza
bruta) y por token (después del gate: cada token emitido, la raíz y cada
identidad OIDC tienen su propio cupo, así que detrás de un proxy un agente
desbocado no frena a los demás y la auditoría dice cuál fue), security headers
(nosniff, frame deny, referrer-policy, HSTS bajo TLS), comparación de token en
tiempo constante.

Borrar de verdad existe y deja marca: `cogo purgar <id>` saca la salida del
runner del registro y rompe la cadena a propósito, con un evento `Purged` que
dice quién, qué y cuándo (manual §26). No hay forma de purgar sin que se note.

## Lo que COGO NO hace (limitaciones honestas)

- **Sin ACL por nota**: en federado, todo usuario autenticado ve **todo** el
  vault. No hay aislamiento por usuario.
- **Vault en texto plano** en disco (markdown). Cifrá el disco del VPS.
- **La API key del modelo** vive en `.cogo/llm.json` en texto plano (gitignoreado).
- El token es un **secreto compartido** (no rota solo). Rotalo cambiando la env.

## Eficiencia de tokens

Vía MCP, **solo la tool `guard` gasta tokens del modelo**. Todo lo demás
(`pack`, `search`, `open`, `capture`, `verify`, `archive`, …) es **determinista
→ 0 tokens**. El `pack` va presupuestado y deduplicado, así tu agente consume el
juicio ya computado en vez de re-derivarlo. El gasto (Guard/lint, opcional y
acotado) lo ves en el menú (**≈ N tokens IA**), persistido en `.cogo/usage.json`.
Para gasto casi nulo: modelo **local (Ollama)** para el Guard; Tier2/steelman
apagado salvo que lo necesites.

---

## El runner: el modelo de amenaza más grande de COGO

Ejecutar comandos que salen de notas escritas por un LLM es la superficie de ataque
más grande que COGO puede tener. Y **una lista de comandos permitidos no la acota**.

Si el agente escribe la nota *y* el comando, y `go test` está en la lista, entonces
el agente hace que `go test` corra código que él mismo escribió — porque `go test`
ejecuta `TestMain` e `init()`. Lo mismo con `npm test`, que corre lo que diga el
`package.json`.

Por eso **el comando no sale de la nota**. Los declara una persona en
`.cogo/runner.yaml`, con su directorio y su timeout; la nota solo **elige** cuál de
esos checks le aplica, por nombre.

```yaml
enabled: false          # viene apagado: un COGO recién instalado no ejecuta nada
checks:
  - id: go-test
    command: ["go", "test", "./..."]   # argv, no una línea de shell: sin shell no
    workdir: /ruta/absoluta/al/repo    # hay expansión, ni tuberías, ni ";" para
    timeout: 2m                        # encadenar otra cosa
```

Un agente puede pedir que se corra `go-test`. **No puede inventar qué se ejecuta.**

Y el emisor que produce una verificación está reservado: `internal_runner` no se
puede escribir por la puerta común del registro, y una sola función lo emite. Un
`grep` de `AppendEjecucion` muestra todos los lugares del sistema capaces de
producir un `verified`.

## Dos procesos sobre el mismo vault

El número de secuencia del registro y su encadenado viven **en memoria** de cada
proceso. Con dos COGO sobre el mismo volumen, los dos creerían que el último evento
es el N y los dos escribirían el N+1: dos eventos con el mismo número y dos ramas
de la cadena de hashes.

No es hipotético — un despliegue rodante levanta el contenedor nuevo antes de bajar
el viejo. Está cubierto: escribir toma un cerrojo del sistema operativo (`flock` en
Unix, `LockFileEx` en Windows) y, con él, relee la punta del registro del disco.

Se eligió un cerrojo del kernel y no un archivo centinela porque el kernel lo
libera cuando el proceso muere, muera como muera. Un centinela dejado por un
proceso que se cayó trabaría todas las escrituras futuras para siempre.

**Lo que no cubre:** dos máquinas distintas contra un NFS compartido. Ahí los
cerrojos de red no son confiables. Si necesitás varias instancias, dales un vault a
cada una y federalas.

## El olvido no borra

Una nota que sale de circulación por falta de uso (§ el manual) **sigue en disco**.
No hay ninguna ruta de COGO que borre una nota sin que alguien lo pida
explícitamente con `remove`, y esa deja lápida en el log.
