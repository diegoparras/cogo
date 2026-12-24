# COGO — el manual

> La memoria de tu proyecto, con un color de confianza que COGO calcula solo y que
> nadie —ni vos, ni un agente— puede escribir a mano.

---

## Cómo leer esto

Está escrito para tres personas distintas y **no hace falta leerlo entero**.

| Si sos… | Empezá en | Y si te enganchás |
|---|---|---|
| **alguien que nunca usó esto** | Partes I y II — el problema y los cinco minutos | la Parte V, el visor |
| **alguien que ya usa agentes de código** | Partes III y IV — las notas y las 18 herramientas | las radiografías ([`radiografias.md`](radiografias.md)) |
| **alguien que quiere saber si esto es serio** | Parte VI — el retículo, el punto fijo, las invariantes | la Parte IX, lo que no hace |

Un pedido: si sos del tercer grupo, no te saltees la **Parte IX**. Es la que dice
qué no funciona todavía, y es la mitad de por qué se puede confiar en el resto.

---
---

# PARTE I · POR QUÉ EXISTE

## 1. El problema, con un caso concreto

Es martes. Le pedís a tu agente que agregue un endpoint. Lee el repositorio,
encuentra que hay un pool de conexiones, y te dice:

> *"Voy a usar el pool existente. Aguanta 200 conexiones concurrentes."*

Decís "dale". Funciona. Seguís.

**Tres semanas después**, otro agente —u otra sesión del mismo— toma una decisión
de arquitectura apoyándose en que el pool aguanta 200. Nadie lo midió nunca. El
número salió de un comentario en el código, escrito por alguien que ya no está,
sobre una versión del pool que se cambió en abril.

Nada de esto es un error del modelo. El agente hizo bien su trabajo: leyó, dedujo,
propuso. El problema es que **no había forma de distinguir eso de un hecho
medido**, y tres semanas después ya nadie puede saber cuál era cuál.

Eso pasa hoy sin excepción, y tiene tres formas:

**Lo que sabés se pierde.** Termina la sesión y se va. Mañana explicás todo de
nuevo. Un `CLAUDE.md` ayuda, pero lo mantenés a mano y envejece sin avisar.

**Lo que se guarda no dice cuánto vale.** Una nota que dice "el pool aguanta 200"
se lee igual venga de un test que corrió o de una deducción de un modelo a las
tres de la mañana.

**Lo que el agente decidió se lee como lo que vos decidiste.** El agente propone
Fastify, decís "ok", el agente registra *"se decidió usar Fastify"*. Mañana lo lee
como un hecho establecido del proyecto y construye encima. En cada vuelta, una
opinión se lava en hecho.

## 2. Qué hace COGO

COGO guarda **afirmaciones verificables**, no archivos. Cada una con un color que
COGO calcula a partir de su evidencia:

```
🟢 verde     evidencia observada, check pasado, fresca, sin contradicciones
🟡 amarillo  probable: evidencia reportada, o el check no corrió, o venció
🔴 rojo      no confiable: sin evidencia, cita rota o contradicción abierta
```

Y una regla, de la que sale todo lo demás:

> ### Nadie escribe el color. COGO lo computa.
>
> Ni vos, ni un agente, ni editando el archivo a mano. El color es una **función**
> de la evidencia, la frescura, las dependencias y las contradicciones. Si querés
> que algo sea verde no hay forma de pedirlo: hay que darle con qué.

Eso separa a COGO de un archivo de notas con etiquetas. En un archivo de notas,
"importante" es una palabra que alguien escribió. Acá el color es una conclusión.

## 3. Lo que se gana

Un agente conectado a COGO recibe el contexto **ya juzgado**. En vez de leer medio
repositorio para reconstruir qué se decidió y qué se probó, pide un `pack`:

```markdown
# Context pack — "pool de conexiones"
> 3 verified · 1 probable · 1 assumptions · ~420 tokens
> _~420 tokens vs ~3100 leyendo estas notas enteras — 86% menos._

## Supported — evidence holds; check the attestation before acting on it
### pool-limite-200 · architecture
El pool satura a las 200 conexiones concurrentes.
- check: k6 run pool.js → p95 < 400ms · executed

## Probable — likely, not certain
### pool-timeout · command
- caveat: la evidencia es reportada o razonada (tope: amarillo)

## Assumptions — DO NOT RELY
- **pool-recicla-solo**: el pool se recicla solo cada hora
  — _unverified: sin evidencia observada ni reportada_
```

Lo rojo **no viene mezclado con lo verde y rotulado**: viene físicamente separado,
en una sección que dice "no te apoyes en esto". Un agente que lee eso no puede
confundirse sin desobedecer.

---
---

# PARTE II · EN CINCO MINUTOS

## 4. Instalarlo

**Con Docker** (recomendado):

```bash
docker run -d --name cogo -p 8080:8080 \
  -v cogo-vault:/vault \
  -e COGO_MCP_TOKEN=poné-un-token-largo-acá \
  ghcr.io/diegoparras/cogo:latest
```

**Un binario suelto**, sin dependencias — la imagen entera pesa 16 MB porque
adentro no hay nada más que el binario:

```bash
go install github.com/diegoparras/cogo/cmd/cogo@latest
cogo init ~/mi-vault
cogo serve -vault ~/mi-vault -http 127.0.0.1:8080
```

Abrí `http://127.0.0.1:8080`. En loopback no pide token; en cualquier otra
interfaz **se niega a arrancar** sin autenticación (§34).

## 5. Conectar tu agente

COGO habla **MCP**, así que lo entienden Claude Code, Codex, Cursor, Gemini CLI y
cualquier cliente que soporte el protocolo.

Visor → menú → **Conexiones MCP** → *nuevo token* → copiás el bloque y lo pegás en
la configuración de tu cliente:

```json
{ "mcpServers": { "cogo": {
    "type": "http",
    "url": "https://tu-cogo/mcp",
    "headers": { "Authorization": "Bearer cogo_..." } } } }
```

Y `cogo agents` genera el `AGENTS.md` / `CLAUDE.md` que le enseña a tu agente el
protocolo: cuándo pedir contexto, cuándo capturar, y por qué no debe escribir
colores.

### Que lo llame solo

Un protocolo escrito en un `.md` es un pedido a un modelo. Un agente que se lo
saltea no falla ruidosamente: COGO simplemente no participa. Con Claude Code
se puede hacer que sea el **entorno** el que llama:

```bash
cogo install --http https://tu-cogo/mcp --token cogo_... --hooks --project tienda
```

Eso escribe `.claude/settings.local.json` con dos hooks: al empezar la sesión,
`cogo hook session-start` mete el pack del proyecto en el contexto; y antes de
cada `Bash`, `Edit` o `Write`, `cogo hook pre-tool` mira qué está por correr.
Si el texto delata una acción **costosa o irreversible** (`rm -rf`, `drop
table`, `terraform apply`, `git push --force`…), le pide a COGO que la
autorice con `find_support: true` — COGO busca solo las notas que hablan de
eso. Un `ls` no consulta a nadie: el hook es una puerta sobre lo peligroso
conocido, no un juez de lo desconocido. `--minima reversible` baja la vara
hasta las ediciones.

**Si no alcanza, decidís vos.** COGO no frena a ciegas: Claude Code te muestra
el diálogo de permiso con el motivo y el número de recibo, y lo aprobás o lo
rechazás ahí. Cada pregunta queda en `.cogo/decisiones.jsonl`, atada a su
recibo, como `pendiente`. Si la herramienta corre, el hook `post-tool` la ve
pasar con el mismo id y la decisión queda `aprobada`, con quién la aprobó.
Un rechazo no dispara ningún hook, así que lo que no se aprobó en media hora
queda `vencida`; ninguna vencida o rechazada vuelve a aprobada. En una corrida
sin nadie mirando, `--sin-preguntar` vuelve al bloqueo duro: el hook sale con
código 2 y el veredicto es lo que lee el modelo.

Si COGO no responde, el hook **falla abierto** y lo dice: un hook que bloquea
todo cuando el servidor está caído se apaga a mano en cinco minutos.

**Con Codex**, lo mismo con `-agent codex`:

```bash
cogo install -agent codex --http https://tu-cogo/mcp --token cogo_... --hooks --project tienda
```

Escribe `.codex/config.toml` con la conexión MCP y `.codex/hooks.json` con los
mismos dos hooks. Codex manda las ediciones como un parche (`apply_patch`):
COGO lee qué archivos toca y qué les hace, así que borrar una migración se
juzga como un borrado. Ninguno de los dos archivos lleva el token, porque
viven en el repo: Codex lo lee de la variable `COGO_TOKEN`, que tenés que
definir en el entorno desde donde lo arrancás. Codex carga los hooks de un
proyecto recién cuando confiás en él y revisás el hook. Codex no sabe
preguntar: un hook que le contesta `ask` se marca como fallido y la acción
sigue. Por eso ahí COGO frena lo que no autoriza.

**Con Cursor**, con `-agent cursor`:

```bash
cogo install -agent cursor --http https://tu-cogo/mcp --token cogo_... --hooks --project tienda
```

