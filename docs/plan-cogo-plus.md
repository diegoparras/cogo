# Plan — COGO+

> Conectás tus IAs una vez. Se acuerdan de todo, no hacen nada grave sin
> prueba y gastan menos. No hay nada que configurar.

## Las tres promesas

1. **Se acuerdan.** Lo que una IA descubre, lo saben todas.
2. **No hacen macanas.** Nada grave sin prueba.
3. **Gastan menos.** Y te muestra cuánto, medido.

## Las reglas de diseño

- **Nada que configurar para empezar.** Cada perilla tiene un valor por defecto
  que funciona.
- **Una pantalla, tres cosas:** lo que se sabe · tu bandeja · lo que ahorraste.
- **Palabras de persona.** En la pantalla normal no aparecen "MCP", "lease",
  "retículo" ni "gateway".
- **Lo complejo existe, pero escondido** en el modo deidad (escribir *acepto*
  para entrar, como hoy).
- **Si no se explica en una frase, no entra en la primera versión.**

## Cómo se usa

**Instalar:** un comando o un clic. Se abre una página con tres pasos:
1. Nombre del proyecto y, si querés, tu repo de GitHub.
2. Tus claves de IA (opcional).
3. Conectar tus IAs: "Agregar a Claude", "Agregar a ChatGPT", "Usar con
   Cursor"… o copiar la dirección.

Listo. COGO+ lee la documentación del repo para no arrancar vacío.

**Todos los días:** nada. Solo te avisa cuando hay algo que decidir.

## Lo que decidimos por el usuario (valores por defecto)

| qué | por defecto |
|---|---|
| el freno | **modo observación** dos semanas: avisa, no frena. Después propone activarlo, con datos ("habría frenado 3 cosas; 2 eran correctas") |
| caché de los proveedores | encendido |
| qué sale hacia cada proveedor | los secretos nunca salen; lo demás sí |
| juez para ahorrar | Ollama si está; si no, apagado |
| consenso entre modelos | apagado (cuesta) |
| Guard y Xray | aplicación aparte, apagada |

Todo lo demás —las 32 perillas de hoy y las nuevas (tabla de ruteo, reglas de
destino, consenso, backend del juez)— vive en el modo deidad.

## Las fases

Cada fase termina en algo que se usa y tiene una prueba de "listo".

**Fase 0 · Recortar.** Palabras nuevas, perfil de 5 herramientas (consultar,
contar, preguntar, pedir permiso, ponerse al día), Guard y Xray afuera,
sala de guerra adentro del modo deidad.
*Listo cuando:* tres personas que no conocen COGO entienden la pantalla sin
explicación.

**Fase 1 · Enchufar y usar.** El asistente de tres pasos, conexión con un clic
(ya existe el `.mcpb` para Claude Desktop y `cogo agents` para código), skill
servida por MCP, importación automática del repo, dirección pública con login.
*Listo cuando:* de cero a Claude y ChatGPT conectados en menos de 5 minutos.

**Fase 2 · La puerta.** El gateway compatible con OpenAI y Anthropic, en modo
sombra: agrega el contexto, ordena para el caché y mide costo y resultado por
pedido.
*Listo cuando:* la pantalla muestra cuánto gastaste esta semana, medido.

