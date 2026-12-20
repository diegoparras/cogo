# El edificio de oficinas: diseño

20/12/2026. Rama `edificio` de COGO. Lo lleva la sesión del cerebro de SecretarIA, que se hace cargo de COGO desde el
18/12.

## 1. Lo que pidió Diego

- 17/12: COGO es «un edificio con oficinas infinitas que guarda las relaciones entre ellas».
- 18/12, sobre el edificio: «hacé que pueda».
- 18/12, sobre qué es una oficina y qué ve quien administra: «sigo tus recomendaciones pero me gustaría que pueda haber
  oficinas compartidas». Las recomendaciones eran:
  - una oficina por dueño, con varios agentes adentro;
  - COGO no guarda nada legible de SecretarIA: SecretarIA manda sólo huellas y el contenido queda cifrado de su lado.
- 18/12: aprobó la maqueta v2 de las oficinas, con dos vistas que se eligen desde la cinta:
  - el edificio en corte;
  - el hall con directorio.

  Está en el repo de SecretarIA, en `docs/superpowers/specs/mockups/2026-12-18-almacen-y-oficinas.html`, pestaña
  «Las oficinas de COGO». La maqueta ya trae una sala compartida, «Casa», con las llaves de Diego y de misecretaria.
- 20/12: «Armá el diseño con tus recomendaciones».

## 2. Para qué

Hoy hay una sola instalación de COGO, la de Diego (app `cogo` del proyecto `escriba`). Con el esquema de hoy, cada
oficina más sería otra instalación, y cada una necesita:
- un servicio en EasyPanel;
- un volumen;
- un dominio;
- un login.

Además, dos instalaciones no saben nada una de la otra. Diego quiere tres cosas:

1. **Muchas oficinas sin trabajo de servidor por cada una.** La suya, la de su señora, la de cada SecretarIA que venga.
2. **Oficinas compartidas:** un lugar con varios dueños para lo que es de todos. La maqueta da el ejemplo de la casa,
   con Diego y su señora.
3. **Relaciones entre oficinas,** que nacen con el OK de las dos.

Este diseño arma el edificio con esas tres cosas. Después vienen, cada uno con su diseño:
- la Colmena y los encargos, que usan las oficinas y los vínculos de acá;
- COGO+.

## 3. Lo que tiene que pasar

1. **Un solo servicio de COGO aloja muchas oficinas.** Cada oficina tiene su propio vault, sus parámetros, su journal,
   su auditoría y sus llaves. Nada de una se mezcla con otra.
2. **Una sola dirección para los agentes.** Un agente usa siempre `https://<dominio>/mcp`. Su llave decide a qué
   oficina entra.
3. **Personas y oficinas:**
   - el edificio tiene una lista de personas, que maneja quien lo administra;
   - cada persona tiene su oficina personal;
   - cualquier persona puede abrir una oficina compartida e invitar a otras personas del edificio;
   - la persona invitada entra sólo si acepta.
4. **Dentro de cada oficina, dos papeles:**
   - **titular:** maneja las llaves, los miembros, los parámetros y los vínculos;
   - **miembro:** usa la oficina y maneja sólo sus propias llaves.

   En una oficina personal la única titular es su persona.
5. **Vínculos entre oficinas:** los propone una titular de una oficina, los acepta una titular de la otra y los corta
   cualquiera de las dos. Cada oficina ve sólo los suyos.
6. **La portería prende una oficina cuando alguien la usa y la apaga cuando queda quieta.** Una oficina se puede marcar
   como siempre prendida.
7. **El hall:** la página donde cada persona ve sus oficinas, entra a la que quiere y maneja llaves, miembros y
   vínculos. Tiene las dos vistas de la maqueta.
8. **Se tapan los huecos de hoy:**
   - entra sólo quien está en la lista del edificio;
   - el nombre de una llave no se repite dentro de una oficina;
   - una llave revocada queda en el registro, no se borra;
   - una llave puede tener alcance por herramienta.
9. **El COGO de hoy pasa a ser la oficina personal de Diego.** No se mueve ningún archivo y los agentes que ya usan
   llaves emitidas siguen entrando igual.
10. **COGO suelto sigue igual.** El que clona el repo y corre `cogo serve` no ve ningún cambio.

## 4. Lo que no entra

- **La Colmena y los encargos.** Usan lo de acá, pero se diseñan aparte, rehaciendo el diseño de la rama
  `colmena-y-encargos`. Lo que ese diseño tenía en la sección 7.6 queda repartido así:
  - acá entran el alcance por herramienta, los nombres únicos y la lista de quién entra;
  - el rol de cada llave y el techo de las llaves «de afuera» quedan para la Colmena.
- **COGO+.**
- **Guard y Xray en la portería.** La maqueta los dibuja en la planta baja. En este diseño siguen siendo herramientas
  de cada oficina, como hoy. Ponerlos en la entrada, revisando todo lo que llega, es una idea para después.
