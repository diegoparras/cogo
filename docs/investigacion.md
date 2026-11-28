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
