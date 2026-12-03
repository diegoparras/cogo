# Investigación — repos externos que pueden mejorar COGO

Memoria de las revisiones de proyectos ajenos: qué se miró, qué se toma y qué
no. Cada entrada con fecha, para saber cuán vieja es la conclusión.

---

## open-ontologies (2026-11-28)

<https://github.com/fabio-rovai/open-ontologies> — Rust, MIT, ~3k estrellas,
v2.1.0 (oct 2026). Motor de ingeniería de ontologías OWL/RDF: Oxigraph
(SPARQL 1.1), SHACL, razonador OWL-RL, 124 tools MCP (`onto_*`), certificados
de derivación verificados por checkers en Lean 4.

### Veredicto: no como dependencia, sí tres ideas

**Por qué no como dependencia.** Otro dominio (axiomas OWL, no afirmaciones
con evidencia), otro runtime (rompe "un binario, 16 MB, `scratch`"), y sumarlo
como segundo servidor MCP le pone 100+ tools al agente sin caso de uso. El
catálogo de Guard (`internal/suasion/ontology/*.yaml`) es una taxonomía con
detectores, no axiomas: pasarlo a OWL no da nada.

**Idea 1 — certificados verificables por un checker independiente.** Cada
corrida de ellos escribe `asserted.tsv` + `derivations.tsv` (regla,
conclusión, premisas) y un checker chico, separado del motor, re-deriva cada
paso. Es la "alteridad fuerte" de `fundamento-teorico.md`, y esquiva la
objeción a TLA+ (`internal/motor/invariantes_test.go`): no verifica un modelo,
verifica *la salida de esta corrida*. En COGO: `cogo certificar` exporta por
nota los eventos del fold, cada eje del `meet` y el paso del punto fijo; un
verificador en un paquete que no importa `core` ni `confidence` lo rehace.
Atado a `cogo sellar`: el sello prueba que el registro no cambió, el
certificado que el color sale bien de ese registro. *La que más aporta a la
tesis.*