- **Cifrar los vaults en el disco.** Sigue como hoy (sección 7.10).
- **Lo que hace SecretarIA en COGO** (huellas, `estado`, el resolvedor `secretaria://`). Está en el diseño del cerebro.
  Para SecretarIA una oficina sigue siendo una dirección y una llave.
- **Más de una réplica.** El edificio corre en un solo contenedor, como hoy.
- **Jev, GitHub y Anonimal configurables por oficina.** Hoy se configuran sólo por entorno. En esta vuelta los tiene
  sólo la oficina de Diego (sección 7.7).
- **Una llave de máquina con permiso de titular** para las demás oficinas, por ejemplo para `cogo run`. Va con los
  roles de la Colmena.
- **Traer al edificio otras instalaciones de COGO.** Hoy no hay otras. Si aparece una, se suma un comando para
  importarla.

## 5. Lo que no puede pasar

- **Que dos oficinas se mezclen.** Ninguna oficina puede ver ni cambiar los parámetros, el journal, las notas, las
  llaves o la auditoría de otra. Por eso corre un proceso por oficina (sección 6).
- **Que una oficina lea archivos de otra por una ruta.** Todos los procesos corren con el mismo usuario del sistema, así
  que el proceso solo no alcanza: hoy una nota puede citar como prueba una ruta absoluta (`/vault/x.md:1-20`) y, al
  verificarla, COGO copia ese pedazo adentro de la nota. En modo `--detras-de-porteria` una oficina sólo lee archivos
  dentro de su propia carpeta (sección 7.6).
- **Que alguien entre a una oficina de la que no es titular ni miembro.** Tampoco quien administra el edificio entra
  por la web si no está adentro. Lo que puede hacer en el disco se dice tal cual en la sección 7.10.
- **Que un proceso de oficina se pueda llamar sin pasar por la portería.** Escucha sólo en la máquina (loopback) y exige
  el secreto que le da la portería al prenderlo.
- **Que una llave entre a otra oficina que la suya.** Una llave pertenece a una sola oficina, para siempre.
- **Que una oficina compartida quede sin titular** mientras tenga miembros.
- **Que se pierdan notas por irse o por cerrar.** Quien se va deja lo que escribió. Una oficina cerrada se guarda 30
  días antes de borrarse.
- **Que el edificio no arranque o deje de andar por una oficina rota.** Si una oficina se cae seguido, queda marcada
  «con problemas» y las demás siguen.
- **Que se rompa lo que hoy anda.** SecretarIA, Claude Code y el resto de los agentes que usan una llave emitida siguen
  con la misma dirección y la misma llave.

## 6. Formas consideradas

1. **Una portería y un proceso de COGO por oficina (la elegida).** La portería recibe todo, sabe qué llave y qué
   persona va a qué oficina, y le pasa el pedido al proceso de esa oficina.
   - A favor: COGO no cambia por dentro. Su estado global ya está probado y queda aislado por proceso. Una oficina
     rota no tira las demás.
   - En contra: cada proceso prendido gasta memoria, y el primer pedido a una oficina apagada tarda más. Las dos cosas
     se manejan apagando lo quieto (sección 7.7).
2. **Muchas oficinas en un solo proceso.** Habría que sacar el estado global de COGO:
   - `pars` en `cmd/cogo/motor.go`;
   - los ganchos de `internal/core`: `SetMotor`, `SetVentanas`, `SetUso`, `SetDiasSinConsultar`, `SetWriteHook`,
     `SetArtifactChecker`, `SetGitHubResolver`, `SetAjusteDeTier` y `SetCaracteresDistintivos`;
   - `journal.SetTechoDeCheck`, `accion.SetClasificadorExterno`, `importar.SetClasificador`,
     `lint.SetJuezDeContradicciones` y `parametros.SetRegistro`.

   Es una reforma grande de todo el núcleo. Un olvido mezcla los parámetros de dos oficinas sin que nadie lo note.
   Gasta menos memoria, pero el riesgo no lo vale para un edificio de pocas decenas de oficinas.
3. **Un servicio de EasyPanel por oficina, con un directorio arriba.** Es lo de hoy, más una lista. Cada oficina nueva
   sigue siendo trabajo de servidor, y las oficinas compartidas y los vínculos no tienen dónde vivir.

## 7. Cómo

### 7.1 Las piezas

- **`cogo edificio`,** el comando nuevo: la portería.
  - Atiende el puerto público.
  - Autentica a las personas (Lockatus) y las llaves.
  - Guarda personas, oficinas, membresías, llaves y vínculos.
  - Prende y apaga los procesos de las oficinas.
  - Sirve el hall.
  - Pasa cada pedido a la oficina que corresponde.