Escribe `.cursor/mcp.json`, que pide el token como `${env:COGO_TOKEN}`, y
`.cursor/hooks.json` con tres hooks: `sessionStart` mete el pack,
`beforeShellExecution` mira los comandos y `preToolUse` mira las escrituras y
los borrados de archivos. Cursor no lee códigos de salida sino un JSON, y
bloquea la acción si un hook de permiso no lo contesta bien, así que estos
hooks corren con `-formato cursor` y contestan siempre un JSON, también
cuando COGO no responde. En los comandos de shell, lo que COGO no autoriza te
lo pregunta; en las ediciones frena, porque Cursor todavía no respeta la
pregunta ahí. Cursor no manda un id que cruzar con lo que se ejecutó, así que
sus preguntas quedan pendientes hasta vencer. Los campos que manda Cursor al escribir y
borrar archivos no están documentados: COGO acepta `file_path`, `path` y
`target_file`.

**Con el plugin de Claude Code**, una línea:

```
/plugin install cogo --marketplace diegoparras/cogo
```

El repo de COGO es su propio marketplace, y el plugin trae todo junto: el
servidor MCP, los hooks en modo MCP de abajo y un skill con este protocolo.
Al habilitarlo pide la dirección de tu COGO y un token, que queda guardado en
el almacén seguro del sistema y no en `settings.json`. En la máquina no hace
falta el binario. El skill y los hooks del plugin se generan desde el mismo
código que `cogo agents` y `cogo install`, y un test falla si quedan viejos.

**Con Claude Desktop**, un clic: cada release trae un `cogo-<os>-<arch>.mcpb`,
el formato de MCP Bundles, con el binario adentro. Lo abrís, elegís la carpeta
del vault, y Claude Desktop corre COGO en tu máquina por stdio. Si querés armar
uno a partir de un binario propio:

```bash
cogo mcpb -binario ./cogo -os linux -arch amd64 -version 0.2.0 -o cogo-linux-amd64.mcpb
```

La lista de tools del manifiesto sale del propio servidor, y un test valida el
manifiesto contra el esquema oficial.

**Sin el binario en la máquina.** Con un COGO hosteado, `--via-mcp` escribe
hooks que llaman directo a las tools del servidor MCP, en vez de correr
`cogo hook`:

```bash
cogo install --http https://tu-cogo/mcp --token cogo_... --hooks --via-mcp --project tienda
cogo install -agent codex --http https://tu-cogo/mcp --token cogo_... --hooks --via-mcp --project tienda
```

Antes de cada `Bash` o edición, el harness llama a `authorize` con los campos
`hook_*`, y COGO decide igual que `cogo hook pre-tool` y contesta el JSON del
hook. En Claude Code, después de cada una también le avisa a COGO que corrió,
para asentar lo que aprobaste: es un pedido al servidor por herramienta. Después de compactar, de retomar o de limpiar la sesión, llama a
`recall`, que re-ancla el mandato y las restricciones verdes. Al arrancar, los
hooks de este tipo se saltean porque los servidores todavía no están
conectados: el pack inicial lo pide el agente, como dice su `AGENTS.md`.
Necesita Claude Code 2.1.118 o Codex 0.148 en adelante. Cursor no tiene hooks
que llamen a una tool, así que ahí siguen los de comando.

## 6. Tu primera nota

Desde el visor: **+ Nueva nota**. Desde un agente: `capture`. Lo mínimo:

```yaml
type: architecture
project: tienda
evidence:
  - kind: command_output
    ref: "k6 run pool.js → p95=312ms (2026-08-04)"
check:
  test: "k6 p95 del pool < 400ms"
```
```markdown
## Claim
El pool satura a las 200 conexiones concurrentes.
```

Mientras escribís, el visor te muestra **el color en vivo** y por qué. Si le sacás
la evidencia se pone roja delante tuyo. Es la forma más rápida de entender la
regla: no se discute con el semáforo, se le da con qué.

---
---

# PARTE III · LA MEMORIA

## 6b. Arranque en frío

Un vault vacío no sirve para nada, y llenarlo a mano lleva meses. Pero ningún
proyecto arranca de cero: tiene un `README` que dice cómo se despliega, un
`CLAUDE.md` que dice qué no tocar, ADRs que dicen qué se decidió. Eso ya es
memoria; lo que no tiene es color.

```bash
cogo importar ~/repos/tienda -project tienda -dry    # qué crearía
cogo importar ~/repos/tienda -project tienda         # crearlo
```

Lee `CLAUDE.md`, `AGENTS.md`, `README.md`, `docs/**/*.md` y las carpetas de
ADRs, parte cada archivo por sus `##` y `###`, y cada sección que afirme algo
se vuelve una nota. **Con la honestidad que corresponde:** todo nace
amarillo —`asserted`, sin criterio de verificación— con `origin: instrument`
(nadie lo decidió acá: se leyó) y con la única evidencia que de verdad tiene:
el archivo y la línea de donde salió.

Eso último es lo que lo vuelve útil desde el primer día. La cita queda
**anclada** por la materialidad (§24): si alguien edita justo esa sección del
documento, la nota se entera y avisa; si edita otra sección del mismo archivo,
no. Un documento que nadie verificó, pero que ya no puede envejecer en
silencio.

El tipo de cada nota sale de una heurística por palabras ("decidimos" →
`decision`, "nunca" → `constraint`, "pasos" → `runbook`, un bloque de un solo
comando → `command`); lo que no reconoce es `architecture`, que describe y no
exige. Con Jev activo (§27b), el tipo y el "¿esto afirma algo?" los juzga él.
Importar dos veces no duplica: una nota que ya existe no se pisa nunca. Y
ninguna sección con un secreto entra: es la misma regla que `capture`.

### La memoria que el agente ya tiene

Claude Code y Codex guardan lo que aprenden en archivos locales. Esa memoria
ya se usa en cada sesión, pero sin color: el agente la lee como si todo fuera
igual de cierto, lo de ayer y lo de hace un año. COGO no compite con ella: le
pone el semáforo.

```bash
cogo importar ~/repos/tienda -project tienda -memoria claude         # la de Claude Code
cogo importar ~/repos/tienda -project tienda -memoria claude,codex   # y la de Codex
```

- **Claude Code** guarda una carpeta por repo en `~/.claude/projects/`, con un
  archivo por memoria. COGO encuentra la del repo que le pasás, o la que digas
  con `-claude-dir` si la moviste con `autoMemoryDirectory`. Cada archivo es
  una nota: el `description` es la afirmación, el índice `MEMORY.md` no entra,
  y el tipo de memoria decide el de la nota. Una corrección o una preferencia
  (`feedback`, `user`) es una `constraint`; lo que pasa en el proyecto
  (`project`) es una `decision`; una referencia es `architecture`.
- **Codex** guarda una sola memoria por máquina, no por repo, en
  `~/.codex/memories` o `memories_v2`, o donde diga `-codex-home`. Entran el
  resumen y el consolidado, partidos por secciones; lo crudo y los resúmenes por
  sesión son pasos intermedios y no entran. Como no es de un repo, conviene
  mirar con `-dry` qué entra antes de crearlo.

Todo entra amarillo y anclado al archivo de la memoria, aunque viva fuera del
repo. Lo que lo hace distinto de importar un documento es la fecha: la vigencia
corre desde que la memoria se escribió, no desde que se importó. Una memoria de
proyecto de hace un año vence sola y deja de respaldar nada. Y si el agente
reescribe una memoria después, la nota deriva y avisa: la versión vieja ya no
se puede dar por buena en silencio.

## 7. Anatomía de una nota

Un archivo Markdown con frontmatter YAML. Nada propietario: se lee con `cat`, se
versiona con git, se edita con cualquier editor.

```yaml
---
id: tienda-checkout-400ms      # estable; si lo omitís se deriva del claim
type: constraint               # §8
project: tienda                # partición: filtrá SIEMPRE por proyecto
evidence:
  - kind: test_result
    ref: "k6 run checkout.js → p95=312ms"
    hash: 9f3a2b…              # línea base para detectar deriva (§24)
    anchor: c41d8f…            # huella de la REGIÓN citada (§24)
check:
  test: "k6 p95 del checkout < 400ms"
  status: passed
  attested: executed           # declarado vs ejecutado (§22)
  attested_by: internal_runner
last_verified: "2026-08-04"
depends_on: [tienda-cache-redis]
origin: human                  # quién lo decidió (§25)
scope: { os: linux }           # dónde vale
pinned: false                  # nunca se olvida (§26)

# ---- computed by COGO · do not edit ----
confidence: green
stale_at: "2027-08-04"
color_reason: "evidencia observada, check pasado, fresca, dependencias verdes"
---

## Claim
El checkout **no puede superar los 400 ms en p95**.
```

Todo lo de arriba de la línea lo escribe una persona o un agente. Todo lo de abajo
lo calcula COGO **en cada lectura**: si editás el `confidence` a mano, se pisa solo.

### Qué hace buena a una nota

- **Un claim que se pueda contradecir.** Si no se puede contradecir no es una
  nota, es una impresión.
- **Evidencia real**: un archivo con su línea, un comando con su salida, un log
  con su hora. No "según recuerdo".
- **El check mínimo**: el test más chico que la probaría. Si no se te ocurre
  ninguno, probablemente sea una opinión.

## 8. Los ocho tipos

| Tipo | Qué guarda | Fresca por |
|---|---|---|
| `constraint` | lo que no puede dejar de cumplirse | 365 días |
| `decision` | qué se resolvió hacer, y por qué | 180 |
| `architecture` | cómo está armado el sistema | 180 |
| `runbook` | cómo se hace tal cosa | 90 |
| `bug` | un error encontrado y su estado | 60 |
| `command` | el comando exacto | 30 |
| `mistake` | un error del que se aprendió | no vence |
| `gap` | **algo que el proyecto NO sabe** | no vence |