**Idea 2 — plan con radio de impacto.** Su `onto_plan` es un Terraform: antes
de aplicar, qué consecuencias cambian. En COGO: el modo deidad dice *que*
mover un parámetro re-colorea; tendría que decir *cuáles* ("frescura 30→15
días: 23 notas verde→amarillo", con lista). Igual para `archive`/`remove`
(qué dependientes se ponen rojos) y para cerrar una contradicción. *La más
barata y visible.*

**Idea 3 — que el pack no pierda lo que sostiene una nota.** Ellos verifican
preservación por afirmación, no por cobertura (`graph_projection_entailment_check`).
El pack de COGO recorta por presupuesto (`internal/core/pack.go:107-120`) sin
mirar `depends_on`. El color no se rompe (el `meet` ya propagó), pero el
agente recibe una nota sin su apoyo. Mínimo: nombrar las dependencias
omitidas. Más: el presupuesto descarta nodo + dependencias juntos.

**Ya cubierto o marginal.** `onto_lock` ≈ `lease`; lo temporal ya está en el
journal bitemporal; perfiles de tools ≈ `-sin-radiografias`; competency
questions ≈ `gap`; `onto_support_check` ≈ fase 2 de `xray` (referencia de
diseño, nada más).

---

## La visión: COGO como hub entre un repo y varios harnesses (2026-11-28)

> Un proxy entre un repo de GitHub y distintos harnesses, para tener varios
> entornos trabajando en conjunto compartiendo conocimiento gobernado.
> COGO = Cognitive Governance = Conocimiento Gobernado.

### Lo que ya está

- Un vault compartido por HTTP + token: cualquier máquina, cualquier harness.
- Hooks generados para Claude Code, Codex y Cursor (`internal/gancho`), plugin
  de Claude Code con skill (`plugins/cogo`), `.mcpb` para Claude Desktop.
- `recall` como canal (cursor de cambios), presencia, leases, y `authorize`
  que rechaza si la acción nombra el lease de otro (manual §15b).
- Evidencia anclada al SHA del blob en GitHub (`internal/ghsource`).
- Arranque en frío desde los docs del repo (`cogo importar`).

### Lo que falta

1. **El vault no vive con el repo.** Está en un volumen. Si viviera en el repo
   (una rama `cogo/vault` o `.cogo/`), viajaría con cada clon, se revisaría en
   PRs y tendría historia de git. Es la decisión de diseño más grande.
2. **COGO no está en el camino, está al costado.** El cortafuegos (`cogo
   proxy`, plan II.2) no está implementado: hoy un agente que no llama a COGO
   no pasa por COGO.
3. **COGO no está del lado de GitHub.** Un check en PRs (GitHub Action) que
   falle si el PR toca algo cuyas notas de respaldo están rojas, o un archivo
   con lease de otro agente. Hace cumplir en el repo lo que hoy es acuerdo.
4. **Faltan harnesses:** Gemini CLI, Copilot CLI, OpenCode, etc.
5. **Se comparte conocimiento, no trabajo.** No hay cola de tareas: varios
   entornos saben lo mismo pero no se reparten qué hacer.
6. **No hay mensajes entre agentes.** Solo avisos colgados del pack.

### Repos revisados (ranking)

| # | repo | qué tomar |
|---|---|---|
| 1 | [mcp_agent_mail_rust](https://github.com/Dicklesworthstone/mcp_agent_mail_rust) (Rust, "MIT+Rider" — leer antes de copiar código) | pre-commit que bloquea commits sobre archivos con lease de otro; identidad atada a la sesión; instalador que detecta harnesses; canal humano→agentes; `doctor`. Lo más cercano a leases + presencia. Archivo en git + índice SQLite. |
| 2 | [beads](https://github.com/gastownhall/beads) (Go, MIT, ~29k★) | Cola de trabajo sobre grafo: `bd ready`, claim con TTL, heartbeat, reclaim. Go como COGO: integrar es barato; `authorize` podría exigir notas verdes para la tarea. Cubre el hueco 5. |
| 3 | [Agent Skills](https://github.com/agentskills/agentskills) + [AGENTS.md](https://github.com/agentsmd/agents.md) (Linux Foundation / AAIF) | Estándares que leen todos los harnesses. COGO ya tiene SKILL.md en el plugin; falta publicarla en `.agents/skills/` y hacer de AGENTS.md el archivo canónico. |
| 4 | [Ruler](https://github.com/intellectronica/ruler) (TS, MIT) | Tabla de rutas de config de 30+ agentes (`.mcp.json`, `.cursor/mcp.json`, `.codex/config.toml`…). Copiar la tabla para `cogo agents`. Hueco 4. |
| 5 | [in-toto attestation](https://github.com/in-toto/attestation) + [sigstore-go](https://github.com/sigstore/sigstore-go) | Cada check ejecutado como statement in-toto (sujeto = SHA del blob, predicado `test-result`); el color como VSA; la cabeza de la cadena firmada o en Rekor. `cogo sellar` con un estándar en vez de "publicalo en un mail". |
| 6 | [Graphiti](https://github.com/getzep/graphiti) (Python) | El modelo, no el código: ventanas de validez y "reemplazado por" en las notas. "¿Qué estaba verde cuando se autorizó X?" (límite conocido, manual §36). |
| 7 | [agentgateway](https://github.com/agentgateway/agentgateway) (Rust, LF) | No construir un gateway: documentar "COGO detrás de agentgateway" para auth multi-tenant. Tomar CEL para reglas de `authorize`. |
| 8 | [cedar-go](https://github.com/cedar-policy/cedar-go) / [OPA](https://github.com/open-policy-agent/opa) | Política enchufable para `authorize` (agente / acción / nota). Cedar encaja mejor. |
| 9 | [claude-mem](https://github.com/thedotmack/claude-mem) (TS, ~120k★) | Hooks para ~15 harnesses; recuperación en tres pasos (índice → contexto → detalle) para ahorrar tokens; un observador que propone notas (en COGO entrarían amarillas). |
| 10 | [Basic Memory](https://github.com/basicmachines-co/basic-memory) (**AGPL**, no copiar código) | Anotaciones MCP (`destructiveHint`, `readOnlyHint`) en los 16 tools — COGO no las tiene. |
| 11 | [ContextForge](https://github.com/IBM/mcp-context-forge), [Docker MCP Gateway](https://github.com/docker/mcp-gateway) | Convenciones OpenTelemetry; publicar la imagen en el catálogo MCP de Docker. |
| 12 | [Backlog.md](https://github.com/MrLesk/Backlog.md), [A2A](https://github.com/a2aproject/A2A) | Alternativa liviana a beads; Agent Card A2A — baja prioridad, los harnesses de código hablan MCP. |

**Descartados como integración:** Mem0, Cognee, Letta — memoria extraída por
LLM sin modelo de evidencia ni confianza: lo contrario de lo gobernado.

### Orden sugerido

1. Anotaciones MCP + tabla de harnesses de Ruler + skill en `.agents/skills/` (barato, llega a todos).
2. Check de GitHub en PRs + pre-commit con leases (COGO del lado del repo).
3. Decidir dónde vive el vault (volumen vs. rama del repo).
4. Cortafuegos `cogo proxy` (plan II.2).
5. Cola de trabajo: integrar beads.
6. Atestaciones in-toto / Sigstore; ventanas de validez; política Cedar.

---

## Propuesta: COGO como juez (2026-11-28)

> Grok, Gemini, ChatGPT, Claude y un Ollama —en chat o generando código— que
> se comuniquen entre sí como en un juicio: los abogados no hablan entre
> ellos, hablan a través del juez.

### La metáfora, pieza por pieza

| juicio | COGO | ya existe |
|---|---|---|
| el juez | el servidor COGO | sí |
| los abogados | cada modelo, con su propio token | tokens múltiples sí; firma visible por modelo, a medias |
| el expediente | el vault | sí |
| un escrito | `capture` (afirmación + evidencia; el color lo pone el juez) | sí |
| una pregunta al tribunal | `gap` | sí; falta dirigirla a un abogado |
| leer el expediente | `pack` / `recall` | sí |
| pedir autorización | `authorize` | sí |
| el perito | el runner: único que produce `verified` | sí |
| las actas | el registro encadenado por hash | sí |
| el turno de palabra | `lease` | sí |
| el juez consulta al dueño del caso | elicitation MCP (GA nov-2026) | no |
| el reglamento que recibe cada abogado al entrar | skill servida por MCP (`io.modelcontextprotocol/skills`, SEP-2640) | no: COGO no expone resources |

**La regla de oro, que ya está en `fundamento-teorico.md`:** dos abogados de
acuerdo no prueban nada (son LLMs: alteridad débil); dos en desacuerdo sí
avisan (contradicción → rojo hasta que alguien decida). Verde solo con perito.

### Cómo entra cada modelo (estado nov-2026, fuentes de terceros salvo Claude)

| modelo | por dónde | nota |
|---|---|---|
| Claude (app, Desktop, Code) | MCP remoto; skills over MCP en beta | el mejor soporte |
| ChatGPT | conectores custom (MCP remoto); Codex CLI | skills: "partial" en la matriz de MCP |
| Grok | "Bring your own MCP" (pago), Grok CLI | exige URL pública, rechaza localhost |
| Gemini | Gemini CLI (sólido); app web poco clara | Enterprise tiene conector oficial |
| Ollama | no es cliente MCP: entra por un cliente (OpenCode, Continue, mcphost, Open WebUI) | depende del modelo para tool calling |

Los chats web necesitan COGO en una **URL pública con HTTPS**, y muy
probablemente **OAuth de MCP**: hoy COGO autentica MCP con un bearer token
(OIDC solo para el visor).

### Qué cambia en COGO

1. **Servir la skill por MCP** (`skills/list`, `skill://cogo/SKILL.md`): el
   reglamento llega con la conexión y se actualiza solo. Para los hosts sin
   soporte, sigue AGENTS.md.
2. **Perfil "abogado" con 5 herramientas** para chats: consultar (`pack`),
   presentar (`capture`), preguntar (`gap`), pedir permiso (`authorize`),
   ponerse al día (`recall`). Las 16 quedan para harnesses de código.
3. **Firma por abogado** visible en cada nota y en el visor ("lo afirmó Grok").
4. **Preguntas dirigidas**: un `gap` para "Gemini" o "cualquiera"; el destinatario
   la ve en su próximo `pack`/`recall`.
5. **Desacuerdo entre modelos distintos → contradicción automática.**
6. **El juez consulta al dueño** por elicitation ante una contradicción o una
   acción irreversible.
7. **OAuth de MCP + URL pública** para ChatGPT, Grok, Gemini y Claude web.

---

## ¿A2A? (2026-11-28)

A2A (Agent2Agent, Linux Foundation / AAIF, v1.0.x estable) sirve para que un
agente le pida trabajo a otro. MCP sirve para que un agente use herramientas.

**Tensión con la metáfora:** A2A está pensado para que los abogados se hablen
directo. El juicio quiere lo contrario.

**Dos usos que sí la respetan:**
1. *COGO como agente A2A*: publica su Agent Card y acepta escritos, preguntas
   y pedidos de autorización de cualquier orquestador A2A. Barato.
2. *COGO como mesa de entradas*: las Agent Cards de todos apuntan a COGO, que
   registra, califica y reenvía cada mensaje. Nadie habla directo. Es la
   versión fiel, y la más cara.

**El freno práctico:** ninguno de los clientes del dueño (apps de Claude,
ChatGPT, Grok y Gemini; Ollama) habla A2A hoy. Lo hablan frameworks (LangGraph,
CrewAI, Google ADK, Microsoft Agent Framework, AWS Bedrock AgentCore, Azure AI
Foundry). Fuentes de terceros, sin confirmar en docs oficiales.

**Recomendación (no decidido):** MCP como puerta principal ahora; A2A (uso 1) como segunda puerta
cuando haya agentes propios armados con frameworks.

---

## Un estándar de comunicación entre agentes y chats, y cómo entrar a una empresa (2026-11-28)

### El hueco que nadie cubre

MCP dice *cómo* un modelo usa herramientas. A2A dice *cómo* un agente le pasa
trabajo a otro. Ninguno dice **cuánto vale lo que se dice**. El estándar que
COGO puede proponer es ese: el *contenido* gobernado, montado sobre los
transportes que ya existen.

### Qué tendría el estándar (casi todo ya existe en COGO)

| pieza | qué define | en COGO hoy |
|---|---|---|
| afirmación | texto + evidencia + check + quién la firma | frontmatter de la nota |
| evidencia | 9 tipos, referencias re-chequeables (SHA del blob, `artifact://sha256`) | `internal/core/evidence.go` |
| estado de confianza | 8 estados del retículo → 3 colores; `meet`, solo baja | `internal/confidence` |
| pregunta abierta | `gap`, con qué traba y cuánto cuesta | `internal/core/gap.go` |
| clase de acción | 4 clases y el respaldo mínimo de cada una | parámetros `accion.*` |
| turno | lease con TTL | `internal/lease` |
| actas | registro encadenado por hash + sello | `internal/journal` |
| reglas de conformidad | las 5 invariantes | `internal/motor/invariantes_test.go` |

### Camino para que sea estándar y no producto

1. Escribir la especificación, versionada, con JSON Schema, separada del código.
2. COGO como implementación de referencia.
3. Las 5 invariantes como **suite de conformidad** que cualquiera puede correr.
4. Una segunda implementación chica (p. ej. una librería en Python), para
   probar que la spec alcanza sin COGO.
5. Mapeos: como extensión de MCP (proceso SEP, como skills con SEP-2640), como
   extensión de A2A (las Agent Cards declaran extensiones), y la evidencia
   como atestación in-toto.
6. Proponerlo en la AAIF (Linux Foundation), que gobierna MCP, A2A, AGENTS.md
   y Agent Skills.

La spec se puede escribir; que sea estándar lo deciden los que la adopten.

### Entrar a una empresa

**Por qué le sirve a una empresa:** usa varios proveedores de IA, y el
conocimiento queda en la empresa aunque cambie de proveedor. Auditoría de quién
afirmó qué. Lo irreversible exige evidencia ejecutada. Self-hosted, binario
único, offline por defecto, imagen firmada con cosign, escáner de secretos.

**Por etapas:**
1. *Piloto (4-6 semanas)*: un equipo, un repo, agentes de código (donde hay
   verde). `cogo importar` para no arrancar vacío. Un responsable (tech lead)
   que resuelve contradicciones.
2. *Modo observación*: COGO avisa pero no bloquea, y cada decisión deja recibo.
   **No existe hoy como modo global** (solo `coordinacion.bloquear_por_permiso`):
   hay que agregarlo. Un bloqueo falso al principio hace que lo apaguen.
3. *Medir*: "Lo que COGO evitó" (recibos con veredicto humano), notas
   verificadas por ejecución, tiempo de re-investigación.
4. *Bloqueo real* para lo irreversible, después para lo costoso.
5. *Política por modelo*: qué clase de acción puede pedir cada abogado (p. ej.
   Ollama local para datos sensibles, chats en la nube solo informativos). No
   existe: es nuevo. `calibracion.*` ya lleva el historial por emisor.
6. *Expandir* a más equipos y a los chats corporativos (ChatGPT Enterprise,
   Gemini Enterprise, Claude Team/Enterprise). Skills por MCP en Enterprise:
   "coming soon" según Anthropic.

**Faltantes para empresa:** SSO/OAuth en el MCP (hoy token; OIDC solo en el
visor), modo observación global, política por modelo, roles (quién resuelve,
quién mueve parámetros), multi-equipo o multi-vault.

---

## ¿Es viable como producto? (2026-11-28)

**Veredicto:** sí, como open source con versión empresa o como módulo de la
Suite Escriba. Como startup sola contra competidores con mucho capital, difícil.

**El mercado existe y ya tiene plata adentro (2026):** SageOx (contexto
compartido humano + agentes, seed de 15M), Reload/Epic (memoria de decisiones que
sobrevive al cambio de agente, 2,3M), Sycamore (capa de gobierno de agentes, 65M),
Neo ("torre de control" de agentes, 100M), Xpander (7,5M), Palma (proxy de
gobierno agente→herramienta, 1,8M), Cognee y Zaro (memoria). Más claude-mem
(~120k★, gratis) y la memoria que traen Claude y ChatGPT.

**Lo que nadie más hace (lo vendible):** el color calculado que no se puede
pintar, verde solo por ejecución, `authorize` con clases de acción y "manda la
más estricta", actas encadenadas, offline y self-hosted.

**Lo débil:** cuesta explicarlo (hasta el dueño tuvo que preguntar qué hace);
16 herramientas; agrega fricción (si frena de más lo apagan); el valor es
preventivo y cuesta medirlo; un solo desarrollador; sin usuarios conocidos.

**Recomendación:** vender el freno (autorizar + auditar), no la memoria. La
memoria ya es commodity; el freno lo paga seguridad/compliance. Nicho de
entrada: empresas reguladas de habla hispana que usan varios proveedores de IA.
Prueba: 3 pilotos de 6 semanas. Señal buena: lo dejan prendido y "lo que COGO
evitó" tiene bloqueos confirmados. Señal de abandono: lo apagan por fricción, o
nadie lo explica en una frase.

---

## Repensar COGO — propuesta en discusión (2026-11-30)

**Diagnóstico.** La idea es correcta pero está enterrada bajo ~30 conceptos
(retículo, 9 estados, punto fijo, sello, olvido, 32 parámetros, Guard, Xray…).
Y el mecanismo "cada hecho con su prueba re-chequeable" ya lo está descubriendo
más gente (stale-brain, Kage, papers sobre verificación condicionada a la
acción, EA-Graph). Buena noticia: la idea es correcta. Mala: el mecanismo solo
no es revolucionario.

**La vuelta propuesta: cambiar el rol del humano.** Hoy el humano es el
*cartero* entre sus IAs (copia lo que dijo una y se lo pega a otra). Con COGO
es el *juez*: las IAs se pasan todo a través de COGO, y el humano solo
interviene cuando hay que decidir.

**Lo que ve el humano (tres cosas):**
1. *Lo que sabemos*, en cuatro grupos: probado · dicho (sin prueba) · en
   disputa · sin saber.
2. *Tu bandeja*: solo lo que necesita una decisión (dos IAs no coinciden, una
   pide permiso para algo grave).
3. *El freno*: ninguna IA hace algo grave sobre algo no probado.

**Ventaja que nadie grande puede copiar:** neutralidad. Ningún proveedor va a
construir un juez que también atienda a sus competidores.

**Qué se conserva y qué se va.** Se conserva el motor en Go (color, actas,
perito, anclas, `authorize`). Se rehace la superficie: conceptos, 5
herramientas, visor como bandeja. Guard y Xray pasan a producto aparte
("Radiografías"). La sala de guerra queda como "avanzado".

**Preguntas abiertas para el dueño:** ¿primer usuario (él mismo, un equipo
dev, una empresa regulada)? ¿chat o código primero? ¿Guard/Xray aparte?

---

## Vuelta de tuerca: COGO como la puerta de todas las IAs (2026-11-30)

Lo que planteó el dueño: COGO en un servidor; todas las plataformas le hablan y
tiene que responder rápido; resolver el gasto de tokens con un juez chico en
el servidor (como Jev); guardar todo (prompts de sistema, archivos); que cambiar
de Claude a ChatGPT sea transparente; y algo de "consenso entre LLMs".

### Lo grande

**Tu contexto es tuyo.** Hoy la memoria te ata al proveedor. Con COGO, tu
contexto, tus reglas y tu historial viven en tu servidor, y los modelos pasan a
ser proveedores intercambiables. Es como IMAP para el correo: el correo vive en
el servidor y lo lee cualquier cliente.

### Evaluación

- *Servidor*: ya existe (HTTP + token). Para las apps falta URL pública + OAuth.
- *Rápido*: **pensar al escribir, no al leer.** Lo caro (color, resúmenes,
  embeddings, juez) se calcula cuando entra el conocimiento. Leer es una
  búsqueda en Go: milisegundos. Ningún LLM en el camino de lectura.
- *Tokens*: Jev ya está integrado (`internal/jev`), y un modelo local por
  Ollama también (`internal/llm`, OpenAI-compatible). Pero el ahorro grande
  está en otro lado: no re-investigar, mandar por confianza y presupuesto (el
  pack ya lo hace; `internal/savings` lo cuenta) y ordenar el contexto para el
  *prompt caching* de los proveedores (lo estable primero).
- *Guardar todo*: guardar archivos es commodity (Drive, Projects) y arriesga
  convertir COGO en un RAG. Separar *el depósito* (archivos y prompts por hash;
  ya existe `stash`) de *lo que se sabe* (con color). Lo especial es lo segundo.
- *Portabilidad*: es el corazón. Ver lo que falta.
- *Consenso*: existe (LLM Council de Karpathy: responden por separado, se
  evalúan anónimamente, un "presidente" sintetiza). Que coincidan vale poco
  (fallan juntos, prefieren lo largo); que discrepen vale mucho. Y cuesta N
  veces los tokens: choca con el punto de tokens.

### Lo que faltaba

1. **Quién llama a quién.** Por MCP, el modelo *decide* si consulta a COGO:
   puede saltearlo. La otra puerta es el **gateway**: un endpoint compatible
   con OpenAI/Anthropic por el que pasan todas las llamadas por API. Ahí COGO
   siempre inyecta el contexto, controla tokens, registra y puede pedir
   consenso. Las apps web no se pueden enrutar: van por MCP + skill. LiteLLM,
   OpenRouter y Portkey enrutan pero no saben nada; COGO sería el gateway que
   sabe. La traducción entre APIs no se escribe de cero.
2. **Portabilidad sin control es fuga.** Cambiar a ChatGPT = mandarle tu
   contexto a OpenAI. Hacen falta reglas por destino (Ollama local: todo; nube:
   sin secretos ni datos de clientes). El escáner de secretos ya existe.
3. **Una sola regla para todo.** Las 4 clases de acción deciden cuánta
   evidencia, cuánto cómputo y cuánto dato: informativa → un modelo barato y un
   pack chico; irreversible → consenso + test + humano. *Cuánto se arriesga
   decide cuánto se gasta.*
4. **El juez aprende a quién creerle.** Si todo pasa por COGO, queda registrado
   qué afirmó cada modelo y si después se probó. Eso es un historial por
   modelo y por tema, *de tu proyecto* (ya existe la base: `calibracion.*`).
   Con el tiempo COGO elige el modelo por su historial, no por benchmarks
   públicos.

**En una frase:** COGO es la puerta por la que pasan todas tus IAs: les da lo
que necesitan saber y nada más, frena lo peligroso, registra quién dijo qué, y
con el tiempo aprende a cuál creerle para cada cosa.

---

## Ahorro de tokens: Decisions API de OpenAI y Jev (2026-11-30)

**Qué es.** `POST /v1/decisions`, GA desde el 22-oct-2026, solo con
`gpt-6-luna`. No genera texto: contesta preguntas cerradas (`predicate` →
probabilidad, `choice` → opción, `score` → nivel), hasta 400 por pedido.
US$0,10 por millón de tokens de entrada sin caché; la salida no se cobra.
OpenAI dice "10x más rápido que Responses", sin método publicado. Jev
(TypeSafe) tiene la misma forma (`choice`, `score`, `noul`) y COGO ya lo usa
(`internal/jev`, `api.typesafe.ai/v1/systemone`): enchufar Decisions como
segundo juez es barato. El post de HF es de un tercero y no publica números de
ahorro.

**Lo que sí ahorra y lo que no.** Un juez barato no achica tokens por sí solo:
lee todo (barato) para que el modelo caro lea menos. Baja la factura y los
tokens *caros*; los tokens totales suben un poco. Sirve para dos cosas:
filtrar el contexto y elegir el modelo (ruteo por riesgo y dificultad).

**Por qué fallan las promesas de ahorro.** Miden tokens por pedido, no costo
por tarea bien hecha. Si el filtro saca algo necesario, el modelo falla,
reintenta y se gasta más.

**Dónde está el ahorro, de mayor a menor confianza:**
1. Caché de prompt: lo estable primero (instrucciones, lo probado). Sin riesgo.
2. No re-investigar: el valor original de COGO; difícil de medir.
3. Ruteo: Decisions decide si va a un modelo barato o a uno caro.
4. Filtrar el contexto con el juez. El riesgo es sacar algo necesario. Regla de
   COGO: el juez solo puede sacar lo prescindible, nunca restricciones ni avisos
   rojos.

**Cómo conseguirlo de verdad:** el gateway mide todo. (1) modo sombra con línea
de base de costo y éxito por tarea; (2) caché; (3) ruteo; (4) filtro; cada paso
con A/B contra la línea de base, y queda solo lo que baja el costo por tarea
bien hecha. Ojo: el contador actual (`internal/savings`) es una estimación
("lo que se hubiera leído"), no una medición.

**Privacidad:** Decisions es OpenAI: lo sensible va a un juez local (Jev-Omni
pide GPU y unos 50 GB según el post; o un modelo chico en Ollama).

---

## La cabeza del pulpo y el formato COGO (2026-11-30)

**La idea del dueño.** La cabeza memoriza todo lo que se hace en los modelos.
Un modelo chico y barato lo resume y lo pasa a un **formato COGO**
estandarizado, que es lo que leen los demás. COGO guarda todo lo que se volcó y
lo prioriza por prueba.

**Tres capas:**
1. *El archivo*: todo, crudo, tal cual pasó. Inmutable, guardado por hash, con
   el escáner de secretos antes de guardar y vencimiento (el crudo puede vencer
   a los 90 días; lo que se sabe queda).
2. *El formato COGO*: afirmaciones cortas, una por tarjeta, cada una apuntando
   al pedazo exacto del archivo de donde salió (ancla, como la materialidad de
   hoy).
3. *El paquete*: lo que recibe cada IA. Ordenado por prueba (probado → dicho →
   en disputa → preguntas), recortado por riesgo y filtrado por destino.

**Reglas que lo hacen confiable:**
- *El resumen nunca sube la confianza.* Lo que escribe el modelo chico entra
  como "dicho". Solo el perito prueba.
- *El resumen es un índice, no la fuente.* Siempre se puede volver al crudo; si
  el resumen no coincide con el crudo, gana el crudo.
- *Una afirmación, muchas voces.* Si tres modelos dicen lo mismo, es una
  tarjeta con tres fuentes. Si dicen lo contrario, es una disputa.
- *Dos modelos chicos, dos trabajos.* Uno generativo y local (Ollama) extrae y
  resume. Uno de decisiones (Decisions de OpenAI o Jev) contesta preguntas
  cerradas: ¿es la misma que esta?, ¿la contradice?, ¿qué tan grave es? Los dos
  proponen; las reglas de COGO deciden.

**Qué ve de verdad la cabeza.** "Todo" solo pasa por la puerta 2 (gateway): ahí
ve cada pedido y cada respuesta. Por la puerta 1 (apps de chat por MCP) solo ve
lo que el modelo decide contarle.

**El formato COGO ya existe en un 80%:** es el frontmatter de las notas de hoy,
simplificado. Campos: afirmación, tipo, quién, cuándo, de dónde salió (ancla al
crudo, archivo:línea o test), estado, vence, depende de. Es la semilla del
estándar.

---

## Idioma del formato COGO y estado del rediseño (2026-11-30)

**Idioma.** La estructura en inglés: nombres de campo, valores fijos
(`verified`, `asserted`, `disputed`, `unknown`…) y la especificación. Ya es así
hoy: el frontmatter de `internal/core/note.go` usa `id`, `type`, `evidence`,
`check`, `depends_on`, `confidence`. El *contenido* (el texto de cada
afirmación) queda en el idioma original, con un campo `lang`. Traducirlo pierde
fidelidad y rompe el ancla al crudo, que está en ese idioma. La pantalla para
personas sigue en el idioma de la persona.

**Opinión sobre el rumbo.** El concepto ya está claro y es simple: la puerta,
la cabeza, el formato COGO, el pulpo. Riesgos:
1. Llevamos mucho diseño y nada construido, y el alcance creció. Toca frenar
   el diseño y probar la hipótesis central.
2. La hipótesis más riesgosa es la cabeza: ¿un modelo chico saca tarjetas
   útiles de conversaciones reales, barato, y otra IA trabaja mejor con ellas?
   Se prueba en una semana, sin producto: conversaciones reales del dueño →
   tarjetas → comparar una tarea con y sin tarjetas.
3. Hueco del caso personal: el dueño usa mucho las apps de chat, y la cabeza
   ahí casi no ve nada (puerta 1). Opciones: la skill pide `contar` al final de
   cada charla, o una extensión de navegador que mande la conversación a COGO.

---

## La extensión de navegador y su seguridad (2026-11-30)

Cada COGO vive en el servidor de cada uno. La extensión manda las
conversaciones de las apps de chat (ChatGPT, Grok, Gemini, Claude web) directo
a ese COGO. Lo primero que va a mirar un experto es la seguridad, así que hay
que diseñarla para que aguante la crítica y explicarla con un modelo de
amenaza explícito, en el estilo de `docs/seguridad.md`.

**La frase honesta:** no hay un tercero en el medio. El único que puede leer
es tu servidor. COGO tiene que leer para resumir, así que no es un servidor que
no ve nada: es *tu* servidor.

**Capas:**
1. *Lo que no sale no se roba.* El escáner de secretos corre en la extensión,
   antes de mandar. Pausa, sitios elegidos uno por uno, excluir una charla.
2. *Doble cifrado.* TLS 1.3 obligatorio, sin caer a HTTP. Encima, el contenido
   va sellado con HPKE (RFC 9180) a la clave pública de tu COGO. Así, un proxy
   o un túnel que termina TLS (Cloudflare Tunnel, ngrok, un proxy corporativo)
   ve bytes cifrados y no el texto. Suite estándar: DHKEM(P-256), HKDF-SHA256,
   AES-128-GCM, nativa en WebCrypto. Del lado de Go, una librería auditada
   (p. ej. CIRCL de Cloudflare). No se inventa criptografía.
3. *Vinculación sin contraseñas.* La extensión genera su par de claves con
   WebCrypto, marcadas como no exportables. Se vincula con un código o QR que
   muestra el visor, comparando 6 dígitos en las dos pantallas (contra un
   intermediario en la vinculación). La extensión fija la clave del servidor.
   Cada envío va firmado por el dispositivo, con nonce, fecha y contador (sin
   repeticiones). Cada dispositivo se revoca por separado. No hay tokens
   guardados en la extensión.
4. *En reposo.* El archivo crudo va cifrado en disco y los backups y
   exportaciones en formato `age`. Esto protege un disco o un backup robado,
   no a alguien con root en el servidor; se dice así.
5. *La extensión misma.* Permisos mínimos: solo los dominios de las apps de
   chat, nunca `<all_urls>`, y cada sitio se activa aparte. Sin código remoto
   (Manifest V3). Código abierto, builds reproducibles, versiones firmadas.

**Modelo de amenaza: lo que no cubre.** Un servidor comprometido, un navegador
o sistema operativo comprometido, y el proveedor de IA, que ya tiene la charla
(COGO no lo empeora). Una actualización maliciosa de la extensión se mitiga con
firma y builds reproducibles, pero no desaparece.

**Pendientes a revisar:** los términos de uso de cada app de chat sobre
extensiones que leen la página, y el mantenimiento (las apps cambian su HTML
seguido). Si el modelo chico que resume está en la nube, el crudo sale del
servidor: para lo que llega por la extensión, lo recomendado es un modelo local.

**Para explicarlo:** dos piezas. Una página simple, "Cómo viaja tu
información", con un diagrama, y un documento técnico con el modelo de
amenaza, la suite y el formato de cada mensaje.

---

## Cómo llega a la cabeza lo que pasa en apps y CLIs (2026-11-30)

El navegador lo cubre la extensión. Fuera del navegador:

| dónde se trabaja | cómo llega a COGO | qué ve |
|---|---|---|
| ChatGPT, Grok, Gemini, Claude en el navegador | la extensión | la charla entera |
| Claude Code, Codex, Cursor (y otras CLIs con hooks) | `cogo` local: hooks + transcript | la sesión entera |
| programas propios, uso por API | el gateway (puerta 2) | cada pedido y respuesta; además agrega contexto |
| apps de escritorio sin hooks (Claude Desktop en modo chat, ChatGPT de escritorio) | MCP + skill ("contar" al terminar) | solo lo que el modelo cuenta |

**El cartero local es el mismo binario `cogo`**, en modo cliente, que ya existe
(`cmd/cogo/remoto.go`: `COGO_URL` + token) y ya instala hooks para Claude
Code, Codex y Cursor (`internal/gancho`). Hoy usa `SessionStart`, `PreToolUse`
y `PostToolUse`: entra el pack al arrancar y se pide permiso antes de actuar.
Falta la vuelta: un hook al cierre (`Stop` / `PreCompact` / `SessionEnd` en
Claude Code). El hook recibe la ruta del transcript (`transcript_path`), y
`cogo` manda la parte nueva desde la última vez. Para herramientas sin hooks
pero con transcripts en disco, un modo vigía que mira esas carpetas.

**Mismo modelo de seguridad que la extensión:** claves del dispositivo,
vinculación con 6 dígitos, escáner de secretos antes de mandar, sellado HPKE
y firma por envío. Un solo diseño, tres carteros: la extensión, `cogo` local y
el gateway.

**Qué se manda de una sesión de código:** los mensajes y un resumen de lo que
hizo cada herramienta, con referencias (archivo:línea, comando, resultado), no
el contenido de los archivos. COGO no guarda tu código: para eso está el repo.
Además, los transcripts de código son enormes, y resumir menos es más barato.

**Ojo con el gateway en planes de suscripción:** Claude Code con login de
Pro/Max o Codex con ChatGPT pueden no admitir pasar por un intermediario
propio. El gateway es para uso con clave de API. Para el resto alcanzan los
hooks, que no necesitan gateway.

---

## COGO como hub de herramientas MCP (2026-11-30)

**La idea del dueño:** las herramientas (GitHub, Gmail, Drive, bases de datos,
n8n…) se conectan una sola vez a COGO, y COGO se las sirve a todos los modelos.
COGO pasa a ser cliente MCP de las herramientas y servidor MCP de los modelos.

**Factible:** sí. El go-sdk hace de cliente y de servidor, y el plan ya tenía
el diseño del cortafuegos (`cogo proxy --upstream`, plan II.2).

**El pulpo con dos tipos de brazos:** de un lado los que piensan (los modelos),
del otro los que hacen (las herramientas). Toda acción de un modelo sobre una
herramienta pasa por la cabeza.

**Lo que gana:**
- Las herramientas se configuran una vez y las usan todos los modelos.
  Cambiar de modelo no cambia las herramientas.
- El freno deja de ser voluntario para las acciones: cada llamada pasa por
  `authorize`, también desde las apps de chat.
- Llavero central: los modelos nunca ven los tokens de GitHub o Gmail.
- Permisos por modelo: qué herramientas usa cada uno (p. ej., Grok sin Gmail).
- Auditoría: quién llamó qué, con qué respaldo.
- La cabeza aprende de los resultados de las herramientas.
- Menos tokens: COGO ofrece solo las herramientas pertinentes, en vez de 100.
- Guard encuentra su lugar: revisar lo que devuelven las herramientas por
  inyección de instrucciones antes de pasárselo al modelo.

**Riesgos:**
- COGO se vuelve el blanco principal, porque tiene todas las llaves: secretos
  cifrados, permisos por modelo y aprobación humana para lo irreversible.
- Un salto más (latencia) y un punto único de falla.
- La superficie del protocolo (OAuth de cada herramienta, elicitation, tasks)
  es grande.
- Ya existen gateways (agentgateway, MetaMCP, Docker MCP Gateway,
  ContextForge): la diferencia de COGO es gobernar con evidencia, no
  enrutar.
- Las herramientas propias de cada app (el conector de Gmail de ChatGPT, por
  ejemplo) no pasan por COGO.

**Recomendación:** sí, pero como fase posterior y angosta. Empezar con 2 o 3
herramientas (GitHub, el repo, n8n), freno en las escrituras, permisos por
modelo y llavero. Nada de OAuth para 50 servicios de entrada.

---

## Qué gateway de MCP reutilizar (2026-11-30)

**Elegido: agentgateway como acompañante, con COGO como el que decide.**
Rust, Apache-2.0, Linux Foundation (AAIF), ~6,5k★, v1.7.0 (oct-2026),
releases mensuales. Corre como un binario con un YAML, sin Kubernetes ni
Docker. Junta muchos servidores MCP en una sola dirección, con login de
entrada (JWT, API keys, OAuth de MCP), credenciales de salida y
OpenTelemetry.

**El enchufe:** `mcpGuardrails` con `kind: remote` llama a un servicio gRPC
(ExtMCP, `ext_mcp.proto`). `CheckRequest` va antes de cada `tools/call`
(permitir, rechazar o modificar) y `CheckResponse` va con el resultado (para la
cabeza). Con `failClosed`, si COGO no contesta, no pasa nada. Además,
`mcpAuthorization` con CEL filtra herramientas por cliente sin consultar a
COGO.

**A verificar antes de construir:** que el proto lleve la identidad del cliente
y los argumentos, y cuál es el tiempo límite. No se pudo leer el proto desde
esta sesión.

**"Preguntarle al dueño":** agentgateway no lo trae. Lo hace COGO: rechaza con
"pendiente de aprobación", la bandeja aprueba, y el reintento pasa.

**Alternativas:**
- ContextForge (IBM, Python): el contrato pre/post más claro, con usuario y
  tenant, pero pide Python y una base de datos.
- Docker MCP Gateway (Go, MIT): interceptores en beta, todas las herramientas
  corren en Docker y el login de entrada es débil.
- Modo de un solo binario: go-sdk con `AddReceivingMiddleware`, alineado con
  SEP-2624 (interceptores de MCP, borrador). Obliga a resolver OAuth por cuenta
  propia.

**Ideas para tomar:** la cuarentena de servidores nuevos con aprobación humana
(MCPProxy), espacios de nombres (MetaMCP), selección de herramientas y nombres
por servidor (Agent Router), REST → MCP (Unla).

**Descartados:** MetaMCP (posiblemente archivado), el de Microsoft y Kuadrant
(piden Kubernetes), Lasso (chico, solo stdio), Unla y mcp-proxy (sin enchufe
para decidir).

---

## Convertir cualquier API en herramienta MCP: entra en este proyecto (2026-11-30)

Decisión del dueño: lo de Unla no queda para después, entra ahora.

- **Con descripción OpenAPI:** agentgateway ya lo hace de fábrica. Cada
  operación (`operationId`) es una herramienta, y el portero traduce el pedido
  MCP a HTTP y la respuesta de vuelta. No hace falta otro componente.
- **Sin descripción OpenAPI (lo que aporta Unla):** Unla describe cada
  endpoint en YAML (URL, método, parámetros, mapeo de la respuesta, con
  plantillas de Go) y lo carga desde una pantalla. En COGO+: una pantalla
  "Convertir una API", donde una IA arma la descripción OpenAPI a partir de la
  documentación que pegás, vos la revisás, y se la pasa al portero. Un solo
  formato (OpenAPI) y un solo portero.
- **Gobierno automático:** el método HTTP define la clase de acción por
  defecto. GET es informativa; POST, PUT y PATCH son reversibles (o costosas,
  según la API); DELETE es irreversible. Toda herramienta convertida entra en
  cuarentena hasta que el dueño la aprueba.

---

## El login para las apps de chat: cuál es la mejor opción (2026-11-30)

Sin contar el esfuerzo, la mejor es **B: el login estándar de MCP (OAuth 2.1)
dentro de COGO, con pantalla de consentimiento propia.**

- Enchufar y usar sin un proveedor de identidad externo, y sigue siendo un
  solo programa.
- El gobierno queda en el momento justo: cuando ChatGPT pide conectarse, la
  persona ve "¿Dejás que ChatGPT use COGO? Va a ver 5 herramientas" y elige el
  perfil. Lo que resulta es un token más de "Conexiones MCP": con su perfil,
  revocable y en las actas.
- Lockatus o cualquier SSO sigue sirviendo para identificar a la persona en esa
  pantalla.
- No excluye a A: agentgateway, en la Fase 5, puede confiar en los tokens que
  emite COGO.

**Cómo hacerlo seguro:** un subconjunto mínimo de OAuth 2.1 (código de
autorización + PKCE S256 y nada más), registro de clientes por CIMD y DCR,
tokens de acceso cortos y guardados por hash, refresh con rotación,
consentimiento solo con sesión de persona o raíz. El lado del servidor de
recursos y los metadatos (RFC 9728, RFC 8414) salen del go-sdk (`auth`,
`oauthex`). Antes de producción: pruebas contra clientes reales y una revisión
de seguridad externa.

**C (dirección secreta):** no, para algo que guarda todo.


---

## Tokedex, de Artificial Analysis (2026-12-03)

**Qué es.** Un gateway de modelos open source (MIT, v0.1.1): llaves por app y
persona, presupuestos con alertas, reintentos y fallback, cuatro dialectos
(OpenAI Chat y Responses, Anthropic, Gemini), muchos proveedores, y routers por
benchmark (`aa/cheapest`, `aa/cheapest-40-intelligence`). No acepta pull
requests. No es un tablero de datos de uso: no trae tokens por tarea ni
comparaciones de tokenizadores.

**Lo que tomamos.** Su `catalog.json`: 356 precios con la documentación de donde
salen y la fecha de revisión (incluidos los de caché), y para 125 modelos el
Intelligence Index, el costo y el tiempo por tarea, por nivel de esfuerzo.
COGO trae los precios a `.cogo/precios.json` con su fuente (sin pisar los
cargados a mano) y sugiere el ruteo con el índice y el costo por tarea. La
unión entre nombres sigue una regla fija (`gpt-6.1-sol` ↔
`aa-release:gpt-6-1-sol`) y se usa solo si coincide exacto.

**Lo que se podría tomar después.** Tokedex detrás de la puerta de COGO: las
IAs pasan por COGO (mide, cachea, rutea con experimento, gobierna) y COGO pasa
a Tokedex (todos los proveedores, presupuestos). Ya funciona con
`COGO_GW_*_URL`. No tiene un enchufe para que COGO intervenga desde adentro,
como ExtMcp en agentgateway: por eso COGO va adelante.