- **`cogo serve`, con una opción nueva `--detras-de-porteria`:** el proceso de una oficina.
  - Escucha sólo en loopback.
  - No autentica a nadie: confía en lo que le manda la portería y exige el secreto de ese proceso en cada pedido.
  - Sin la opción, `cogo serve` es exactamente el de hoy (punto 10 de la sección 3).

### 7.2 Dónde vive cada cosa

- **`/edificio`:** un volumen nuevo, la carpeta de la portería:
  - `personas.json`;
  - `oficinas.json`, con su membresía;
  - `llaves.json`, con el hash sha256 del secreto, como hoy;
  - `vinculos.json`;
  - `auditoria.jsonl`: lo que pasa en la portería;
  - `oficinas/<id>/`: el vault de cada oficina nueva;
  - `cerradas/<id>-<fecha>/`: las oficinas cerradas, durante sus 30 días.
- **`/vault`:** el volumen de hoy. Sigue siendo el vault de la oficina personal de Diego, sin mover nada.
  `oficinas.json` guarda la carpeta de cada oficina, así que una oficina puede vivir fuera de `/edificio/oficinas`.

Lo de cada oficina sigue en su `.cogo/`, como hoy: `llm.json`, `uso.json`, el journal, los parámetros, la auditoría y
Jev. Lo único que sale de ahí es `tokens.json`: las llaves pasan a la portería.

### 7.3 Personas: quién entra al edificio

- **Quién administra el edificio:** los correos de la variable `COGO_ADMINS`, separados por comas. Sin esa variable, el
  edificio no arranca y lo explica, como hoy hace `checkExposure` cuando falta autenticación.
- **La lista de personas** la maneja quien administra el edificio, desde el hall: agrega, saca y ve. Cada persona tiene:
  - correo;
  - nombre;
  - fecha de alta;
  - su oficina personal.
- **Al agregar una persona** se crea su oficina personal, con ella como titular.
- **El login:**
  - es con Lockatus, como hoy, con un solo cliente para todo el edificio;
  - un correo que no está en la lista ni en `COGO_ADMINS` ve «Esta cuenta no tiene acceso a este edificio» y no se le
    crea sesión;
  - la lista se vuelve a mirar en cada pedido, así que sacar a alguien corta sus sesiones abiertas.
- **Sacar a una persona:**
  - se revocan sus llaves en todas las oficinas;
  - deja las oficinas compartidas;
  - su oficina personal se cierra, con sus 30 días (sección 7.4).

  Si se la vuelve a agregar dentro de esos 30 días, se le reabre su oficina personal anterior, con las llaves
  revocadas. Pasados los 30 días, se le crea una nueva.

  Si era la única titular de una compartida con más miembros, pasa a titular el miembro más antiguo, y queda en la
  auditoría.
- **Quien administra el edificio no es titular de nada por serlo.** Para entrar a una oficina tiene que estar adentro,
  como cualquiera.

### 7.4 Oficinas

- **Cada oficina tiene:**
  - un id fijo, en minúsculas, con números y guiones, que es su dirección;
  - un nombre que se puede cambiar;
  - su tipo: personal o compartida;
  - su carpeta;
  - sus titulares y sus miembros;
  - si está siempre prendida;
  - cuándo se creó y cuándo se usó por última vez.
- **Personal:** una sola titular, que es su persona, y nadie más. No se invita a nadie. Para compartir se abre una
  compartida. Así la oficina personal, que es donde vive la SecretarIA de cada uno, nunca tiene a otra persona adentro.
- **Compartida:**
  - cualquier persona del edificio la abre desde el hall y queda como titular;
  - una titular invita a otras personas del edificio escribiendo su correo, no eligiéndolas de una lista;
    Corregido el 20/12 al construirlo: se escribe el correo en vez de elegir de una lista, para no mostrarle a cada
    titular todos los correos del edificio.
  - la invitación espera en el hall de la invitada, que la acepta o la rechaza;
  - la invitada entra como miembro, y una titular la puede pasar a titular o volver a miembro;
  - puede haber varias titulares.
- **Irse de una compartida:**
  - cualquiera se puede ir;
  - sus llaves en esa oficina se revocan;
  - lo que escribió queda, firmado con su nombre como hoy;
  - la última titular no se puede ir si quedan miembros: antes tiene que nombrar a otra titular;
  - si está sola, irse es cerrarla.
- **Cerrar una oficina:**
  - lo pide una titular;
  - en una compartida con varias titulares, se cierra cuando todas confirmaron; el pedido vence a los 7 días;
  - al cerrarse, se apaga, se revocan sus llaves, se cortan sus vínculos y su carpeta pasa a `cerradas/`;
  - durante 30 días cualquier ex titular la reabre desde el hall, con las llaves revocadas;
  - a los 30 días se borra sola;
  - la oficina personal de una persona que sigue en el edificio no se cierra: se cierra al sacar a la persona.