**Fase 3 · Gastar menos.** Ruteo por riesgo con juez (Decisions de OpenAI, Jev
u Ollama), filtro de contexto, y comparación automática contra la línea de
base.
*Listo cuando:* ahorro medido mayor a cero sin bajar las tareas bien hechas.
*Hecho (2026-12-01):* mejoras con tres modos (apagado, experimento y
encendido). En experimento, la mitad de los pedidos va con la mejora y la otra
mitad sin ella, y la pestaña Gasto compara costo, caché, errores y respuestas
cortadas, con un veredicto que no opina con menos de 30 pedidos por grupo. Dos
mejoras: caché automático para Anthropic, y ruteo de lo simple a un modelo
barato con juez (Jev o un modelo vía `COGO_LLM_*`, por ejemplo Ollama).
Precios con fuente y sugerencias de ruteo desde el catálogo de Tokedex
(Artificial Analysis): destraba la comparación, que sin precios no opinaba.
*Pendiente:* Decisions de OpenAI, hasta que publiquen la forma del pedido. El
filtro de contexto queda **desaconsejado dentro de la puerta**: rompe el caché
y arriesga sacar algo necesario. La mejor palanca es la cabeza (que el modelo
lea el paquete de COGO en vez de re-investigar), y eso pasa por MCP, no por la
puerta. Y lo más importante: el criterio «listo cuando» se cumple con tráfico
real. Hasta juntar uso, el ahorro está construido, pero no medido.

**Fase 4 · El juez.** La bandeja, las disputas entre modelos, consenso solo
para lo irreversible e historial de a quién creerle.
*Listo cuando:* la bandeja resuelve disputas reales.
*Hecho (2026-12-01):* la pestaña **Tu bandeja** reemplaza a «Para revisar». Una
contradicción entre notas de dos IAs distintas es una disputa, y se falla con
un botón (A, B, las dos valen, ninguna): lo que pierde se retira y el fallo
queda en `.cogo/fallos.jsonl`. De ahí sale **a quién creerle**, por IA y por
tema, con el piso de Wilson; es solo para la persona, no toca colores. Los
permisos de clientes que no saben preguntar esperan en la bandeja y, aprobados,
sirven una sola vez y solo para la misma acción. El **consenso** para lo
irreversible está apagado de fábrica y solo puede frenar.
*Pendiente:* que lo cumpla el uso real. Hacen falta contradicciones detectadas
entre IAs de verdad, y eso necesita un modelo o Jev para el lint. Más adelante,
que una disputa nueva se le pregunte a la persona por elicitation en el momento,
en vez de esperar a que abra el visor.

## Lo que no entra (por ahora)

A2A, el estándar y su especificación, varias empresas en un servidor,
atestaciones in-toto, políticas Cedar. Están en `investigacion.md` para
después.

## Fase 5 · Las manos (agregada 2026-11-30)

Las herramientas se conectan una vez y las usan todas las IAs, por un portero
(agentgateway) que le pregunta a COGO+ antes de cada acción y le cuenta el
resultado. Incluye **convertir cualquier API en herramienta**: con OpenAPI la
convierte el portero; sin OpenAPI, una IA arma la descripción desde la
documentación y el dueño la revisa. El método HTTP fija cuánta prueba pide
cada acción, y toda herramienta nueva entra en cuarentena.
*Listo cuando:* GitHub, n8n y una API propia convertida funcionan desde dos
IAs distintas, con el freno en las escrituras.
*Hecho (2026-12-01):* COGO habla el contrato real de agentgateway
(`ext_mcp.proto`, gRPC) en `internal/portero`. Identifica a cada IA por su
token. Las herramientas nuevas o cambiadas quedan en cuarentena y no aparecen
en el listado. La clase sale del nombre, las anotaciones o el método HTTP. Lo
que no es lectura pasa por `authorize` y por la bandeja (una aprobación sirve
para la misma llamada, una vez). Hay permisos por IA. COGO pone las llaves y
saca el token de la IA. La pestaña **Herramientas** conecta, aprueba, convierte
APIs (con borrador del modelo) y arma la configuración de agentgateway, que
valida contra su esquema oficial.
Las apps de chat entran con login por `https://tu-dominio/herramientas/mcp`:
COGO es la única puerta pública, con una llave que sirve solo para las
herramientas, y agentgateway queda adentro de la red.
*Pendiente:* probarlo con agentgateway corriendo (no se pudo ejecutar su
binario en esta sesión) y con GitHub, n8n y una API real desde dos IAs, una de
ellas por login (ChatGPT web).
