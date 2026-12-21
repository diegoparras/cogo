# COGO 0.4.1: datos ordenados para clientes — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Que `encargo`, `capture` y `search` devuelvan, además del texto para agentes, los datos ordenados como `structuredContent` de MCP, con el enlace al visor de cada encargo, y que el visor abra un encargo con `#encargos?id=N`.

**Architecture:** La vista JSON de un encargo, que hoy vive privada en `internal/web/encargos.go` (`encargoJSON`/`aJSON`), pasa a `internal/encargo/vista.go` y la usan la web y la herramienta. Cada resultado de herramienta suma `StructuredContent` sin tocar el texto que ya leen los agentes. El enlace se arma con el encabezado `X-Cogo-Base` (`auth.HdrBase`) que pone la portería.

**Tech Stack:** Go 1.26, `github.com/modelcontextprotocol/go-sdk/mcp`, JS sin build del visor (`internal/web/assets/app.js`).

**Spec:** `E:/Claude/Secretaria/.claude/worktrees/elastic-wiles-8085e3/docs/superpowers/specs/2026-12-21-pieza-cogo-design.md` §7.6 (el cliente es la pieza COGO de SecretarIA). Diseño de los encargos: `docs/superpowers/specs/2026-12-20-colmena-y-encargos-design.md`.

**Dónde:** worktree nuevo `E:/Claude/Escriba-Suite/cogo-041`, rama `datos-ordenados`, desde `main` (3868ec2).

## Global Constraints

- El texto que ya devuelven las herramientas no cambia ni un carácter: los agentes lo leen. Sólo se suma `StructuredContent`.
- No cambia quién puede qué: mismas reglas de `internal/encargo`, misma portería, mismo alcance por llave.
- Nada nombra a SecretarIA: es un contrato genérico para cualquier cliente MCP.
- Los textos de agentes siguen pasando por el scrub como hoy; `structuredContent` lleva lo mismo que el texto (ni más ni menos datos sensibles).
- Versión `0.4.1` en los tres lugares que `cmd/cogo/plugin_test.go` obliga a que coincidan (`cmd/cogo/serve.go` `version`, `internal/web/web.go` `Version`, `plugins/cogo/.claude-plugin/plugin.json`).
- Commits con `git commit -F archivo` y el pie `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Pruebas en Linux por docker de WSL: `wsl -d Ubuntu bash -lc "docker run --rm -v /mnt/e/Claude/Escriba-Suite/cogo-041:/src -v cogo-gomod:/go/pkg/mod -v cogo-gobuild:/root/.cache/go-build -w /src golang:1.26 sh -c 'gofmt -l .; go vet -buildvcs=false ./...; go test -buildvcs=false -race ./...'"`, más `node --check internal/web/assets/app.js`.
- Push y deploy, cada uno con el OK de Diego en ese momento. No se pushea nada desde este plan.

## Review Focus

- Un `structuredContent` que no es un objeto JSON (MCP exige objeto): una lista sola rompe a los clientes. Siempre `{"encargos": [...]}`, `{"encargo": {...}}`, `{"resultados": [...]}`, `{"guardada": ...}`.
- Un encargo pedido por la raíz o desde `cogo serve` suelto (sin `X-Cogo-Base`): `enlace` vacío y omitido, nunca `"/#encargos?id=N"` suelto.
- Un error de `encargo` (tomar uno con dueño, id inexistente): sigue siendo error MCP con su texto; sin `structuredContent`.
- `capture` rechazado por secreto: hoy contesta como resultado normal «⛔ Not stored…»; ahora además `{"guardada": false, "motivo": "secreto"}` y el texto igual.
- `#encargos?id=N` con un N que no existe o que no es número: abre la lista sin modal y sin error de consola.

---

### Task 1: La vista de un encargo en un solo lugar, y `encargo` con datos ordenados

**Files:**
- Create: `internal/encargo/vista.go`, `internal/encargo/vista_test.go`
- Modify: `internal/web/encargos.go` (usa `encargo.AVista` en lugar de `aJSON`; borra `encargoJSON`, `mensajeJSON`, `eventoJSON`)
- Modify: `cmd/cogo/tool_encargo.go`, `cmd/cogo/tool_encargo_test.go`

**Interfaces:**
- Produces: `type encargo.Vista struct` con exactamente los campos y tags JSON de hoy de `encargoJSON` (`id, titulo, pedido, proyecto, de, para, dueno, dueno_desde, padre, vueltas, estado, creado, novedad, hilo, entrega, historia`) más `Enlace string \`json:"enlace,omitempty"\``; `func encargo.AVista(e Encargo, entero bool) Vista` (mismo comportamiento que `aJSON`).
- Produces (contrato con clientes): `encargo` con `listar` → `structuredContent = {"encargos": [Vista sin pedido, hilo ni historia, con enlace]}`; con `ver`, `crear`, `tomar`, `soltar`, `comentar`, `entregar`, `aceptar`, `devolver`, `cancelar` → `{"encargo": Vista entera (con pedido, hilo, entrega; sin historia) y enlace}`.
- El enlace: `<X-Cogo-Base>/#encargos?id=<id>` (por ejemplo `/o/ab12/#encargos?id=14`), sólo si el pedido trae `auth.HdrBase`; es un camino, no una dirección entera (el cliente le pone su origen).