### 7.5 Llaves

Las llaves de todas las oficinas viven en la portería. Cada llave tiene:
- un id;
- su oficina, que no cambia nunca;
- un nombre, único dentro de su oficina; crear otra con un nombre en uso se rechaza;
- quién la creó (el correo);
- el hash sha256 del secreto;
- cuándo se creó y cuándo se usó por última vez;
- el vencimiento;
- si es de solo lectura;
- su alcance: la lista de herramientas MCP que puede usar; vacía quiere decir todas;
- si está revocada, cuándo y quién la revocó.

**Reglas:**
- Una titular crea y revoca cualquier llave de su oficina. Un miembro crea llaves y revoca sólo las que creó él.
- **Revocar no borra.** La llave queda en la lista como revocada y deja de entrar. Su nombre no se puede volver a usar
  en esa oficina, para que la auditoría nunca confunda a dos agentes.
- **El secreto se ve una sola vez,** al crearla. Va con el botón para mostrar u ocultar y el de copiar.
- **Una llave que intenta una herramienta fuera de su alcance** se rechaza en la portería, antes de llegar a la oficina,
  y queda en la auditoría de la portería como rechazada.
- **Las llaves sólo entran por `/mcp`.** Los `/api/` de las oficinas y del hall les contestan 403. Hoy una llave
  emitida ya no administra (`auth.EsAdmin`); así tampoco puede esquivar el alcance por la API de la web.
- **El límite de pedidos** pasa a la portería, por llave y por IP, con los mismos números de hoy: 10 por segundo con
  ráfagas de 40 por llave, y 20 con ráfagas de 60 por IP.
- **La identidad de una llave dentro de su oficina** sigue siendo `token:<nombre>`, la misma que hoy anota la
  auditoría.

**La llave raíz** (`COGO_MCP_TOKEN`):
- en `/edificio/api` puede lo mismo que quien administra el edificio en el hall, y nada más:
  - las personas;
  - ver las oficinas;
  - «Siempre prendida» y «Volver a intentar».

  No crea oficinas ni llaves de otros, porque quien administra el edificio no entra a las oficinas.
- además sigue entrando a la oficina personal de Diego exactamente como hoy, para no cortar nada:
  - por `/mcp`;
  - por los `/api/` de esa oficina, como titular, con `X-Cogo-Quien: root`. Así sigue andando `cogo run`, que
    sincroniza con `POST <base>/api/journal/importar` y hoy necesita la raíz;
  - en el edificio, `/mcp` y `/api/...` sin `/o/<id>` adelante y con la raíz van a la oficina de Diego, así que
    `cogo run` no cambia de dirección;
- el hall le avisa a Diego que la raíz todavía entra a su oficina y le ofrece crear una llave para cada agente.

Las demás oficinas no tienen credencial de máquina con permiso de titular, así que en esta vuelta `cogo run` no
sincroniza con ellas. Una llave con ese permiso es del diseño de la Colmena, con los roles.

### 7.6 Un pedido, de punta a punta

**Un agente (MCP):**
1. Llega `POST /mcp` con `Authorization: Bearer <secreto>`.
2. La portería busca la llave por su hash y descarta las vencidas y las revocadas. También mira el límite de pedidos y
   el alcance de la herramienta.
3. Prende la oficina de la llave si está apagada (sección 7.7).
4. Le pasa el pedido al proceso de esa oficina con:
   - `X-Cogo-Secreto`: el secreto de ese proceso;
   - `X-Cogo-Quien`: `token:<nombre>`;
   - `X-Cogo-Solo-Lectura`: si es de solo lectura;
   - `X-Cogo-Titular`: siempre falso para una llave.
5. La oficina ejecuta la herramienta como hoy. Su auditoría anota a quien la portería le dijo.

`/o/<id>/mcp` también se acepta, pero si la llave no es de esa oficina contesta 403. Sirve para que la dirección diga a
qué oficina se apunta.

**Una persona (web):**
1. Entra a `/`, que es el hall. Sin sesión, va al login de Lockatus.
2. Elige una oficina y va a `/o/<id>/`.
3. La portería mira que sea titular o miembro de esa oficina, saca `/o/<id>` del camino y le pasa el pedido al proceso
   con:
   - `X-Cogo-Quien`: `user:<correo>`;
   - `X-Cogo-Titular`: si es titular.
4. Dentro de la oficina, `auth.EsAdmin` es verdadero sólo para una titular. Un miembro usa el visor, pero no toca:
   - los parámetros;
   - la configuración del modelo;
   - las raíces de evidencia (`/api/evidence-roots`);
   - la auditoría;
   - el export;
   - borrar notas para siempre (`/api/delete`, la purga);
   - el mandato, que son las líneas rojas (`/api/mandate`).

   Las dos últimas hoy no son rutas de administración. En modo `--detras-de-porteria` pasan a serlo, porque en una
   compartida borrar o cambiar las líneas rojas afecta a todos.

