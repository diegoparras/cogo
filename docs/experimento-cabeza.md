# Experimento: la cabeza de COGO+ (2026-11-30)

**Pregunta:** ¿un modelo chico puede resumir sesiones reales en tarjetas formato
COGO, y una sesión nueva trabaja bien con ellas en lugar del historial?

**Material:** 4 sesiones de Claude Code del proyecto SecretarIA (3 de maquetas y
la de Aprobaciones, esta última leída a medias). Solo el texto de las charlas,
sin salidas de herramientas. Nombre del dueño tapado.

**Método:** un examinador armó 12 preguntas con sus respuestas, leyendo el
historial y sin ver las tarjetas. Distintos asistentes, todos con el mismo
modelo (Sonnet), respondieron con distinto contexto. Un juez corrigió a ciegas:
2 correcta, 1 parcial, 0 "No sé", −1 inventada.

## Resultados

| contexto | puntos /24 | % | inventadas | tokens del proyecto* | tiempo |
|---|---|---|---|---|---|
| nada | 0 | 0% | 0 | — | 6 s |
| tarjetas v1 (37, 11 KB) | 16 | 67% | 0 | ~8 mil | 18 s |
| tarjetas v2 (111, 33 KB) | 22 | 92% | 0 | ~20 mil | 15 s |
| tarjetas v2 + abrir el original (abrió 1) | **23** | **96%** | 0 | ~22 mil | 19 s |
| historial completo (texto) | 23 | 96% | 0 | ~54 mil | 112 s |

\* Tokens del asistente menos los ~66 mil que gasta cualquiera solo en arrancar.

**Costo de armar las tarjetas, una sola vez, con Haiku:** v1 ~140 mil tokens,
v2 ~179 mil tokens.

**Qué cambió de v1 a v2:** dos pasadas por sesión (la segunda busca datos
concretos que faltaron), cantidad proporcional al contenido y un ancla al
mensaje original en cada tarjeta.

**Consistencia del juez:** las tarjetas v1 y el historial sacaron el mismo
puntaje en las dos corridas (16 y 23).

## Conclusión

Las tarjetas v2 con ancla igualan al historial completo con ~40% de los tokens
y ~6 veces más rápido, sin inventar nada. El ancla se usó una sola vez y alcanzó
para cerrar el único hueco.

## Límites

- Una sola corrida, 12 preguntas, 4 sesiones.
- El examen salió del mismo historial, lo que favorece a esa condición.
- Comparamos contra el texto solo. Con las salidas de herramientas (megabytes)
  el historial real pesa mucho más; las tarjetas crecen con lo que se sabe, no
  con lo largo de la historia.
- La sesión de Aprobaciones se leyó a medias en todas las condiciones.
- El juez descontó un punto a v2 y al historial por un criterio estricto
  (la P3); sin ese criterio, 23, 24 y 24.

---

# Prueba grande (2026-11-30)

**Diseño:** examen hecho desde lo que necesitó una sesión *posterior* (30
preguntas, 20 marcadas como necesidad real), tarjetas hechas solo con las
sesiones *anteriores*. Dos modelos respondiendo (Haiku y Sonnet), 3 corridas
por condición, 2 jueces a ciegas. El relevamiento excluyó 26 sesiones por
seguridad; solo un proyecto (SecretarIA: 4 anteriores + 1 posterior) tenía
sesiones suficientes.

**Ronda 1 (falló):** el resumidor (uno solo, para las 4 sesiones) leyó solo la
primera página de cada sesión: 38 tarjetas. Tarjetas 26–27%, tarjetas + ancla
33–38%, historial 95–97%.

**Ronda 2 (corregida):** un resumidor por sesión y el guion verifica que leyó
todas las páginas (si no, repite). 177 tarjetas, 48 KB, ~62 mil caracteres de
texto cubiertos. Mismo examen.

| contexto | Haiku | Sonnet | inventadas |
|---|---|---|---|
| nada | 0% | 0% | 0 |
| tarjetas | 84% | 88% | 0 |
| tarjetas + ancla (hasta 20) | 86% | **94%** | 0 |
| historial completo (texto) | 95% | 97% | 0 |

- Acuerdo entre jueces: 99,8%. Dos respuestas de la ronda 1 mezcladas como
  calibración sacaron la misma nota (96,7%).
- Variación entre corridas: ±3 puntos.
- Sonnet abrió 3–7 originales; Haiku 3–4 y aprovechó menos el ancla.

**Lecciones:**
1. La lectura la tiene que hacer y verificar el código, no el modelo: solo
   eso llevó las tarjetas de 27% a 84–88%.
2. Con tarjetas + ancla, Sonnet queda a 3 puntos del historial completo.
3. Cero respuestas inventadas en todas las pruebas.
4. Tamaño: las tarjetas (48 KB) casi no son más chicas que el *texto* de las
   charlas (~62 mil caracteres). Contra el registro completo de las sesiones
   (~15,5 MB con salidas de herramientas) son ~300 veces más chicas. Buena
   parte del tamaño es repetición de campos (fuente, ancla, idioma) en cada
   tarjeta: hay que adelgazar el formato.

**Límites:** un solo proyecto; la sesión "posterior" corrió en parte en
paralelo con las anteriores; un solo examinador.