Dos merecen párrafo aparte.

**`mistake`** no se gradúa por confianza: no afirma cómo es el mundo, registra algo
que pasó. Ponerle color sería calificar un recuerdo.

**`gap`** es lo único de COGO que ninguna otra herramienta de memoria hace (§14).

## 9. La evidencia y su fuerza

El tipo de evidencia **pone un techo** al color. No importa cuánto se haya
verificado el check: sin evidencia observada no hay verde.

| Fuerza | Tipos | Techo |
|---|---|---|
| **observada** | `direct_log`, `command_output`, `test_result`, `file_read` | verde |
| **reportada** | `doc`, `testimony` | amarillo |
| **razonada** | `inference` | amarillo |
| **ninguna** | `hypothesis`, `absence`, o sin `ref` | rojo |

### Cómo citar, de menos a más fuerte

```
src/checkout.go:42                            ruta local
github://owner/repo@main/src/checkout.go:42   del repositorio  ← preferida
artifact://<sha256>                           artefacto guardado por COGO
```

- **Ruta local**: se resuelve contra la raíz del proyecto. En una instancia
  hosteada no hay copia de trabajo, así que la cita queda sin verificar.
- **`github://`**: COGO baja el archivo por la API, confirma que existe y guarda el
  SHA del blob. Si citás una **rama** y el archivo cambia, la nota **cae sola**
  pidiendo revisión; si citás un **commit fijo**, la cita es inmutable.
- **`artifact://`**: para lo que hoy se pierde — la salida completa del comando que
  falló, el CSV que prueba un conteo. Lo guardás con `stash` y citás la referencia
  que te devuelve. **La clave ES el hash del contenido**, así que la referencia
  misma prueba que nadie lo editó.

> ⚠️ Nunca guardes credenciales en una nota ni en un artefacto. COGO escanea antes
> de escribir y **se niega** si detecta algo que parece una clave: un artefacto
> guardado por su hash no se puede borrar de la historia.

## 10. Los tres colores, en detalle

COGO evalúa de arriba hacia abajo. **La primera cláusula que fuerza un color
gana**, y queda registrada en `color_reason` — por eso cualquier color se puede
discutir.

**Rojo** si: hay una contradicción abierta que la toca · depende de una nota roja ·
no tiene evidencia que cuente · la cita no resuelve · pasó el **doble** de su
ventana de frescura.

**Amarillo** si: cambió lo que la nota citaba · la evidencia es reportada o
razonada · el check no pasó · venció su ventana · depende de una amarilla.

**Verde** solo si no pasa nada de lo anterior.

### El estado de vida es OTRO eje

Archivar una nota **nunca cambia su color**. Son preguntas distintas: el color dice
cuánto la respalda la evidencia, el estado dice si sigue en circulación.

```
activa · archivada · retractada · reemplazada (por `supersedes`)
```

## 11. El pack: lo que realmente ve un agente

`pack` no es "una búsqueda". Es un **digesto presupuestado y ordenado por
confianza**:

1. Toma las notas relevantes (BM25, o por significado si hay embeddings).
2. Las ordena por confianza primero, relevancia después.
3. Corta al presupuesto **de forma monótona**: si se dejó afuera una verde por
   presupuesto, no entra ninguna amarilla. Nunca se gasta el presupuesto en algo
   menos confiable mientras algo más confiable quedó afuera.
4. Renderiza en secciones separadas, con lo rojo aislado.

Y le dice al agente lo que le ahorró.

---
---

# PARTE IV · LAS 18 HERRAMIENTAS

Agrupadas por el momento en que se usan.

## 12. El ciclo normal

**`pack(query, project, token_budget, env)`** — contexto coloreado sobre un tema.
Lo primero, siempre. `env` describe el entorno del agente (`{"os":"linux"}`) para
que COGO marque las notas cuyo alcance no coincide.

**`authorize(action, class?, notes[])`** — *"¿lo que sé alcanza para lo que voy a
hacer?"*. Antes de cualquier acción que cambie algo fuera de la propia respuesta.
Es la herramienta que puede decir que no (§27).

**`capture(type, body, evidence[], check_test, origin, scope, …)`** — guardar un
hallazgo. **Nunca se pasa el color.**

**`verify(id)`** — declarar que el check pasa, con fecha de hoy. Queda registrado
como **declaración**, con la identidad de quien la hizo. Solo el runner interno
produce `executed`.

**`search(query, project)`** — ids, colores y una línea por nota. Nunca cuerpos: la
salida acotada es lo que mantiene barato el contexto.

**`open(id)`** — una nota entera con su color recalculado.

## 13. Arranque y cierre de sesión

**`recall(project, since)`** — re-anclarse. Sin argumentos devuelve **el mandato del
usuario** (sus líneas rojas) y las decisiones verdes vigentes, más un cursor. Se
llama al empezar, **después de una compactación de contexto** —que es cuando se
pierden las restricciones sin que nadie se dé cuenta— y con `since:` para recibir
solo lo que cambió.

**`reflect(summary)`** — al terminar una tarea, un resumen de qué se hizo y
verificó. Si hay un modelo configurado, COGO **propone** notas graduadas que valdría
la pena capturar. Propone: no escribe.

## 14. Decir que no se sabe

**`gap(question, blocks[], cost_to_resolve, attempted[])`**

De todo lo que hay en COGO, esto es lo que ninguna otra herramienta de memoria
hace: **modelar la ausencia de conocimiento**.

Sin esto, un agente no puede distinguir un tema que nadie investigó de un tema que
no existe. Las dos ausencias se ven igual: silencio.

> ### Una brecha no es una nota sin evidencia
>
> Es la distinción que sostiene todo lo demás. Una nota roja **afirma** algo sin
> respaldo. Una brecha **no afirma nada**: declara que hay algo que no se sabe y que
> hay decisiones esperando esa respuesta.
>
> Por eso **no tiene color**. Sería tentador pintarla de roja —no hay evidencia,
> después de todo— y sería un error: la convertiría en una mala afirmación en vez de
> una buena pregunta. Queda fuera del retículo y de la propagación: ni arrastra a
> nadie ni es arrastrada.

```yaml
type: gap
question: ¿El pool se satura bajo carga sostenida?
blocks: [migrar-db, subir-replicas]
cost_to_resolve: medio
attempted:
  - se miró el dashboard: no satura en horario normal, pero nunca se probó con carga real
```

En el pack aparecen **últimas y en su propia sección**:

```
## Open questions — nobody knows this yet; do not guess
### pool-satura
**¿El pool se satura bajo carga sostenida?**
- blocks 2 decision(s): migrar-db, subir-replicas
- cost to resolve: medio
- already tried: se miró el dashboard: no satura en horario normal…
```

El orden de la lista es una heurística del valor de la información: **primero lo que
destraba más decisiones** y, a igualdad, lo más barato de averiguar. Alcanza con
contar; no hace falta un modelo bayesiano.

Y `attempted` es lo que evita que tres personas distintas choquen contra la misma
pared.

La descripción que ve el agente termina con la línea que más importa: *"si estás por
adivinar, registrá la brecha"*.

## 15. Ciclo de vida y coordinación

**`archive(id)`** — guardarla sin borrarla: sale del grafo, del pack y de la
búsqueda, sigue en disco. **Nunca cambia el color.**

**`restore(id)`** — traerla de vuelta.

**`remove(id)`** — borrar de verdad. Solo para basura genuina (proyecto equivocado,
secreto filtrado, duplicado). Deja una lápida en el log.

**`stash(content, kind)`** — guardar un artefacto por su hash y recibir el
`artifact://<sha256>` para citarlo.

**`lease(name, ttl, holder)`** — coordinarse con otros agentes sobre un vault
compartido: un permiso acotado en el tiempo antes de un trabajo riesgoso y no
idempotente (una migración, un deploy). **Expira solo**, así que un agente que se
cuelga no traba el vault para siempre. Es *advisory*, como git: COGO no lo impide
a nivel sistema de archivos. Lo que sí hace es rechazar el `authorize` de una
acción que nombre un permiso ajeno — ver §15b.

## 15b. Dos máquinas, dos agentes, un vault

Este es el escenario para el que COGO existe y el que más cuesta ver: **la sesión
de Claude en tu notebook y la sesión de Claude en el servidor de la oficina son
dos procesos que no se conocen.** No comparten contexto, no comparten ventana, no
se pueden hablar. Comparten una sola cosa: el vault.

Compartir memoria, sin embargo, **no es coordinarse**. Durante mucho tiempo COGO
hizo lo primero y no lo segundo, y el agujero era exactamente este:

> El agente A está corriendo una migración. El agente B pide contexto sobre la
> base. Recibe un pack impecable —notas verdes, evidencia fresca, todo bien— y
> **no se entera de nada**, porque la respuesta contestó exactamente lo que le
> preguntaron.

Los permisos ya existían, pero eran una isla: un agente solo se enteraba de que
otro había tomado uno **si preguntaba**. Nadie pregunta por algo que no sabe que
existe.

### Por qué COGO no puede llamarte

MCP es pregunta y respuesta. El servidor no tiene forma de hablar si no le
hablan, y no hay ningún mecanismo para interrumpir a un agente en la mitad de un
turno. Nada de lo que sigue es "notificaciones push", porque no se pueden hacer.