El visor de hoy (`internal/web/assets/app.js`) pide `/api/...` con caminos absolutos. Tiene que pasar a usar caminos
relativos a la oficina en la que está, tomados de `<base>` o de un dato de la página.

**Dentro de la oficina, en modo `--detras-de-porteria`:**
- se rechaza con 401 todo pedido sin el `X-Cogo-Secreto` correcto, comparado en tiempo constante;
- el panel de llaves se esconde y sus rutas contestan 404, porque las llaves viven en la portería;
- el login, los límites de pedidos y `checkExposure` no corren: ya los hizo la portería;
- **una prueba citada con una ruta** (`file://`, una ruta absoluta o una que sube con `..`) se resuelve sólo si cae
  dentro de la carpeta de la oficina. Si cae afuera, la prueba queda rota, sin leer el archivo. Esto toca
  `resolveRefPath` en `internal/core/evidence.go`;
- **las raíces de evidencia** que una titular agrega en `/api/evidence-roots` tienen que estar dentro de la carpeta de
  la oficina. Fuera de ella se rechazan.

### 7.7 Prender y apagar oficinas

- **Al primer pedido,** la portería:
  1. arranca `cogo serve --detras-de-porteria --http 127.0.0.1:<puerto>` con `COGO_VAULT` en la carpeta de la oficina
     y un secreto nuevo;
  2. espera a que conteste `/healthz`, hasta 10 segundos;
  3. le pasa el pedido.

  Si llegan varios pedidos juntos a una oficina apagada, la prende una sola vez y los demás esperan.
- **El ambiente del proceso es una lista de lo permitido,** no de lo prohibido. Recibe sólo:
  - `PATH`, `HOME` y `TZ`;
  - `COGO_VAULT`, apuntando a su carpeta;
  - `COGO_AUDIT_MAX` y `COGO_MOTOR`;
  - el secreto de ese proceso.

  Nada más. Así una oficina no gasta las claves de otra: ni el modelo (`COGO_LLM_*`, `COGO_EMBED_MODEL`), ni Jev
  (`COGO_JEV_*`), ni GitHub (`COGO_GITHUB_TOKEN`), ni Anonimal (`ANONIMAL_*`), ni `COGO_EVIDENCE_ROOT`.
- **Las oficinas nuevas:**
  - configuran su modelo en su panel (`.cogo/llm.json`), como hoy;
  - arrancan sin Jev, sin GitHub y sin Anonimal, que hoy sólo se configuran por entorno. Configurarlos por oficina
    queda para después (sección 4).
- **La excepción es la oficina personal de Diego.** Se marca en `oficinas.json` con `hereda_entorno` y recibe todas las
  variables del contenedor menos las del login y del edificio: `COGO_MCP_TOKEN`, `AUTH_MODE`, `LOCKATUS_*`,
  `SECRET_KEY`, `COOKIE_SECURE`, `COGO_TRUSTED_PROXIES`, `COGO_ALLOW_INSECURE`, `COGO_ADMINS` y `COGO_EDIFICIO_*`.
  Así conserva el modelo, Jev, GitHub, Anonimal y su raíz de evidencia, y no cambia nada al pasar al edificio. A su
  `COGO_EVIDENCE_ROOT` no le aplica el límite de la carpeta de la sección 7.6, porque ya es de hoy y la puso Diego.
- **Se apaga** tras 15 minutos sin pedidos, con un aviso para que termine lo que está haciendo y, a los 10 segundos, a
  la fuerza.
- **Siempre prendida:** la marca una titular o quien administra el edificio. Nunca se apaga por quieta. Es para la
  oficina de una SecretarIA, por el arranque en frío que menciona el diseño del cerebro.
- **Tope de oficinas prendidas:** `COGO_EDIFICIO_MAX_PRENDIDAS`, 20 por defecto.
  - Al llegar al tope, se apaga la que lleva más tiempo quieta, nunca una siempre prendida.
  - Si todas están trabajando, se contesta 503 con `Retry-After: 5`.
- **Si un proceso se cae,** el próximo pedido lo vuelve a prender.
  - Tres caídas en 5 minutos la marcan «con problemas».
  - Desde ahí contesta 503 con ese motivo hasta que una titular o quien administra toque «Volver a intentar» en el
    hall.
  - Las demás oficinas no se enteran.
- **Al apagarse el edificio,** se apagan todas las oficinas, con el mismo aviso y la misma espera.
- **La salida de cada proceso** va al log del contenedor con el id de su oficina adelante. Esa salida no lleva
  contenido de notas, igual que hoy.