- [ ] **Step 1: Pruebas que fallan.** En `vista_test.go`, `TestAVistaListaSinTextos` (con `entero=false` no van `pedido`, `hilo`, `historia`) y `TestAVistaEntera`. En `tool_encargo_test.go`, `TestEncargoDatosOrdenados`: con el mismo armado que las pruebas existentes de la herramienta y un contexto con `X-Cogo-Base: /o/ab12`, `crear` devuelve `StructuredContent` con `encargo.id == 1`, `encargo.estado == "espera_ok"` (lo pide una llave con rol secretaria) y `encargo.enlace == "/o/ab12/#encargos?id=1"`; `listar` con `que: abiertos` devuelve `{"encargos": [...]}` con un elemento sin `pedido`; el `Content[0].Text` de cada respuesta es idéntico al de antes del cambio (compararlo contra `mostrarEncargo`/`listarEncargos`). `TestEncargoSinBaseSinEnlace`: sin el encabezado, `enlace` no aparece en el JSON. `TestEncargoErrorSinDatos`: `tomar` un id inexistente devuelve `IsError` y `StructuredContent == nil`.
- [ ] **Step 2:** Correr la suite (comando de Global Constraints). Expected: FAIL (no existe `AVista` ni `StructuredContent`).
- [ ] **Step 3:** Mover la vista a `internal/encargo/vista.go`, cambiar `internal/web/encargos.go` para usarla (las pruebas de la web no cambian) y sumar `StructuredContent` en `correrEncargo`/`registrarEncargo`. El encabezado se lee de la petición HTTP como ya hace `actorDe` con `X-Cogo-Quien` (mismo camino de contexto).
- [ ] **Step 4:** Suite completa. Expected: PASS, `gofmt -l` vacío.
- [ ] **Step 5:** Commit `feat(encargos): datos ordenados y enlace al visor en la herramienta encargo`.

### Task 2: `capture` y `search` con datos ordenados

**Files:**
- Modify: `cmd/cogo/tool_capture.go`, `cmd/cogo/tool_search.go` (o donde `search` arme su resultado en `serve.go`), sus pruebas.

**Interfaces:**
- Produces: `capture` → `{"guardada": true, "id": "<id>"}`; rechazo por secreto → `{"guardada": false, "motivo": "secreto"}` (el texto «⛔ Not stored…» queda igual).
- Produces: `search` → `{"resultados": [{"id", "proyecto", "tipo", "texto", "autor", "verificada", "color"}]}` donde `texto` es el cuerpo entero de la nota (`Body`), `autor` es `Note.Author` (vacío se omite) y `verificada` es `LastVerified` como `AAAA-MM-DD`. Respeta `project` y `limit` como hoy. Si la búsqueda por significado arma otro formato, devuelve el mismo `resultados`.

- [ ] **Step 1: Pruebas que fallan.** `TestCaptureDatosOrdenados` (guardada con id) y `TestCaptureSecretoDatosOrdenados` (un cuerpo con una clave de AWS de prueba: `guardada` false, `motivo` "secreto", texto igual que hoy). `TestSearchDatosOrdenados`: dos notas en proyectos `casa` y `otro`, `search` con `project: casa` devuelve una en `resultados` con su `texto` entero (más de 100 caracteres, sin recortar) y su `autor`.
- [ ] **Step 2:** Suite. Expected: FAIL.
- [ ] **Step 3:** Sumar `StructuredContent` en los dos resultados.
- [ ] **Step 4:** Suite. Expected: PASS.
- [ ] **Step 5:** Commit `feat(notas): datos ordenados en capture y search`.

### Task 3: El visor abre un encargo con `#encargos?id=N`, la 0.4.1 y la documentación

**Files:**
- Modify: `internal/web/assets/app.js` (donde hoy se lee `#encargos?agente=…`, alrededor de las líneas 773-780 y 4237-4241), `internal/web/web_test.go` o la prueba de assets que ya exista.
- Modify: `cmd/cogo/serve.go` (`version = "0.4.1"`), `internal/web/web.go` (`Version = "0.4.1"`), `plugins/cogo/.claude-plugin/plugin.json` (`"version": "0.4.1"`).
- Modify: `docs/deploy.md` (sección nueva «Datos ordenados para clientes (0.4.1)» después de la de 0.4.0), `README.md` y `README.es.md` (una línea), `COGO-para-agentes.md` si describe las respuestas.

**Interfaces:**
- Consumes: el enlace de Task 1.

- [ ] **Step 1:** En `app.js`, al entrar con `#encargos?id=N` (N entero positivo), abrir la pestaña Encargos y el modal de ese encargo con la misma función que usa tocar una fila; si el encargo no existe o N no es número, sólo la lista. Prueba: si el repo tiene pruebas del JS en el navegador, una que entre con `#encargos?id=1`; si no, `node --check` más una prueba manual con el hall local (`scripts/hall-local.sh` con `-buildvcs=false`), anotada en el reporte con lo que se vio.
- [ ] **Step 2:** Subir la versión en los tres lugares. Correr `go test ./cmd/cogo -run TestPlugin -buildvcs=false`. Expected: PASS.
- [ ] **Step 3:** Documentar el contrato de §Interfaces de las tareas 1 y 2 en `docs/deploy.md`: qué devuelve cada herramienta en `structuredContent`, que el enlace es un camino y que la 0.4.1 no pide pasos nuevos en EasyPanel.
- [ ] **Step 4:** Suite completa con `-race` y `node --check`. Expected: PASS, `gofmt -l` vacío.
- [ ] **Step 5:** Commit `feat: 0.4.1, el visor abre un encargo por su número`.