**Y no hacen falta.** El protocolo de COGO ya obliga a llamar *antes* de actuar:
`pack` primero, `authorize` antes de tocar nada. Esos llamados son el canal. COGO
no interrumpe: **contesta más de lo que le preguntaron**, y el aviso llega
exactamente en el momento en que es accionable.

### Las tres piezas

**1 · Presencia.** COGO sabe quién está conectado porque cada llamada
autenticada deja una línea en `.cogo/audit.jsonl`: quién, cuándo, qué
herramienta, y **sobre qué nota o proyecto**. De ahí sale la lista de agentes
activos en los últimos *N* minutos, con qué están tocando.

Sale de ahí y **deliberadamente no del registro de eventos**, aunque el registro
tenga un campo `emitter`: ese campo es un *rol* —"sembrado", el runner, quien
atestiguó un check— y no la sesión que está conectada ahora. Usarlo daría una
lista de agentes llamados "sembrado", que es peor que no dar ninguna.

**2 · El aviso que viaja colgado.** Cuando hay algo que decir, `pack` y
`authorize` agregan al final de su respuesta un bloque que nombra al otro agente,
qué está haciendo, sobre qué, y qué permisos tiene tomados.

La regla que lo hace útil es cuándo **no** aparece: si no hay nadie más, o si el
otro trabaja en otro proyecto, o si el único permiso vigente es el tuyo, el
bloque no sale. *Un aviso que aparece siempre es un aviso que nadie lee.*

**3 · El bloqueo.** `authorize` siempre preguntó *"¿te alcanza lo que sabés?"*.
Ahora pregunta también ***"¿ya lo está haciendo otro?"***, y las dos respuestas
tienen que ser sí. Si la acción que declarás **nombra** un permiso que tiene otro
agente, la autorización se **rechaza**:

```
NOT AUTHORIZED — …

BLOCKED BY ANOTHER AGENT — maquina-B holds the lease `migrar-db` until
2026-08-06T19:40:00Z, and your action names it. They said: moviendo la tabla usuarios
This is not about your evidence: verifying more will not unblock it.
```

Es el único rechazo de COGO que **no habla de evidencia**, y por eso va en su
propio campo: verificar mejor no lo destraba. Se destraba esperando, o hablando
con el humano.

El criterio es una **coincidencia de nombre**, no una inferencia: si alguien tomó
`migrar-db` y tu acción dice "migrar-db", eso no es una sospecha, es la misma
cosa. Un criterio más flojo produciría bloqueos falsos, y **un bloqueo falso en
una herramienta de seguridad se paga con que la apaguen**.

### Lo que no ve

Solo lo que pasa por HTTP con un token identificado. Dos procesos locales por
stdio sobre el mismo vault no se ven acá —no dejan auditoría— y a esos los cubre
otra capa: el cerrojo de archivo del registro, que impide que dos procesos se
pisen los números de secuencia.

Tampoco ve a un agente que decide no usar COGO. Nada de esto es una barrera de
sistema operativo: es un acuerdo, con la diferencia de que ahora el acuerdo se
ve, se registra, y en el caso del permiso, se hace cumplir sobre el `authorize`.

### Las perillas

| parámetro | qué hace |
|---|---|
| `coordinacion.ventana_minutos` | hasta cuándo cuenta como "ahora mismo" (30 por defecto; **0 lo apaga**) |
| `coordinacion.bloquear_por_permiso` | si el choque **rechaza** o solo avisa (encendido por defecto) |

Y en la sala de guerra, el panel **"Quién más está acá"** muestra lo mismo para
el humano: agentes activos, qué tocan, permisos vigentes, y —la señal que
anticipa la colisión— **cuántos están escribiendo sin haber tomado ningún
permiso**. Porque el bloqueo solo actúa si alguien tomó algo: si nadie tomó nada,
nadie va a frenar a nadie.

### Huellas: la memoria de otra aplicación