### 7.8 Vínculos entre oficinas

- **Un vínculo une dos oficinas.** Lo propone una titular de A escribiendo la dirección de B, que le pasó alguien de B.
  Nadie ve un directorio de las oficinas ajenas.
- **Estados:**
  - propuesto: espera en el hall de las titulares de B;
  - activo: lo aceptó una titular de B;
  - rechazado;
  - cortado: lo cortó cualquiera de las dos.

  Todo queda en la auditoría de la portería.
- **Quién ve el nombre de la otra oficina:** la que recibe el vínculo (B) ve el nombre de A desde la propuesta, porque A
  se dio a conocer al proponer. La que propone (A) ve el nombre de B sólo si el vínculo llegó a estar activo alguna vez, y
  lo sigue viendo aunque después se corte; antes, sólo la dirección que escribió.

  Corregido el 20/12 al construirlo: así proponer y cortar no sirve para averiguar cómo se llama una oficina ajena.
- **Cada oficina ve sólo sus vínculos.** Quien administra el edificio ve todos (sección 7.10).
- **Para qué sirve en esta vuelta:** es el permiso para que las dos oficinas se pidan cosas. Los encargos entre oficinas
  lo van a usar. Por ahora no se expone por MCP.
- **Compartir memoria es otra cosa:** para eso está la oficina compartida. Un vínculo no deja ver las notas de la otra.

### 7.9 El hall

Es la cara del edificio y sigue la maqueta v2 aprobada:
- la cinta arriba, con «Ver como»: el edificio en corte o el hall con directorio;
- cada piso es una oficina de la persona;
- la portería, en la planta baja;
- las compartidas, arriba, con su rayado;
- al elegir una, su detalle, que es el mismo en las dos vistas.

**Lo que ve cada persona:**
- sus oficinas, con:
  - nombre;
  - tipo;
  - titulares y miembros;
  - sus llaves;
  - el semáforo de sus notas, que pide al proceso sólo si está prendida; apagada, muestra el último que vio;
  - cuándo se usó;
- las invitaciones y los vínculos que esperan su respuesta;
- «Abrir una oficina nueva» (compartida).

**Lo que ve una titular, además:**
- los miembros, para invitar, cambiar el papel y sacar;
- las llaves, con:
  - crear (modal propio con nombre, vencimiento, solo lectura y alcance);
  - revocar;
  - el secreto que se ve una vez, con ojito y copiar;
- los vínculos;
- «Siempre prendida»;
- «Cerrar la oficina».

**Lo que ve quien administra el edificio, además:**
- las personas;
- todas las oficinas, con:
  - nombre;
  - tipo;
  - titulares;
  - cantidad de miembros;
  - tamaño;
  - si está prendida;
  - si está con problemas;
- todos los vínculos;
- la auditoría de la portería;
- las oficinas cerradas, con cuándo se borran.

**Reglas de la interfaz:**
- toda tabla (personas, oficinas, llaves, miembros, vínculos, auditoría) lleva el paginador de la regla de Diego:
  - 10, 25, 50, Todas y Personalizado, de 1 a 1000;
  - 25 por defecto;
  - el rango visible, «26–50 de 690»;
  - los botones de página;
  - se recuerda por tabla en el navegador;
  - vuelve a la página 1 al filtrar u ordenar;
- confirmaciones y formularios en modales propios, nunca `confirm()` del navegador;
- todo texto que viene de una persona o de un agente (nombres de oficinas, de llaves, de personas) se pinta con
  `textContent`, nunca con `innerHTML`.

### 7.10 Lo que ve quien administra el edificio

Dicho tal cual, para el hall y para la guía de instalación:
- **Por la web,** quien administra el edificio no entra a ninguna oficina en la que no está. Ve de cada una nombre,
  tipo, titulares, cantidad de miembros, tamaño y estado, y ve todos los vínculos. Los vínculos dicen quién se relaciona
  con quién, así que son sensibles.
- **En el disco, puede leer todo.** Los vaults son Markdown sin cifrar, como hoy. Quien administra el servidor lee
  cualquier oficina, incluida la compartida y la personal de otra persona.
- **De SecretarIA no hay nada legible,** por el diseño del cerebro: sólo ids, fechas, tipos, colores y pruebas que
  apuntan a SecretarIA.
- **Lo que escriben Claude Code, Codex u otros agentes sí es legible.**
- **Lo que se borra deja rastro.** El journal de cada oficina es de sólo agregar: una nota borrada sale del vault, pero
  queda que existió.
- **Una oficina cerrada se puede leer en el disco durante sus 30 días.**

### 7.11 El paso desde el COGO de hoy

Lo hace `cogo edificio` la primera vez que arranca y no encuentra la marca `migrado.json` en `/edificio`:
1. Crea la persona de cada correo de `COGO_ADMINS`.
2. Crea la oficina personal de Diego apuntando a `/vault`, con `hereda_entorno`. Diego es el primer correo de
   `COGO_ADMINS`; si hay más de uno, el que lo arma lo decide con una variable, `COGO_DUENO_DEL_VAULT`.
3. Copia cada llave de `/vault/.cogo/tokens.json` a `llaves.json` como llave de esa oficina:
   - mismo hash, nombre, vencimiento y solo lectura;
   - alcance vacío;
   - creada por Diego.

   Si hay nombres repetidos, al segundo le agrega « (2)» y lo anota en la auditoría. Las dos siguen entrando con su
   secreto.
4. No borra ni cambia `tokens.json`, para que volver a `cogo serve` siga andando (sección 9).
5. Anota todo en la auditoría de la portería.

Si ya está la marca `migrado.json`, no hace nada de esto.

Corregido el 20/12 al construirlo: «ya migrado» no se decide por la existencia de `oficinas.json` sino por la marca
`migrado.json`, que se escribe después de que la migración salió bien. El motivo: el deshacer y el vencimiento escriben
`oficinas.json` aunque no haya habido migración. Sin la marca y con algo a medias (un corte en medio de guardar),
completa lo que falte sin duplicar nada, y una llave revocada no resucita. Sin la marca, con cosas en el edificio y sin
la oficina del vault de hoy, no arranca y lo explica.

### 7.12 Lo que no cambia en las herramientas

Las 16 herramientas de una oficina siguen iguales: `capture`, `recall`, `pack`, `search` y las demás. Una oficina no
sabe que está en un edificio, salvo por el modo `--detras-de-porteria`.

## 8. Pruebas

**Portería** (unitarias, sin procesos de verdad):
- una llave entra sólo a su oficina:
  - `/o/<otra>/mcp` da 403;
  - revocada o vencida da 401;
- crear una llave con un nombre en uso, aunque esté revocada, se rechaza;
- revocar deja la llave en la lista como revocada;
- una herramienta fuera del alcance se rechaza y queda anotada;
- una llave en `/api/` da 403;
- un correo fuera de la lista no recibe sesión;
- sacarlo de la lista corta su sesión en el pedido siguiente;
- sacar a una persona:
  - revoca sus llaves en todas las oficinas;
  - la saca de las compartidas;
  - si era la única titular de una compartida, pasa a titular el miembro más antiguo;
  - cierra su personal;
- la invitación entra sólo al aceptarla, y una rechazada no da acceso;
- la última titular no se puede ir con miembros adentro;
- cerrar con varias titulares espera a todas, y el pedido vence a los 7 días;
- una oficina cerrada:
  - se reabre dentro de los 30 días;
  - se borra a los 30;
  - sus llaves siguen revocadas al reabrirla;
- un miembro no revoca la llave de otro;
- un miembro no es administrador dentro de la oficina (`X-Cogo-Titular` falso);
- quien administra el edificio no entra por la web a una oficina en la que no está;
- un vínculo:
  - lo acepta sólo una titular de la otra oficina;
  - lo corta cualquiera de las dos;
  - cada oficina ve sólo los suyos;
- una persona que vuelve dentro de los 30 días recupera su oficina personal, y pasados los 30 recibe una nueva;
- la raíz en `/edificio/api` no puede crear oficinas ni llaves;
- la migración:
  - con un `tokens.json` con nombres repetidos, las dos llaves siguen entrando;
  - no toca `tokens.json`;
  - si está la marca `migrado.json`, no hace nada;
  - sin la marca y con algo a medias, completa sin duplicar.

  Corregido el 20/12 al construirlo: la prueba es sobre la marca `migrado.json`, no sobre `oficinas.json` (ver 7.11).

**Prender y apagar** (con un proceso falso):
- varios pedidos juntos prenden una sola vez;
- se apaga a los 15 minutos quieta, y no si es siempre prendida;
- con el tope lleno:
  - se apaga la más quieta;
  - nunca una siempre prendida;
  - si todas trabajan, da 503 con `Retry-After`;
- tres caídas en 5 minutos la marcan con problemas y las demás siguen;
- el proceso recibe sólo las variables de la lista de lo permitido (sección 7.7): con `COGO_JEV_API_KEY` y
  `COGO_GITHUB_TOKEN` en el contenedor, una oficina nueva no las ve;
- la oficina con `hereda_entorno` recibe todo menos las del login y del edificio.

**Integración** (con `cogo serve` de verdad, dos oficinas):
- cambiar un parámetro en una no cambia la otra;
- cada una tiene su propio journal y su propia auditoría;
- una nota capturada en una no aparece en `search` de la otra;
- un pedido directo al proceso sin el secreto da 401;
- una nota de una oficina que cita como prueba un archivo de otra (ruta absoluta, `file://` o con `..`) queda con la
  prueba rota y sin texto copiado;