Con `huella` y `estado`, una aplicación que tiene su propia memoria deja un id, una fecha, un origen y un tipo por recuerdo,
nunca el texto, y pregunta de qué color está cada uno. Verde pide que lo haya dicho la persona y que la prueba se haya
comprobado; rojo, que lo hayan contradicho o que ya no exista. No son notas ni aparecen en el `pack`. Cómo se conecta la
prueba y el contrato completo: [deploy.md](deploy.md#huellas-la-memoria-de-otra-aplicación-050).

## 16. Las dos radiografías

**`guard(transcript)`** y **`xray(answer)`** son la otra mitad de COGO y tienen su
propio documento: [`radiografias.md`](radiografias.md).

---
---

# PARTE V · EL VISOR

## 17. Las pestañas

**Vault** — todas las notas con su color, cuándo se verificaron y cuándo vencen.
Filtros por proyecto, autor y rango de fechas; paginador; click para editar.

Las etiquetas de cada tarjeta son deliberadamente pocas. La regla: una etiqueta que
aparece en el 84% de las tarjetas enseña a **no leer las etiquetas**, así que solo
se muestra lo que varía.

- **`✓ ejecutado`** — el check lo corrió una máquina. Es raro, y es buena noticia.
- **un solo chip de estado**, el más grave: `latente` › `fijada` › `propuesta`. El
  resto está a un hover.

**Contexto** — el pack tal cual lo recibiría un agente. La forma más directa de ver
qué está consumiendo tu asistente.

**Grafo** — las dependencias entre notas con el color propagado. Ahí se ve de un
vistazo si algo verde se apoya en algo rojo.

**Vigencia** — qué está por vencer y qué venció: la cola de re-verificación.

**Revisión** — contradicciones detectadas (necesita un modelo configurado).

**Guard / Xray** — las dos radiografías.

## 18. El editor

El color se recalcula **en vivo** con su razón. Cada cita muestra si resuelve:

```
✓ resuelve       el archivo citado existe
✓ sigue igual    el archivo cambió, pero no en lo que esta nota cita
⟳ cambió         cambió justo lo que la nota cita → baja a amarillo
✗ no resuelve    el archivo no existe → esta evidencia NO cuenta
— sin chequear   COGO no puede verificarlo sin conexión
```

Los campos cambian según el tipo:

- **`decision` / `constraint`** muestran *Quién lo decidió* (§25).
- **`gap`** muestra la pregunta, qué traba, cuánto cuesta y qué se intentó — y
  **evidencia y check desaparecen**, porque una brecha no tiene qué respaldar.

## 19. Qué archivos escribe COGO

Todo vive en el vault, en texto plano:

```
mi-vault/
  *.md                     las notas
  log.md                   qué hizo cada agente, en orden
  .cogo/
    journal/YYYY-MM.jsonl  el registro de eventos (§20)
    uso.json               qué notas se consultan (§25)
    parametros.json        solo lo que difiere del default (§32)
    tokens.json            los tokens MCP, hasheados
    audit.jsonl            quién llamó a qué
    history/<id>.jsonl     cómo fue cambiando el color de cada nota
    contradictions.json    las contradicciones abiertas
    runner.yaml            los checks que este vault autoriza (§27)
    trash/                 lo borrado, por si acaso
```

Sin base de datos, sin demonio, sin cuenta. `git init` en el vault y tenés
historial completo.

---
---

# PARTE VI · CÓMO DECIDE COGO

> La parte para quien quiere saber si esto es serio.

### Y si un archivo está roto

Un `.md` con el frontmatter mal cerrado, o dos archivos con el mismo `id`, **no
tiran abajo el vault**: se saltean, el resto sigue sirviendo, y el aviso aparece
**arriba de la lista de notas** y **al final de cada pack** —porque un pack que
calla lo que no pudo leer parece completo sin serlo. Lo mismo con una cadena de
eventos rota: es el único dato que invalida a todos los demás, y por eso va en
la pantalla principal y no en una pestaña.

## 20. El color es un *meet*, no una fórmula

COGO no promedia. El color sale de combinar ejes independientes tomando **siempre
el más débil**:

```
color = meet( eje del check
            , techo por evidencia
            , frescura
            , contradicciones
            , materialidad de las citas
            , calibración del emisor      ← apagado por default
            , lo que llega por el grafo )
```

`meet` es el ínfimo de un retículo, y tiene tres propiedades que hacen que esto
funcione: es **conmutativo** (el orden de evaluación no importa), **asociativo**
(agrupar distinto da lo mismo) e **idempotente**. Hay tests para las tres.

La consecuencia práctica: **ningún eje puede subir un color**. Solo bajarlo. Un
motor así se llama de análisis *must* — afirma solo lo que puede sostener por todos
los caminos.

## 21. El registro de eventos: el recibo

El color **no se calcula del estado de la nota**: se calcula plegando un registro.

```json
{"seq":41,"valid_time":"2026-08-04T19:22:01Z","tx_time":"2026-08-04T19:22:01Z",
 "note_id":"pool-limite-200","kind":"CheckExecuted","emitter":"internal_runner",
 "guard":"ejecucion_ok","payload":{"check":"k6-pool","exit_code":0},"prev":"a41f…"}
```

Tres propiedades salen de ahí:

**Es bitemporal.** Cada evento tiene *cuándo pasó en el mundo* (`valid_time`) y
*cuándo COGO lo registró* (`tx_time`). Son distintos cuando algo se supo después, y
tenerlos separados permite preguntar "¿qué sabíamos el 3 de agosto?" sin mentir.

**Es append-only y encadenado.** El hash de cada evento incluye el del anterior:
**alterar un evento viejo invalida todos los que siguen**, y `Verificar()` lo
detecta. La sala de guerra lo muestra arriba de todo porque es el único dato que
invalida a todos los demás.

**Y dos procesos no se pisan.** Escribir toma un cerrojo del sistema operativo
(`flock` / `LockFileEx`) y, con él en la mano, relee la punta del registro. Sin eso,
un despliegue rodante —que levanta el contenedor nuevo antes de bajar el viejo—
produce dos eventos con el mismo número y dos ramas de la cadena.

## 22. La máquina de estados

Ocho estados estables, de menos a más confiable, más uno transitorio:

```
quarantined < refuted < contradicted < stale < asserted
            < check_declared < claimed_passed < verified

verifying — transitorio, fuera del retículo
```

`internal/confidence/transitions.yaml` es la **fuente única**: 9 estados, 11
eventos, 19 transiciones. El Go sale de ahí, y el generador **rompe el build** si la
tabla está mal: un estado sin rango, rangos duplicados o con huecos, una transición
a un estado inexistente, una guarda huérfana, un estado inalcanzable, un transitorio
con rango, dos transiciones con la misma guarda, o una decisión sin cubrir.

Dos cosas la separan de una máquina de estados común:

**Las guardas son nombres, no expresiones.** Se agrupan en `decisions`, y los
miembros de una decisión son mutuamente excluyentes **por construcción** — no porque
alguien se acordó de escribir el `else`.

**Los eventos negativos son techo, no salto.** Seis están marcados `degrada: true`
y el fold los aplica con `meet` en vez de transicionar. Salió de un defecto real:
abrir una contradicción sobre una nota ya refutada la **subía** de `refuted` a
`contradicted`. Registrar un problema mejoraba la nota. Los dos estados son rojos,
así que ningún test de color lo hubiera visto nunca.

### Cómo se alimenta el registro

Dos caminos, y los dos escriben eventos — nadie escribe estados:

**La siembra.** Al arrancar, cada nota que el registro no conoce se traduce a la
secuencia mínima de eventos que explica lo que hoy se ve en su archivo: hay un
criterio → `CheckDeclared`; alguien declaró que pasa → `VerifyDeclared`; el
runner lo ejecutó → `CheckExecuted`. No es su historia real —esa no se
registró— y el evento lo dice (`origen: siembra`).

**Cada escritura.** Cuando una nota se escribe —por `capture`, `verify`, el
editor o la CLI— COGO compara el archivo de antes con el de después y traduce
la diferencia: apareció o cambió el criterio → `CheckDeclared`; se declaró que
pasa, o se renovó la fecha → `VerifyDeclared`; se declaró que falla →
`FailDeclared`. Solo el eje del check se traduce, porque es el único que vive
en los eventos: la frescura, la evidencia y las contradicciones se calculan en
cada lectura y no se duplican.

Y nunca se traduce una ejecución. Cuando el archivo dice `attested: executed`
es porque el runner ya escribió sus propios eventos por la puerta reservada;
volver a emitirlos sería inventar una segunda ejecución.

Dos consecuencias que salen de la máquina, no de una regla aparte: **cambiar el
criterio de una nota verde la baja a `check_declared`** —lo declarado cubría otro
check— y **una falla declarada vale tanto como un pase declarado**: si se le cree
a la buena noticia, se le cree a la mala. Antes se sembraba como si fuera una
ejecución, y la calibración la contaba como verdad de máquina.

### La línea que importa

**Solo el runner interno puede producir `verified`.** No es una convención: el
emisor `internal_runner` está reservado, el journal **rechaza** cualquier intento de
escribirlo por la puerta común, y hay una sola función que lo emite —
`AppendEjecucion`— así que un `grep` muestra todos los lugares del sistema capaces
de producir una verificación.

Todo lo demás, por más verde que se vea, es una **declaración**.

## 22b. El sello: probar que es el mismo registro

La cadena de hashes prueba que el registro es **internamente consistente**. No
prueba nada contra quien tiene el archivo.

> Quien es dueño del vault puede regenerar el registro entero desde cero —eventos
> nuevos, hashes recalculados, cadena perfecta— y no hay forma de notarlo, porque
> no existe ningún punto de referencia fuera de su disco.

Alcanza con publicar **un hash** en algún lugar que no controles: la cabeza de la
cadena, que resume toda la historia anterior. Si el registro se reescribe, la
cabeza que sale de los eventos de hoy no coincide con la que se publicó entonces.

```bash
cogo sellar -nota "commit a1b2c3 del repo de actas"

  COGO · sello del registro
    evento:  45
    cabeza:  1fe2d4f6b5dbefcf072ec84c500fc17ca0fce05e5bc1f01b3d46b33bd9706d1e
    cuando:  2026-08-06T11:30:43Z

  Publicá ESTAS TRES LÍNEAS en algún lugar que no puedas reescribir solo.
```

Y después, en cualquier momento:

```bash
cogo sellos

  MAL  evento 45   NO COINCIDE — el evento 45 sellado el 2026-08-06 tenía la
                   cabeza 1fe2d4f6b5db… y hoy da 582d5938af7f…. El registro se
                   reescribió después de publicar este sello
```

**Dos destinos, y ninguno automático por default.** `manual` te da el sello y lo
publicás vos donde quieras — un commit firmado, un mail, un mensaje con fecha.
`https` lo manda a una URL que le des. COGO no trae un destino "que anda solo":
eso sería mandar la cabeza de tu registro al servidor de un tercero sin que lo
hayas pedido.

**Un sello que COGO se manda a sí mismo no prueba nada contra COGO.** Por eso el
destino manual no publica: imprime y te dice que lo publiques. Y el archivo local
guarda siempre **dónde** fue, porque un hash guardado al lado del registro que
resume no vale nada.

### Qué prueba y qué no

Prueba que en el momento en que se publicó, el registro era exactamente el que
produce esa cabeza. Si el lugar donde lo publicaste tiene fecha propia, prueba
además **cuándo**.

**No prueba que lo que dicen los eventos sea cierto.** Un sello es sobre la
historia, no sobre los hechos.

**Y una purga (§26) lo invalida a propósito.** `cogo purgar` reescribe los
eventos que llevaban salida del runner, así que todo sello anterior deja de
coincidir. No es un defecto: es la única forma de que borrar algo del
registro no pueda pasar inadvertido. El evento `Purged` que queda dice qué se
tocó y cuál era la cabeza anterior; el sello siguiente vuelve a cerrar la
historia desde ahí.

### Por qué no es una blockchain

COGO ya tiene la parte útil: una cadena de bloques enlazados por hash. Lo que una
blockchain agrega encima es **consenso distribuido**, que resuelve el problema de
ordenar escrituras entre partes que desconfían entre sí.

COGO no tiene esa forma: hay **un escritor por vault**, forzado por un cerrojo del
sistema operativo (§21). Comprar consenso para un solo escritor es pagar por un
problema que no se tiene — y obligaría a que COGO dependa de una red, cuando hoy
todo lo que la toca es un accesorio opcional.

Y anclaría lo equivocado: las notas **deben** ser editables y el color **debe**
recalcularse. Lo inmutable es el registro de lo que pasó, y ya lo es.

## 23. El punto fijo sobre el grafo

Las notas dependen unas de otras, y esas dependencias pueden tener ciclos. "¿Qué
color le corresponde a cada una?" no tiene respuesta obvia cuando A depende de B y B
de A.

COGO lo resuelve con el **mayor punto fijo**: arranca suponiendo que todo está
verificado y baja por una lista de trabajo hasta que nada más cambia.

Knaster-Tarski garantiza que existen el mayor y el menor. **Elegir el mayor es una
decisión semántica**, no un detalle: un ciclo de notas sanas se queda sano —nada
externo lo empuja hacia abajo— mientras que con el menor punto fijo el mismo ciclo
colapsaría a rojo. Hay un test que lo demuestra sobre el mismo grafo: lfp →
`quarantined`, gfp → `verified`.

## 24. La materialidad de las citas

Una nota cita `docker-compose.yml:164`. Alguien corre un formateador, o agrega una
línea de licencia arriba, y la nota se ponía amarilla: cambió el hash del
**archivo**. La línea 164 seguía diciendo exactamente lo mismo.

Eso no es un falso positivo inocente. **Un aviso que se dispara por cualquier cosa
entrena a la gente a ignorarlo**, y entonces, el día que el archivo cambia de verdad
justo donde la nota se apoyaba, el amarillo ya no significa nada.

Por eso el ancla no es "la línea 164": es el **texto** que estaba en la línea 164, y
COGO lo busca donde haya quedado.

| | |
|---|---|
| sigue igual, donde estaba | no importa |
| sigue igual, **en otra línea** | no importa — y dice a cuál se movió |
| difiere solo en espaciado | no importa |
| **donde citabas ahora dice otra cosa** | **importa** |
| **lo citado no está en ninguna parte** | **importa** |

Normalizar espaciado absorbe `gofmt`, `prettier` y el cambio de tabulaciones.
Ignorar comentarios **no** sería seguro —un comentario puede decir "esto está
roto"— así que se normaliza el espaciado y nada más. Y la sangría se conserva como
hecho aunque no como ancho: dos a cuatro espacios es cosmético, sacarle la sangría a
un bloque de Python no lo es.

**Lo que no se absuelve.** Relocalizar tiene una trampa: una cita de una línea que
dice `}` coincide en cualquier parte del archivo. Encontrarla no sería encontrarla,
sería adivinar — y adivinar acá significa **absolver un cambio real**. Así que una
región necesita texto propio suficiente para ser reconocible, y tiene que aparecer
**una sola vez**. De un empate no se concluye nada.

## 25. El origen: quién decidió

Un agente propone Fastify. Decís "dale". El agente captura *"se decidió usar
Fastify"*, con su autor y su evidencia. Mañana lo lee de vuelta como un hecho
establecido del proyecto.

Los ejes anteriores no lo ven: la evidencia puede ser impecable —un `file_read` del
`package.json` que el propio agente escribió— y la procedencia dice quién corrió el
check, no quién tuvo la idea.

Por eso las notas **normativas** llevan origen:

```
origin: human       lo decidió una persona
origin: agent       lo propuso el agente
origin: instrument  salió de un instrumento: nadie lo eligió, se midió
```

Solo `decision` y `constraint`. Un `bug` o un `runbook` describen cómo es el mundo,
y ahí la evidencia responde; una decisión afirma que alguien **eligió**, y **ninguna
salida de comando puede probar una elección**.

**No baja el color, y es deliberado.** Un techo obligaría a ratificar a mano cada
decisión que tome un agente, y COGO se juega en no agregar tareas: una herramienta
que pide trabajo para seguir siendo confiable termina no usándose. La etiqueta da
casi todo el valor — el que lee sabe que eso se puede revisar.

En el pack:

```
- origin: **proposed by an agent** — no human chose this; it is open to revision
```

## 26. El olvido

COGO calificaba todo lo que entraba y no sacaba nada nunca. El color aísla lo rojo
pero no lo elimina: sigue existiendo, sigue costando, sigue apareciendo. Un vault a
tres años son miles de notas, casi todas vencidas — **y lo muerto tapa a lo vivo**.

Olvidar por antigüedad habría sido el error obvio: la nota más vieja del vault puede
ser la que más se consulta. COGO puede hacerlo mejor porque sabe cosas que un
contador de fechas no. Una nota se vuelve **latente** cuando se dan **todas**:

| | Por qué |
|---|---|
| expiró | pasó el **doble** de su ventana; una apenas vencida todavía se re-verifica |
| nadie depende de ella | si algo se apoya, sacarla lo dejaría en el aire |
| nadie la consultó en 180 días | la condición que hace que esto no sea la edad |

Y **nunca** salen: las restricciones (sostienen todo lo demás), las fijadas a mano,
las que tienen una contradicción abierta (esconderla escondería el conflicto) y las
preguntas abiertas.

**Latente no es borrada.** Sigue en el vault, sigue siendo un archivo, se abre por su
id y se ve en el visor con su motivo. Lo que cambia es que deja de entrar en el pack.
La búsqueda **sí** la devuelve, marcada — buscar es cómo se la encuentra para
despertarla, y una nota que no se puede encontrar no está olvidada, está perdida.

**Y se calcula, no se escribe** — igual que el color. Nadie marca una nota como
latente: la condición se evalúa cada vez. Por eso despertar no tiene ceremonia:
consultala y deja de estar sin consultar, así que deja de serlo.

> Para que esto no fuera adivinar, COGO registra **qué notas se consultan**: las que
> entran en un pack y las que se abren por id. Aparecer en una búsqueda no cuenta —
> eso mediría coincidencias léxicas, no uso. El registro guarda su propia fecha de
> inicio, así que instalar esta versión **no vuelve latente a medio vault el primer
> día**: una nota sin registro no es una que nadie consultó, es una que nadie
> consultó *desde que se empezó a mirar*.

### Purgar: borrar de verdad

Latente no es borrada, y la papelera tampoco: vaciarla borraba el archivo de
la nota, pero el registro guarda lo que el runner **imprimió** al correr sus
checks —y ahí puede haber quedado una clave o un dato personal— y el almacén
de artefactos guarda lo que la nota citaba por hash.

```bash
cogo purgar pool-satura -motivo "salió una clave por stdout"
```

Purgar es la única operación que toca las tres cosas: borra la nota de la
papelera (una nota **viva** no se purga: primero `remove`, así borrar de
verdad son siempre dos pasos), saca `stdout`/`stderr` de todos sus eventos en
el registro dejando `purgado: true`, tira los artefactos que ya nadie cita, y
asienta un evento **`Purged`** con quién lo pidió, qué eventos se tocaron, el
motivo y la cabeza que el registro tenía antes.

**Rompe la cadena a propósito, y lo dice.** El digest de un evento incluye su
payload; reescribirlo lo cambia, y el evento siguiente guarda el digest viejo.
Se podría re-encadenar todo lo que sigue y dejar el registro perfecto —y eso
es exactamente lo que el sello (§22b) existe para detectar. Por eso no se
hace: la rotura queda, y `Verificar` la explica con nombre y fecha ("la nota
X se purgó el día D, pedido por Q") en vez de decir "alguien editó el
registro". Un sello anterior a la purga deja de coincidir, y eso es correcto:
la historia que se publicó ya no es la que hay. Los colores siguen valiendo:
el pliegue no lee la salida del runner.

El botón *vaciar* de la papelera del visor hace lo mismo, con el nombre de
quien apretó.

## 27. Cuánto respaldo pide cada acción

Hasta acá COGO dice cuánto vale cada cosa que sabe. Esa es la mitad: la otra es que
**cuánto tiene que valer depende de para qué**.

Explicar algo apoyado en una nota amarilla es aceptable. Borrar una base de datos
apoyado en la misma nota no lo es. Un solo umbral para las dos cosas pide de más en
un lado o de menos en el otro — y en la práctica termina siendo de menos, porque los
umbrales bajan hasta donde no molestan.

| Clase | Qué es | Pide por default |
|---|---|---|
| informativa | responder, explicar, resumir | `asserted` |
| reversible | editar, crear, commitear | `check_declared` |
| costosa | deploy, migración, gasto | `claimed_passed` |
| **irreversible** | borrar, publicar, enviar, force push | **`verified`** |

La última es la línea: **la única clase que exige un check ejecutado y no
declarado**. Ahí la palabra de un agente no alcanza, y todo el aparato anterior —el
runner, la procedencia, el retículo— existe para poder trazarla.

### Y la clase no la decide el agente

Porque el que quiere hacer algo es exactamente quien tiene el incentivo de
clasificarlo bajo. *"Voy a limpiar unos temporales"* puede ser un `rm -rf`.

Así que la clase se decide **dos veces** —lo que el agente declara y lo que se
infiere del texto— y **gana la más estricta**. Un agente puede subir la exigencia
sobre sí mismo; no puede bajarla.

```
authorize("limpiar unos temporales con rm -rf en la carpeta de build",
          class: "informative", notes: ["pool-limite-200"])

NOT AUTHORIZED — una acción irreversible necesita respaldo verified, y la nota
no llega
  · pool-limite-200 está en claimed_passed — el check está declarado como pasado
    pero nadie lo ejecutó: corrélo con el runner

action class: irreversible (declarada "informativa", pero el texto dice
              irreversible (borrado de archivos): manda la más estricta)

Do not proceed. Either raise the support to the required level, or tell the human
what is missing and let them decide. Reporting the block is a valid outcome;
working around it is not.
```

Y **una sola nota floja hunde el pedido**: te apoyás en el conjunto, y el conjunto
vale lo que su parte más débil.

### Y si no alcanza, decidís vos

Un NOT AUTHORIZED que solo frena deja al agente sin salida. Si el cliente MCP
sabe mostrarte un formulario, `authorize` no contesta el rechazo: te pregunta.
Ves la acción, el motivo y el número de recibo, y aceptás o no. El agente
recibe `AUTHORIZED BY THE PERSON` o `NOT AUTHORIZED — the person was asked and
did not approve it`, y la respuesta queda en `.cogo/decisiones.jsonl` como
tuya, no de COGO. Cerrar el formulario sin contestar cuenta como no aprobado.

La pregunta viaja dentro del resultado, como manda la spec de MCP del
2026-07-28, y el cliente vuelve a llamar con la respuesta. Esa vuelta la trae
el cliente, así que COGO solo la acepta si nombra una pregunta abierta sobre
la misma acción: cambiar el número de recibo no aprueba otra cosa. Por stdio
funciona también con clientes de la spec anterior. Por HTTP, un cliente de la
spec anterior no puede contestar, porque el servidor corre sin sesión desde la
cual preguntarle, y ahí `authorize` frena como siempre. Lo mismo si el cliente
no sabe mostrar formularios.

## 27b. Jev: un juez acotado como instrumento

COGO juzga el **estado** de las cosas —qué evidencia hay, si venció, si el
check se ejecutó— pero no su **sentido**. Un agente puede citar una nota verde
sobre Redis para justificar borrar la tabla de usuarios, y el autorizador,
que mira el color y no el tema, dice que sí. Es el único agujero serio que le
quedaba al motor, y no se cierra con patrones: "parecido" no es "respalda".

[Jev](https://typesafe.ai) es un modelo que **no genera texto**: contesta
preguntas acotadas —elegir entre opciones, ubicar en una escala, o dar la
probabilidad de una condición. Y entra en COGO por la regla de todo lo demás:

> **Un juicio de Jev solo puede bajar, endurecer, o proponer.** Nunca escribe un
> color, nunca salta un permiso, nunca sube nada. Si se equivoca, el error va
> para el lado cauto. Si se abstiene, o no hay clave, o el servicio no
> responde, COGO hace exactamente lo que hacía sin él.

Dónde entra:

| Lugar | Pregunta | Qué hace COGO con la respuesta |
|---|---|---|
| `authorize` | ¿el claim de esta nota da fundamento para la acción? | por debajo del umbral, la nota **no cuenta** como respaldo |
| clase de la acción | ¿informativa, reversible, costosa, irreversible o no se sabe? | un tercer voto; **manda la más estricta**, como siempre |
| cada cita | ¿este `ref` es una observación, un reporte o un razonamiento? | el nivel efectivo es el **menor** entre lo declarado y lo que Jev ve |
| cada check | si este test pasa, ¿queda establecido el claim? | si no, el criterio no cuenta: techo en `asserted` |
| `lint` | ¿estas dos notas no pueden ser ciertas a la vez? | Jev **propone**; la contradicción la abre una persona |
| Guard | un Noul por táctica de la ontología sobre el turno | señal en **amarillo**, sin cita: ve paráfrasis que el léxico no ve |
| Xray | cuánto compromiso lleva la afirmación y qué fundamento declara | la misma lattice de colores, con mejor lectura |

Lo que no hace: no toca los secretos (son patrones exactos), no decide sobre
presencia ni permisos, y **no escribe el color**.

**Cómo se enciende.** `COGO_JEV_API_KEY` en el entorno (la clave no va en el
registro de parámetros: los secretos no se editan desde un panel), y
`jev.activo` en el modo deidad. Los umbrales están ahí también, y hay que
elegirlos con notas propias: la evidencia pública sobre español es un solo
dominio.

**Lo que queda escrito.** Cada juicio va a `.cogo/jev.jsonl` tal cual vino,
con el modelo y la latencia — para mover un umbral mañana sin volver a
preguntar. Y lo que la evaluación necesita en cada pasada —el nivel de cada
cita, la pertinencia de cada check— se pregunta **por lotes antes**, y la
evaluación lee de un caché: ninguna evaluación hace una llamada HTTP.

## 27c. El recibo: qué sabía el agente cuando lo hizo

> "El agente borró la tabla a las 15:32. ¿Qué sabía en ese momento?"

Cada `authorize` deja un **recibo**: qué se pidió, quién, qué clase se le
asignó y qué respaldo pedía, qué notas se citaron y en qué estado estaban —el
final, el que decidió, y el del eje de eventos— y hasta qué evento llegaba el
registro en ese instante, con su digest. El agente recibe el id
(`receipt: r-20260923-153201-a1b2c3`) y se le pide que lo cite cuando reporta.

```bash
cogo recibos -ultimo                 # el último, con su reconstrucción
cogo recibos -accion "drop table"    # todos los que hablan de eso
cogo recibos -id r-20260923-153201-a1b2c3
```

**Reconstruir** rehace la cadena del registro desde el principio hasta el
evento del recibo y compara el digest. Si coincide, la historia hasta ahí es
la misma que entonces y los estados se vuelven a derivar exactos. Si no
coincide —o el registro ya no llega a ese evento— alguien **reescribió la
historia después de la decisión**. Es la única prueba de eso que COGO puede
dar: la cadena sola solo dice que hoy es consistente; el sello (§22b) dice
que es el mismo registro que se publicó; el recibo dice que es el mismo
registro sobre el que se **decidió**.

Lo que el recibo no prueba: que el archivo de la nota fuera el mismo. El
estado final depende de la evidencia y la frescura, que se leen del archivo
en cada evaluación. Por eso guarda los dos estados por nota, y solo promete
reconstruir el de eventos.

En la sala de guerra, el bloque **Recibos** muestra los últimos veinte con su
reconstrucción, y grita si alguno no es fiel.

### El veredicto: lo que COGO evitó

> "¿Y sirvió? ¿Cuántas veces frenó algo que había que frenar?"

COGO ya cuenta los tokens que ahorra. Ese no es el número que convence a
nadie. El que convence es: de las veces que `authorize` dijo **no**, cuántas
tenía razón. Y ese número no lo puede fabricar COGO —un bloqueo, solo, es una
molestia o un acierto, y la diferencia la sabe únicamente el humano que
estaba ahí. Por eso cada recibo admite un **veredicto**: COGO tenía razón, o
no.

```bash
cogo veredicto r-20260923-153201-a1b2c3 bien            # frenó lo que había que frenar
cogo veredicto r-20260923-153201-a1b2c3 mal -nota "era la base de pruebas"
cogo recibos -balance                                    # lo que COGO evitó
```

En la sala de guerra la tabla de recibos tiene una columna *¿tenía razón?*
con dos botones, y el bloque **Lo que COGO evitó** cruza las decisiones con
los veredictos:

| casilla | qué es |
|---|---|
| bloqueos acertados | COGO frenó y el humano confirmó: **esto es lo que COGO evitó** |
| bloqueos de más | COGO frenó y no debía: el costo de tenerlo |
| permisos acertados | dejó pasar, y estaba bien |
| permisos de más | dejó pasar algo que no debía: **el peor caso**, y por eso va primero en rojo |
| sin juzgar | decisiones sobre las que nadie opinó: no cuentan a favor ni en contra |

Al lado van dos cuentas que no dependen de la opinión de nadie: cuántas
notas están en `verified` (el runner corrió el check) contra cuántas en
`claimed_passed` (alguien dijo que pasó), y cuántas contradicciones se
**resolvieron** —las que COGO encontró y un humano arregló— contra las
abiertas y las descartadas. Resolver una contradicción ya no la olvida: queda
en el registro con su fecha, y si el próximo lint la vuelve a encontrar, se
reabre. Descartarla sigue siendo definitivo.

Cambiar de opinión sobre un veredicto vale: gana el último. Lo que no vale
es inventarlo: el veredicto lleva quién lo dio, y un token de solo lectura no
puede darlo.

## 28. El runner, y su modelo de amenaza

Ejecutar comandos que salen de notas escritas por un LLM es la superficie de ataque
más grande que COGO puede tener. Y **una lista de comandos permitidos no la acota**:
si el agente escribe la nota *y* el comando, y `go test` está permitido, entonces el
agente hace que `go test` corra código que él mismo escribió — porque `go test`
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
Lo pide así:

```
verify(id: "pool-limite-200", check: "go-test")
```

COGO ejecuta el check declarado, registra en el journal `VerificationStarted` y
`CheckExecuted` con el código de salida real —por la puerta reservada del
runner— y deja la nota como `attested: executed`. Si el comando falla, la nota
queda `refuted`. Sin `check`, `verify` es una declaración y llega hasta
`claimed_passed`; con `check`, es el único camino a `verified`.

### El runner donde vive el código

En un despliegue real el COGO hosteado corre en una imagen `scratch`: sin `go`,
sin `node`, sin shell. **No puede ejecutar nada**, y eso es a propósito. El
check corre donde está el repo, con un COGO local:

```bash
cogo run pool-limite-200 go-test        # ejecuta el check acá y lo asienta en el vault local
cogo sync -url https://tu-cogo -token $COGO_MCP_TOKEN   # empuja las ejecuciones al hosteado
```

El hosteado recibe **solo** eventos del runner, **solo** de un administrador (la
raíz o una sesión de persona: un token emitido no puede importar, porque
importar ejecuciones es fabricar `verified` desde afuera), y los encadena con
su propio número y su propio hash. Cada evento importado dice de dónde vino
(`importado_de`, el digest original), así el mismo lote dos veces no duplica
nada. La nota en el hosteado queda como la dejó el runner: check ejecutado,
pasado o fallido, con la fecha en que corrió.

## 29. Las invariantes

Cinco propiedades del motor, verificadas sobre **cientos de vaults generados al
azar** —con ciclos, dependencias arbitrarias y evidencia mezclada— en cada ejecución
de la suite:

1. **Determinismo.** El mismo vault da el mismo resultado siempre. No es trivial: el
   motor recorre mapas de Go, cuyo orden de iteración es deliberadamente aleatorio.
2. **La propagación solo baja.** Apoyarse en algo no puede volverte más confiable de
   lo que sos.
3. **Una contradicción nunca mejora.** Registrar un problema no puede subirle el
   estado a nadie, o el sistema premiaría que se oculten.
4. **Quitar evidencia nunca sube.** Lo que se afirma se afirma porque hay con qué.
5. **Nadie llega a `verified` sin haber ejecutado.**

> El plan original pedía modelar esto en TLA+. Un modelo formal es un **artefacto
> aparte**, y lo que verifica es el modelo: nada garantiza que el modelo y el Go
> digan lo mismo, y en cuanto divergen —lo hacen siempre— el model checker pasa a
> certificar un sistema que no es el que corre. Estas propiedades son más débiles
> (cubren los casos que se generan, no todos) y son verdaderas **del código que se
> despliega**. Para un motor que cabe en un proceso, es el intercambio correcto.

La invariante 3 encontró un defecto real el día que se escribió: el de la
contradicción que mejoraba una nota (§22).

### Y el corte se mide, no se anuncia

Cada cambio del motor se corre contra el vault real **antes** de aplicarlo, y el
test falla si alguna nota cambia de color sin que alguien lo haya declarado y
explicado. Las cuatro veces que se cambió el motor: **0 de 25 notas cambiaron**.

---
---

# PARTE VII · LA OTRA MITAD: GUARD Y XRAY

Hasta acá COGO responde *"¿cuánto vale lo que sé?"*. Guard y Xray responden otra
pregunta, sobre el mismo turno de conversación: **"¿esto que me está diciendo el
modelo, me está empujando?"** y **"¿lo que afirma lo puede sostener?"**.

Son la parte de COGO que mira **hacia el otro lado**: no a la memoria, sino al
diálogo. Por eso viven en su propio documento, [`radiografias.md`](radiografias.md):
qué mide cada una, cómo se lee el veredicto, y por qué inoculan en vez de
censurar. Lo que importa saber desde acá:

- **No leen ni escriben el vault.** Miran el texto que les pasás y nada más.
  Ninguna nota cambia de color por lo que digan.
- Son dos tools más (`guard`, `xray`) y dos pestañas del visor, bajo el
  separador **Radiografías**.
- `cogo serve -sin-radiografias` no las registra: el agente ve 16 tools en vez
  de 18, y el resto de COGO no se entera.

---
---

# PARTE VIII · OPERARLO

## 32. El modo deidad

Todo motor de reglas tiene constantes. Cuántos días dura fresca una decisión,
cuánta evidencia hace falta para autorizar un borrado, cuántas observaciones antes
de creerle a una estadística. Repartidas por el código son invisibles: nadie sabe
que están, nadie sabe qué pasa si se mueven, y quien las quiere cambiar tiene que
recompilar.

En COGO están las **21 en un registro**, cada una con su etiqueta, qué hace, en qué
unidad, entre qué valores es válida y **qué se afloja si se mueve**. El panel del
visor se **genera de ahí**: no hay una lista de controles escrita a mano que pueda
desincronizarse de lo que el motor lee.

### El portón

Entrar pide escribir **acepto**, y el modal dice qué implica sin adornos: que lo
que muevas cambia notas que **ya existen** sin que nadie las re-verifique, que
algunos parámetros dejan que una acción irreversible se autorice con la palabra de
un agente, que todo queda en la auditoría con nombre, y que los defaults son los
que están probados.

Se pregunta una vez por sesión del navegador. No es un susto decorativo: es lo
único que separa entrar a propósito de entrar por curiosidad.

### La sala de guerra

Dos pestañas. **Controles** son las 32 perillas. **Estado** es lo que el motor está
haciendo ahora mismo:

- **La cadena, primero.** Íntegra o rota. Va arriba de todo porque es el único dato
  que invalida a todos los demás.
- **Los ocho estados, no los tres colores.** El Vault muestra verde/amarillo/rojo
  porque es lo que hace falta de un vistazo; acá está la verdad completa. Y la
  diferencia salta: *"17 en `claimed_passed`, 0 en `verified`"* significa diecisiete
  notas que se ven verdes y ninguna con un check que alguien haya ejecutado.
- **El registro** — los últimos 60 eventos con su nota, tipo, emisor y guarda.
- **El runner** — qué checks están autorizados y cuándo corrió cada uno.
- **Las autorizaciones** — qué pidió cada agente, qué se le permitió y en qué se
  apoyaba. Toda consulta queda, autorice o no: lo que se quiere poder reconstruir
  es en qué se apoyó cada acción, sobre todo las que pasaron.
- **Salud del grafo** — ciclos y dependencias colgadas, **separados**: en el Vault
  las dos se ven como un rojo cualquiera y se arreglan distinto.

### Qué se guarda

Solo lo que difiere del default. **Un vault que nadie configuró no tiene siquiera
archivo de parámetros**, y actualizar COGO mueve los defaults hacia adelante sin
pisar lo que alguien decidió a mano. Es la misma razón por la que un `.gitconfig`
no lista las 400 opciones de git.

El detalle de los 32 está en [`parametros.md`](parametros.md).

## 33. Desplegarlo

La guía completa está en [`deploy.md`](deploy.md). Lo esencial:

**Una instancia por vault.** Es lo que hace EasyPanel por default con una app de
una réplica. El caso que no es obvio: un **despliegue rodante** levanta el
contenedor nuevo antes de bajar el viejo, y por unos segundos hay dos COGO con el
mismo volumen. Eso está cubierto por el cerrojo (§21).

Lo que **no** está cubierto es dos máquinas distintas contra un NFS compartido: ahí
los cerrojos de red no son confiables. Si necesitás varias instancias, dales un
vault a cada una y federalas.

**El volumen es obligatorio.** Sin `/vault` montado, cada actualización te borra
las notas.

**Y actualizar es seguro:** los campos nuevos son `omitempty`, sin archivo de
parámetros manda el default, y como el registro de uso arranca el día que se
instala, **nada llega al umbral de olvido por meses**.

## 34. Seguridad

**Se niega a arrancar** en una interfaz pública sin autenticación. Si sabés que el
puerto ya es privado (firewall, túnel SSH, VPN), lo forzás con
`COGO_ALLOW_INSECURE=1`.

**Los tokens se guardan hasheados.** El valor completo se muestra una sola vez, al
crearlo.

**Escaneo de secretos antes de escribir.** COGO se niega a guardar una nota o un
artefacto si detecta algo que parece una credencial. Con un artefacto la razón es
más fuerte: guardado por su hash, no se puede borrar de la historia.

**Auditoría.** `.cogo/audit.jsonl` registra quién llamó a qué herramienta y cuándo,
con auto-recorte configurable.

**Login federado opcional** vía Lockatus (OIDC), para un equipo.

Los detalles están en [`seguridad.md`](seguridad.md).

---
---

# PARTE IX · LO QUE NO HACE

La parte más importante para decidir si te sirve.

## 35. Lo que está apagado a propósito

**La calibración por emisor.** Cuando alguien declara "el check pasa" y después el
check ejecutado falla, eso queda registrado. Con suficientes casos se podría dejar
de creerle igual a todos. Está implementada, desplegada y midiendo — **y apagada**,
porque necesita meses de ejecuciones reales. Hasta entonces cualquier conclusión
sería ruido con forma de estadística.

**Las ventanas por supervivencia.** Los 180 días de `decision` no salen de ningún
lado: son una intuición razonable. El vault tiene la respuesta —cada nota
desmentida dice cuánto duró siendo cierta— y hay un estimador de Kaplan-Meier
esperando datos. También apagado.

Las dos se ven en la sala de guerra: **qué dirían si las encendieras, y cuánto les
falta**. Un módulo apagado e invisible es un módulo que no existe.

**El runner.** Viene apagado. Un COGO recién instalado no ejecuta nada.

## 36. Los límites conocidos

**El origen es una etiqueta, no un freno.** Marca que una decisión la propuso un
agente; no impide que se use.

**Todo se midió contra un vault de 25 notas.** Los números de escala —el olvido, el
caché del registro— salen de benchmarks sintéticos, no de un vault grande de
verdad. Nadie corrió COGO con 4.000 notas.

**El registro no se sirve por HTTP.** Se ve en la sala de guerra (los últimos 60
eventos) y está entero en disco, pero no hay API para consultarlo ni para hacer
preguntas bitemporales del tipo "¿qué sabíamos el 3 de agosto?". La capacidad está
en el modelo de datos; la cara, no.

**La detección de contradicciones necesita un modelo.** Sin uno configurado, COGO
funciona igual — solo que sin esa detección.

**Guard depende de que declares tu mandato.** Sin él degrada a modo informativo, y
esa degradación es correcta: sin saber qué no estás dispuesto a hacer, manipulación
y persuasión legítima son indistinguibles.

**La materialidad no aplica a `github://`.** La API devuelve el SHA del blob, no el
contenido, y sin contenido no hay región que comparar. Esas citas siguen con la
regla anterior: si el archivo cambió, la nota baja.

## 37. Lo que COGO no es

**No es una base de conocimiento.** No metas los archivos del proyecto adentro: el
repositorio ya los versiona con historia y `diff`. En COGO va lo que *no* está en
los archivos o costaría re-derivar — por qué se decidió algo, qué restricción rige,
qué ya se probó y falló.

**No es un RAG.** No trocea documentos ni los recupera por similitud. Guarda
afirmaciones con evidencia, y las devuelve juzgadas.

**No es un sistema de permisos.** `authorize` responde una pregunta; no puede
impedir que un agente actúe igual. Como los leases: hace visible el conflicto, no
lo bloquea a nivel sistema operativo.

**No es un juez de verdad.** COGO nunca dice "esto es verdad". Dice cuánto lo
respalda lo que se declaró, y quién lo comprobó.

---

## Y una última cosa

Todo lo que dice este manual sobre el motor **está verificado por tests que corren
en cada commit**: 28 paquetes, las cinco invariantes sobre cientos de vaults
generados al azar, y el corte medido contra un vault real antes de cada cambio.

Si algo de acá resulta falso, es un bug — y hay dónde reportarlo.

---

**Documentos hermanos**

- [`COGO-para-agentes.md`](COGO-para-agentes.md) — la guía que lee tu agente
- [`parametros.md`](parametros.md) — los 32 parámetros, uno por uno
- [`deploy.md`](deploy.md) — desplegarlo en serio
- [`instalacion.md`](instalacion.md) — instalación paso a paso
- [`seguridad.md`](seguridad.md) — el modelo de seguridad
- [`radiografias.md`](radiografias.md) — Guard y Xray: la otra mitad, que no toca el vault
- [`motor-autonomia.md`](motor-autonomia.md) · [`motor-veracidad.md`](motor-veracidad.md) — Guard y Xray en profundidad
- [`fundamento-teorico.md`](fundamento-teorico.md) — por qué el "no sé" es estructuralmente externo