- una raíz de evidencia fuera de la carpeta de la oficina se rechaza;
- un miembro recibe 403 en `/api/delete` y en `/api/mandate`, y una titular no;
- la raíz entra a la oficina de Diego por `/api/journal/importar` sin `/o/<id>` adelante, y a otra oficina no;
- el proceso escucha sólo en loopback;
- `cogo serve` sin la opción nueva pasa todas sus pruebas de hoy sin cambios.

**El visor:** `node --check` como hoy, más una prueba que lo sirve bajo `/o/<id>/` y comprueba que sus pedidos van a
`/o/<id>/api/...`.

**En Linux:** las pruebas que prenden procesos corren en el docker de WSL, como el resto (traspaso, sección 2).

## 9. Despliegue

Cada push y cada deploy de COGO, con el OK de Diego.

1. Respaldo del volumen `cogo-vault` antes de tocar nada.
2. Subir a `main` y esperar el CI.
3. En EasyPanel, en la app `cogo` del proyecto `escriba`:
   - un volumen nuevo, `cogo-edificio`, montado en `/edificio`;
   - `COGO_ADMINS` con el correo de Diego;
   - el comando pasa de `serve --http :8080` a `edificio --http :8080`.
4. Desplegar y comprobar:
   - la etiqueta `revision` es el commit subido;
   - `/healthz` contesta;
   - el login lleva a Lockatus y vuelve al hall;
   - la oficina de Diego abre con sus notas;
   - `recall` por MCP con una llave de hoy contesta desde la oficina de Diego.
5. **Para volver atrás:** el comando vuelve a `serve --http :8080`. `/vault` y su `tokens.json` están intactos. Se
   pierden las llaves creadas en el edificio después del cambio.

**Versión:** 0.3.0, en los tres lugares que la prueba obliga a que coincidan: `cmd/cogo/serve.go`,
`internal/web/web.go` y `plugins/cogo/.claude-plugin/plugin.json`.

**Documentación:**
- `docs/deploy.md` suma «El edificio» con las variables nuevas, el volumen y lo de la sección 7.10;
- los README dicen en una línea que existe el modo edificio y que `cogo serve` sigue igual.

## 10. Decisiones que tomé yo

Diego pidió el diseño con mis recomendaciones. Lo que decidí, para que lo revise:
1. **Un proceso por oficina** (sección 6), en vez de reformar el núcleo.
2. **La oficina personal es de una sola persona.** Para compartir se abre una compartida.
3. **Dos papeles:** titular y miembro. Un miembro usa la oficina y maneja sus propias llaves, pero no los parámetros ni
   los miembros.
4. **Las personas las da de alta sólo quien administra el edificio.** Cualquier persona abre compartidas, pero no puede
   sumar gente de afuera.
5. **Cerrar** pide a todas las titulares, y se puede deshacer durante 30 días.
6. **Revocar no borra** y el nombre no se reusa.
7. **Los vínculos se proponen con la dirección,** sin directorio de oficinas ajenas. En esta vuelta no se exponen por
   MCP.
8. **Guard y Xray siguen por oficina.** La planta baja de la maqueta queda como idea para después.
9. **El ambiente de cada oficina es una lista de lo permitido.** Las oficinas nuevas no usan las claves del edificio
   (modelo, Jev, GitHub, Anonimal): configuran su modelo en su panel y arrancan sin lo demás. La de Diego hereda todo
   menos lo del login, para no cambiar nada.
10. **La llave raíz sigue entrando a la oficina de Diego** hasta que la reemplace.
11. **Una oficina sólo lee archivos de su carpeta,** salvo la raíz de evidencia que ya tiene la de Diego.
12. **Un miembro no borra notas para siempre ni cambia las líneas rojas:** eso queda para las titulares.
13. **La raíz en `/edificio/api` puede lo mismo que quien administra el edificio en el hall, y nada más.** En la oficina
    de Diego sigue siendo titular, así `cogo run` sigue sincronizando. Las demás oficinas no sincronizan con `cogo run`
    hasta la Colmena.
14. **Una persona que vuelve dentro de los 30 días** recupera su oficina personal anterior.
15. **Los números:** 15 minutos para apagar, 20 oficinas prendidas como máximo, 10 segundos para prender, tres caídas
    en 5 minutos, 30 días de cerrada y 7 días para confirmar un cierre.

## 11. Lo que queda al que lo arma

- Cómo elige la portería el puerto de cada proceso: un puerto libre de loopback o un socket.
- Cómo guarda los archivos de la portería. Puede usar `internal/atomico`, como hoy `tokens.json`.
- El formato exacto de `auditoria.jsonl` de la portería, siguiendo el de las oficinas.
- Cómo pasa el visor a caminos relativos.
- El orden de las tareas del plan.
