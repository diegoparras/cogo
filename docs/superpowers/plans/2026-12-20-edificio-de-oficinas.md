# El edificio de oficinas: plan

> **Para agentes:** SUB-SKILL REQUERIDA: usar superpowers:subagent-driven-development (recomendado) o
> superpowers:executing-plans para hacer este plan tarea por tarea. Los pasos usan casillas (`- [ ]`).

**Meta:** que un solo servicio de COGO aloje muchas oficinas, personales y compartidas, detrás de una portería, con
llaves por oficina, vínculos y el hall.

**Arquitectura:**
- `cogo edificio` es la portería:
  - autentica;
  - guarda personas, oficinas, llaves y vínculos en `/edificio`;
  - prende un proceso `cogo serve --detras-de-porteria` por oficina;
  - le pasa a cada uno sus pedidos con un proxy inverso.
- El núcleo de COGO no cambia, salvo que encierra las rutas de prueba en la carpeta de la oficina.

**Stack:** Go 1.26, sólo la biblioteca estándar más lo que ya usa el repo (`net/http/httputil`, `os/exec`). JS sin
paso de build, como `internal/web/assets`.

**Diseño:** `docs/superpowers/specs/2026-12-20-edificio-de-oficinas-design.md`. Manda sobre este plan.

## Reglas para todo el plan

- **Pruebas:** en el docker de WSL, nunca con Docker Desktop:
  `wsl -d Ubuntu bash -lc "cd /mnt/e/Claude/Escriba-Suite/cogo-edificio && docker run --rm -v \$PWD:/src -v cogo-gomod:/go/pkg/mod -w /src golang:1.26 go test <paquetes>"`.
  En la tabla de abajo, «PRUEBA `<paquetes>`» quiere decir ese comando.
- **Commits:** uno por tarea, con `git commit -F archivo` y la línea
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Ni push ni deploy sin el OK de Diego.
- **Textos:** de la interfaz y de los errores, en castellano rioplatense simple.
- **Correos:** se guardan y se comparan siempre en minúsculas y sin espacios (`edificio.Normalizar`).
- **Ids de oficina:** `^[a-z0-9][a-z0-9-]{1,39}$`. Cualquier otro se rechaza antes de tocar el disco.
- **Tablas del hall:** el paginador de la regla de Diego:
  - 10, 25, 50, Todas y Personalizado, de 1 a 1000;
  - 25 por defecto;
  - el rango («26–50 de 690») y los botones de página;
  - se recuerda por tabla en `localStorage`;
  - vuelve a la página 1 al filtrar u ordenar.
- **El hall:**
  - modales propios, nunca `confirm()` ni `alert()`;
  - el secreto de una llave con botón para mostrar u ocultar y el de copiar;
  - todo texto de personas o agentes con `textContent`.
- **Sin cambios:** `cogo serve` sin `--detras-de-porteria` se comporta igual que hoy. Sus pruebas actuales pasan sin
  tocarlas.

## Lo que hay que mirar en la revisión

Cosas que el diseño implica y que ninguna prueba de una sola tarea cubre sola. Cada una suma su prueba a la tarea que
la indica.

1. **Un cliente que manda `X-Cogo-*` propios.** La portería los borra antes de agregar los suyos: un `X-Cogo-Titular:
   1` de afuera no hace titular a nadie. Prueba en la tarea 8.
2. **Un id con trampa en el camino** (`/o/../x`, `/o/Diego/`, `/o/a%2f..`). Se rechaza con 404 sin tocar el disco.
   Pruebas en las tareas 4 y 8.
3. **El mismo correo con mayúsculas distintas** (`Diego@…` y `diego@…`). Es la misma persona en la lista, en la
   membresía, en el login y en `COGO_ADMINS`. Prueba en la tarea 4.
4. **Un enlace simbólico dentro de la oficina que apunta afuera.** El encierro lo sigue antes de decidir y lo trata
   como afuera. Prueba en la tarea 1.
5. **Dos pedidos a la vez que crean llaves con el mismo nombre,** o dos personas que aceptan a la vez. Queda una sola
   llave y los archivos quedan sanos. Prueba en la tarea 5.

---

### Tarea 1: el encierro de las rutas de prueba

**Archivos:**
- Modificar: `internal/core/evidence.go` (`resolveRefPath`, línea ~345)
- Crear: `internal/core/encierro.go`
- Pruebas: `internal/core/encierro_test.go`

**Interfaces:**
- Produce:
  - `core.SetEncierro(permitido func(path string) bool)`: gancho global, como los demás `Set*`. `nil` quiere decir sin
    encierro, que es lo de hoy.
  - `core.EncierroEn(dir string) func(string) bool`: deja sólo lo que cae dentro de `dir`.
  - `core.EncierroFuera(vedado string, propio string) func(string) bool`: deja todo menos lo que cae dentro de
    `vedado`, salvo lo que cae dentro de `propio`.

  Las dos resuelven enlaces simbólicos (`filepath.EvalSymlinks`; si el archivo no existe, la carpeta que sí existe) y
  limpian `..` antes de comparar.
- `resolveRefPath`: cuando un camino de archivo (`file://`, absoluto o relativo a la raíz) no pasa el encierro, devuelve
  `EvBroken, ""`. Así no se lee nada: `anclarSiFalta`, `juzgarCambio` y la línea base reciben un camino vacío.

- [ ] **Paso 1: las pruebas que fallan.** En `encierro_test.go`, con `t.TempDir()` que tiene `oficina/` y `otra/`:
  - `TestEncierroEnDejaLoDeAdentro`: `EncierroEn(oficina)(oficina+"/a.md")` es verdadero;
  - `TestEncierroEnCortaLoDeAfuera`: `otra/b.md` y `oficina/../otra/b.md` son falsos;
  - `TestEncierroSigueEnlaces`: el enlace `oficina/link` → `otra/` hace falso `oficina/link/b.md`. Se salta en Windows
    si no se puede crear el enlace;
  - `TestEncierroFueraVedaYPerdona`: `EncierroFuera(edificio, edificio+"/oficinas/x")` es falso dentro de
    `edificio/oficinas/y` y verdadero dentro de `edificio/oficinas/x` y en `/tmp/z`;
  - `TestResolveRefPathEncerrado`: con `SetEncierro(EncierroEn(oficina))`, `resolveRefPath(otra+"/b.md:1-3", "")`,
    `"file://"+otra+"/b.md"` y `"../otra/b.md"` con raíz `oficina` devuelven `EvBroken` y camino vacío; un archivo de
    `oficina` devuelve `EvResolved`;
  - `TestNotaQueCitaOtraOficinaNoCopiaTexto`: una nota con evidencia a `otra/b.md` (que tiene "SECRETO"), pasada por
    `EvaluateVault`, no tiene "SECRETO" en `Anchor` y su evidencia queda `broken`.

  Cada prueba limpia el gancho con `t.Cleanup(func(){ core.SetEncierro(nil) })`.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/core/ -run 'Encierro|Encerrado|OtraOficina'`. Esperado: no
  compila, porque `SetEncierro` no existe.
- [ ] **Paso 3:** hacer `encierro.go` y la consulta en `resolveRefPath`.
- [ ] **Paso 4: verlas pasar.** El mismo comando, y después PRUEBA `./internal/core/...`. Esperado: todo verde.
- [ ] **Paso 5: commit.** `feat(core): encierro de las rutas de prueba`.

### Tarea 2: `cogo serve --detras-de-porteria`

**Archivos:**
- Modificar:
  - `internal/auth/auth.go`
  - `cmd/cogo/serve.go`
  - `cmd/cogo/security.go` (`esRutaDeAdministracion`)
  - `internal/web/web.go`: panel de llaves y `/api/evidence-roots`
- Pruebas:
  - `internal/auth/porteria_test.go`
  - `cmd/cogo/detras_test.go`

**Interfaces:**
- Produce, en `auth`:
  - las constantes `HdrSecreto = "X-Cogo-Secreto"`, `HdrQuien = "X-Cogo-Quien"`,
    `HdrSoloLectura = "X-Cogo-Solo-Lectura"`, `HdrTitular = "X-Cogo-Titular"` y `HdrBase = "X-Cogo-Base"`;
  - `auth.DetrasDePorteria(secreto string) *Auth`. Su `Gate`:
    - exige `HdrSecreto` igual en tiempo constante, en **todo** camino menos `/healthz`; si no, 401;
    - estampa el que llama (`HdrQuien`), si es de solo lectura (`HdrSoloLectura` `"1"`) y si es titular
      (`HdrTitular` `"1"`);
    - `Enabled()` es verdadero y `Mode()` es `"porteria"`;
    - `RegisterRoutes` registra sólo `/auth/me`, que devuelve
      `{"enabled":true,"authenticated":true,"mode":"porteria","caller":…,"titular":…}`;
  - `auth.ConPorteria(ctx, caller string, readOnly, titular bool) context.Context`, para las pruebas;
  - `auth.EsAdmin(r)`: si el pedido vino por la portería, es el valor de titular; si no, igual que hoy;
  - `auth.DetrasDePorteriaReq(r) bool`.
- Produce, en `serve`:
  - las opciones `--detras-de-porteria` (con el secreto en la variable `COGO_PORTERIA_SECRETO`, nunca en la línea de
    comandos), `--confinar` y `--vedar <dir>`;
  - con `--detras-de-porteria`:
    - `--http` tiene que ser loopback; si no, error al arrancar;
    - no corren `checkExposure`, los límites de pedidos ni el verificador de `tokens`;
    - `--confinar` llama a `core.SetEncierro(core.EncierroEn(dir))`;
    - `--vedar X` llama a `core.SetEncierro(core.EncierroFuera(X, dir))`.
- En modo portería:
  - `/api/delete` y `/api/mandate` pasan a ser rutas de administración;
  - `/api/tokens` contesta 404;
  - `/api/evidence-roots` rechaza con 400 una raíz que no pasa el encierro.

- [ ] **Paso 1: las pruebas que fallan.**
  - `porteria_test.go`:
    - `TestPorteriaSinSecreto401`: `/mcp` y `/api/notes` sin el secreto, o con uno malo, dan 401;
    - `TestPorteriaEstampa`: con el secreto y `X-Cogo-Quien: token:sec`, `CallerCtx` da `token:sec`;
    - `TestEsAdminPorteria`: titular `"1"` da `EsAdmin` verdadero; `user:x` sin titular da falso.
  - `detras_test.go`, con `httptest` sobre el handler armado como en `cmdServe`:
    - `TestDetrasMiembroNoBorra`: un miembro recibe 403 en `POST /api/delete` y en `POST /api/mandate`; una titular,
      no;
    - `TestDetrasSinPanelDeLlaves`: `/api/tokens` da 404;
    - `TestDetrasRaizDeEvidenciaAfuera`: con `--confinar`, una raíz fuera de la carpeta da 400;
    - `TestDetrasSoloLoopback`: `--http :8080` da error y `127.0.0.1:0` arranca;
    - `TestServeSueltoIgual`: sin la opción, `/api/delete` con una sesión de persona sigue andando como hoy.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/auth/ ./cmd/cogo/ -run 'Porteria|Detras|ServeSuelto'`. Esperado:
  no compila.
- [ ] **Paso 3:** hacer lo de arriba. Para no repetir el armado, sacar el armado del handler de `cmdServe` a
  `armarHandler(dir string, opciones) http.Handler`, que las pruebas usan.
- [ ] **Paso 4: verlas pasar.** El mismo comando y después PRUEBA `./...`. Esperado: verde, salvo
  `TestLaConfiguracionRechazaLoMalFormado` en Windows, que en Linux pasa.
- [ ] **Paso 5: commit.** `feat(serve): modo detrás de la portería`.

### Tarea 3: el visor bajo `/o/<id>/`

**Archivos:**
- Modificar:
  - `internal/web/assets/index.html`
  - `internal/web/assets/app.js`
  - `internal/web/assets_http.go`
- Pruebas: `internal/web/base_test.go`

**Interfaces:**
- `assets_http.go`: al servir `index.html`, si el pedido trae `HdrBase` (por ejemplo `/o/casa`), pone
  `<base href="/o/casa/">` en el `<head>`. Sin ese encabezado, pone `<base href="/">`.
  - El valor se valida con la regla de los ids. Uno inválido no se inserta.
- `index.html`: los `href` y `src` de los recursos pasan a ser relativos (`cogo.svg`, `app.js`…). `/auth/logout`
  queda absoluto: lo atiende la portería.
- `app.js`:
  - `api()` y `apiOrError()` sacan la `/` del principio de los caminos `/api/...`, así resuelven contra `<base>`;
  - lo mismo en las dos llamadas sueltas (`/api/artifact`, `/api/audit?download=1`);
  - `/auth/me`, `/auth/login` y `/auth/logout` siguen absolutos.

- [ ] **Paso 1: las pruebas que fallan.** En `base_test.go`:
  - `TestIndexConBase`: con `X-Cogo-Base: /o/casa`, el HTML tiene `<base href="/o/casa/">`;
  - `TestIndexBaseInvalida`: con `/o/../x` tiene `<base href="/">`;
  - `TestAppJsSinApiAbsoluta`: `app.js` no contiene `"/api/` ni `` `/api/ `` (lo lee de los assets embebidos).
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/web/ -run 'Base|SinApiAbsoluta'`.
- [ ] **Paso 3:** hacer los cambios.
- [ ] **Paso 4: verlas pasar,** y además `node --check internal/web/assets/app.js`. Esperado: sin errores.
- [ ] **Paso 5: commit.** `feat(web): el visor anda bajo el camino de su oficina`.

### Tarea 4: personas y oficinas

**Archivos:**
- Crear:
  - `internal/edificio/edificio.go`: tipos, abrir y guardar;
  - `internal/edificio/oficinas.go`;
  - `internal/edificio/auditoria.go`
- Pruebas: `internal/edificio/oficinas_test.go`

**Interfaces:**
- Produce:

```go
type Papel string // PapelTitular = "titular", PapelMiembro = "miembro"
type Persona struct { Correo, Nombre, Alta, Oficina string }
type Miembro struct { Correo string; Papel Papel; Desde string }
type Invitacion struct { Correo, Por, El string }
type Cierre struct { Por string; Confirmaron []string; El string }
type Oficina struct {
    ID, Nombre, Tipo, Carpeta string // Tipo: "personal" | "compartida"
    Miembros []Miembro; Invitaciones []Invitacion
    SiemprePrendida, HeredaEntorno, DeLaRaiz bool
    Creada, UltimoUso string; Cierre *Cierre; CerradaEl string
}
type Opciones struct { Dir string; Admins []string; Ahora func() time.Time }
func Abrir(o Opciones) (*Edificio, error)
func Normalizar(correo string) string
func IDValido(id string) bool

func (e *Edificio) EsAdmin(correo string) bool
func (e *Edificio) EsPersona(correo string) bool // también es verdadero para los admins
func (e *Edificio) AgregarPersona(admin, correo, nombre string) (Persona, error)
func (e *Edificio) SacarPersona(admin, correo string) error
func (e *Edificio) Personas() []Persona
func (e *Edificio) AbrirCompartida(correo, nombre string) (Oficina, error)
func (e *Edificio) Invitar(titular, id, correo string) error
func (e *Edificio) ResponderInvitacion(correo, id string, acepta bool) error
func (e *Edificio) CambiarPapel(titular, id, correo string, p Papel) error
func (e *Edificio) SacarMiembro(titular, id, correo string) error
func (e *Edificio) Irse(correo, id string) error
func (e *Edificio) PedirCierre(titular, id string) (cerrada bool, err error)
func (e *Edificio) Reabrir(correo, id string) error
func (e *Edificio) Vencer() []string // ids borrados para siempre; vence los pedidos de cierre
func (e *Edificio) PapelEn(correo, id string) (Papel, bool)
func (e *Edificio) OficinasDe(correo string) []Oficina
func (e *Edificio) Oficina(id string) (Oficina, bool)
func (e *Edificio) Oficinas() []Oficina // para quien administra
func (e *Edificio) MarcarSiemprePrendida(correo, id string, si bool) error
func (e *Edificio) TocarUso(id string) // guarda UltimoUso a lo sumo una vez por minuto
var ErrSinPermiso, ErrNoExiste, ErrUltimaTitular, ErrAdminPorEntorno error
```

- Errores con mensajes para la persona: «No tenés permiso para eso.», «Esa oficina no existe.», «Antes de irte nombrá
  otra titular.», «Esa persona administra el edificio por COGO_ADMINS: se saca desde EasyPanel.»
- `AgregarPersona` crea `oficinas/<id>/`. El id sale del correo, antes de la arroba y pasado a la regla de los ids, con
  `-2`, `-3`… si ya existe.
- Cerrar mueve la carpeta a `cerradas/<id>-<AAAAMMDD>/`. Una oficina con la carpeta fuera de `Dir` (la de Diego, en
  `/vault`) nunca se mueve.
- Cada cambio va a `auditoria.jsonl` con `{"el","quien","que","oficina","a"}`, sin contenido de notas.
- Los archivos se escriben con `atomico.Escribir`, en `0o600`, bajo un `sync.Mutex` del `Edificio`.

- [ ] **Paso 1: las pruebas que fallan.** En `oficinas_test.go`, con un reloj falso:
  - `TestAgregarPersonaCreaSuOficina`: queda titular única, con la carpeta creada;
  - `TestCorreoSinMayusculas`: agregar `Ana@X.com` y preguntar `ana@x.com` da la misma persona; un admin `DIEGO@x` en
    `Admins` es admin como `diego@x`;
  - `TestIDsConTrampa`: `IDValido` es falso para `..`, `a/b`, `Diego`, `-a` y uno de 41 letras; `Oficina("../x")`
    no toca el disco;
  - `TestPersonalNoInvita`: `Invitar` en una personal da `ErrSinPermiso`;
  - `TestInvitacionSoloAlAceptar`: antes de aceptar, `PapelEn` es falso; después es miembro; una rechazada no da
    papel;
  - `TestInvitarSoloPersonasDelEdificio`: invitar un correo que no está en la lista da error;
  - `TestMiembroNoInvita`;
  - `TestUltimaTitularNoSeVa`: con un miembro adentro da `ErrUltimaTitular`; sola, irse la cierra;
  - `TestCierreEsperaATodas`: con dos titulares, la primera deja el pedido, la segunda lo cierra; un pedido de hace 8
    días vence con `Vence()`;
  - `TestReabrirDentroDe30`: se reabre a los 29 días; a los 31 `Vence()` la borra y la carpeta ya no está;
  - `TestSacarPersona`:
    - revoca sus llaves (se prueba en la tarea 5);
    - la saca de las compartidas;
    - si era la única titular, pasa a titular el miembro más antiguo;
    - cierra su personal;
  - `TestVuelveDentroDe30`: sacarla y volver a agregarla a los 10 días le reabre la misma oficina; a los 40 le crea
    otra;
  - `TestAdminPorEntornoNoSeSaca`;
  - `TestNoSeMueveLaCarpetaDeAfuera`: cerrar una oficina con la carpeta fuera de `Dir` no la mueve;
  - `TestAuditoriaAnota`: cada operación deja un renglón con `que`.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/edificio/`.
- [ ] **Paso 3:** hacer los archivos.
- [ ] **Paso 4: verlas pasar.** El mismo comando.
- [ ] **Paso 5: commit.** `feat(edificio): personas y oficinas`.

### Tarea 5: llaves

**Archivos:**
- Crear: `internal/edificio/llaves.go`
- Modificar: `internal/edificio/oficinas.go`: sacar a una persona, irse y cerrar revocan llaves
- Pruebas: `internal/edificio/llaves_test.go`

**Interfaces:**
- Consume: `Edificio`, `PapelEn` y la auditoría de la tarea 4.
- Produce:

```go
type Llave struct {
    ID, Oficina, Nombre, Creador, Hash, Creada, UltimoUso, Vence string
    SoloLectura bool; Alcance []string; RevocadaEl, RevocadaPor string
}
func (e *Edificio) CrearLlave(correo, id, nombre, vence string, soloLectura bool, alcance []string) (secreto string, l Llave, err error)
func (e *Edificio) RevocarLlave(correo, llaveID string) error
func (e *Edificio) VerificarLlave(secreto string) (Llave, bool) // descarta vencidas y revocadas
func (e *Edificio) LlavesDe(id string) []Llave                // sin Hash
func (l Llave) Permite(herramienta string) bool                // alcance vacío = todas
var ErrNombreEnUso error // «Ya hay una llave con ese nombre en esta oficina.»
```

- El secreto, el hash y el «usada por última vez» como `tokens.Store`: `cogo_` + 24 bytes, sha256 y una escritura por
  día. Las llaves de la portería quedan en `llaves.json`.
- El `alcance` sólo acepta nombres de herramientas que existen. La lista la pasa `cmd/cogo` con
  `e.HerramientasValidas([]string)`.

- [ ] **Paso 1: las pruebas que fallan.** En `llaves_test.go`:
  - `TestLlaveEntraSoloASuOficina`: `VerificarLlave` devuelve su `Oficina`;
  - `TestNombreRepetido`: dentro de una oficina da `ErrNombreEnUso`, aunque la otra esté revocada; en otra oficina se
    puede;
  - `TestRevocarNoBorra`: sigue en `LlavesDe`, con `RevocadaEl`, y `VerificarLlave` es falso;
  - `TestVencida`;
  - `TestMiembroRevocaSoloLasSuyas`: un miembro no revoca la llave de otro; una titular sí;
  - `TestAlcance`: `Permite("recall")` con alcance `["recall"]` es verdadero y `Permite("capture")` es falso; con
    alcance vacío, todo verdadero; una herramienta que no existe en el alcance da error al crearla;
  - `TestIrseRevocaSusLlaves` y `TestSacarPersonaRevocaEnTodas`;
  - `TestLlavesALaVez`: 20 goroutines crean la llave `x` en la misma oficina. Queda una, las otras 19 reciben
    `ErrNombreEnUso`, y `llaves.json` vuelve a leerse sano con `Abrir`.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/edificio/ -run Llave -race`.
- [ ] **Paso 3:** hacerlo.
- [ ] **Paso 4: verlas pasar.** PRUEBA `./internal/edificio/ -race`.
- [ ] **Paso 5: commit.** `feat(edificio): llaves por oficina`.

### Tarea 6: vínculos

**Archivos:**
- Crear: `internal/edificio/vinculos.go`
- Pruebas: `internal/edificio/vinculos_test.go`

**Interfaces:**
- Produce:

```go
type Vinculo struct { ID, A, B, Estado, PropuestoPor, RespondidoPor, El string } // propuesto|activo|rechazado|cortado
func (e *Edificio) ProponerVinculo(correo, desde, hacia string) (Vinculo, error)
func (e *Edificio) ResponderVinculo(correo, vinculoID string, acepta bool) error
func (e *Edificio) CortarVinculo(correo, vinculoID string) error
func (e *Edificio) VinculosDe(id string) []Vinculo
func (e *Edificio) Vinculos() []Vinculo // para quien administra
```

- Cerrar una oficina corta sus vínculos activos y propuestos.
- No puede haber dos vínculos propuestos o activos entre el mismo par, en ninguno de los dos sentidos.

- [ ] **Paso 1: las pruebas que fallan.**
  - `TestVinculoLoAceptaLaOtra`: una titular de A no lo puede aceptar; una de B sí;
  - `TestVinculoMiembroNoPropone`;
  - `TestVinculoCortaCualquiera`;
  - `TestCadaUnaVeLosSuyos`: C no ve el vínculo A–B;
  - `TestVinculoDuplicado`: B→A con A→B propuesto da error;
  - `TestCerrarCortaVinculos`;
  - `TestVinculoAOficinaQueNoExiste` da `ErrNoExiste`, sin decir nada más de la otra.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/edificio/ -run Vinculo`.
- [ ] **Paso 3:** hacerlo.
- [ ] **Paso 4: verlas pasar.** PRUEBA `./internal/edificio/ -race`.
- [ ] **Paso 5: commit.** `feat(edificio): vínculos entre oficinas`.

### Tarea 7: prender y apagar oficinas

**Archivos:**
- Crear:
  - `internal/edificio/encargado.go`
  - `internal/edificio/ambiente.go`
- Pruebas: `internal/edificio/encargado_test.go`

**Interfaces:**
- Produce:

```go
type Proceso interface {
    Direccion() string                     // "127.0.0.1:43123"
    Listo(ctx context.Context) error       // espera /healthz
    Apagar(gracia time.Duration) error     // aviso (SIGTERM / Interrupt), y a la fuerza al vencer
    Termino() <-chan struct{}              // se cierra cuando el proceso terminó, por lo que sea
}
type Arrancador interface { Arrancar(o Oficina, secreto string) (Proceso, error) }
type OpcionesEncargado struct { Max int; Quieta, Prender, Gracia time.Duration; Ahora func() time.Time }
func NuevoEncargado(a Arrancador, o OpcionesEncargado) *Encargado
func (e *Encargado) Usar(ctx context.Context, o Oficina) (direccion, secreto string, soltar func(), err error)
func (e *Encargado) Revisar()                 // apaga las quietas; lo llama un reloj cada minuto
func (e *Encargado) Apagar(id string)
func (e *Encargado) ApagarTodas()
func (e *Encargado) Estado(id string) (prendida, conProblemas bool)
func (e *Encargado) Reintentar(id string)
var ErrLleno, ErrConProblemas error
func Ambiente(o Oficina, entorno []string, edificioDir string) []string
```

- `Usar`:
  - prende si hace falta, una sola vez por oficina aunque lleguen varios pedidos;
  - el secreto es nuevo en cada arranque;
  - mientras no se llama a `soltar`, la oficina cuenta como trabajando.
- Valores por defecto: `Max` 20 (o `COGO_EDIFICIO_MAX_PRENDIDAS`), `Quieta` 15 min, `Prender` 10 s y `Gracia` 10 s.
- `Ambiente`:
  - lista de lo permitido: `PATH`, `HOME`, `TZ`, `COGO_AUDIT_MAX` y `COGO_MOTOR`, más `COGO_VAULT=<carpeta>`;
  - con `HeredaEntorno`, todo menos `COGO_MCP_TOKEN`, `AUTH_MODE`, `LOCKATUS_*`, `SECRET_KEY`, `COOKIE_SECURE`,
    `COGO_TRUSTED_PROXIES`, `COGO_ALLOW_INSECURE`, `COGO_ADMINS`, `COGO_EDIFICIO_*` y `COGO_PORTERIA_SECRETO`;
  - el secreto va aparte, como `COGO_PORTERIA_SECRETO`, lo agrega el arrancador.

- [ ] **Paso 1: las pruebas que fallan.** Con un `Arrancador` falso que cuenta arranques y un `Proceso` falso que se
  puede «caer» cerrando `Termino()`:
  - `TestUsarPrendeUnaVez`: 10 `Usar` a la vez dan un arranque;
  - `TestSeApagaQuieta`: a los 15 minutos de reloj falso, `Revisar` la apaga; con un `Usar` sin soltar, no;
  - `TestSiemprePrendidaNoSeApaga`;
  - `TestTopeApagaLaMasQuieta`: con `Max` 2 y dos prendidas, la tercera apaga la más quieta, nunca una siempre
    prendida;
  - `TestTopeTodasTrabajando`: con todas trabajando da `ErrLleno`;
  - `TestTresCaidas`: tres caídas en 5 minutos dan `ErrConProblemas`; las otras oficinas siguen; `Reintentar` lo
    limpia;
  - `TestNoPrendeAPorTiempo`: un `Listo` que no contesta en 10 s da error y no deja la oficina como prendida;
  - `TestAmbientePermitido`: con `COGO_JEV_API_KEY`, `COGO_GITHUB_TOKEN`, `COGO_LLM_API_KEY` y `COGO_MCP_TOKEN` en el
    entorno, el de una oficina común no tiene ninguna; el de `HeredaEntorno` tiene las tres primeras y no
    `COGO_MCP_TOKEN` ni `LOCKATUS_ISSUER`.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/edificio/ -run 'Usar|Quieta|Prendida|Tope|Caidas|PorTiempo|Ambiente' -race`.
- [ ] **Paso 3:** hacerlo.
- [ ] **Paso 4: verlas pasar.** PRUEBA `./internal/edificio/ -race`.
- [ ] **Paso 5: commit.** `feat(edificio): el encargado que prende y apaga oficinas`.

### Tarea 8: `cogo edificio`, la portería

**Archivos:**
- Crear:
  - `cmd/cogo/edificio.go`: el comando y el armado;
  - `cmd/cogo/porteria.go`: el ruteo y el proxy;
  - `cmd/cogo/arrancador.go`: el `Arrancador` de verdad
- Modificar:
  - `cmd/cogo/main.go`: `case "edificio"` y la ayuda;
  - `internal/auth/auth.go`: `SetPermitido`
- Pruebas: `cmd/cogo/porteria_test.go`

**Interfaces:**
- Consume:
  - `edificio.Edificio`, `edificio.Encargado` y `Llave.Permite` (tareas 4 a 7);
  - las constantes `Hdr*` de la tarea 2;
  - `mcpToolName`, `newTokenLimiter`, `newIPLimiter` y `securityHeaders` de `security.go`.
- Produce:
  - `auth.(*Auth).SetPermitido(func(correo string) bool)`:
    - al volver de Lockatus, un correo no permitido no recibe sesión y ve «Esta cuenta no tiene acceso a este
      edificio.»;
    - en cada pedido, una sesión de un correo no permitido no entra;
    - sin llamarlo, todo como hoy.
  - `cmdEdificio(args)`:
    - opciones `--http` y `--dir`, este último con `/edificio` por defecto;
    - sin `COGO_ADMINS` no arranca y lo explica;
    - migra si hace falta (tarea 9);
    - un reloj cada minuto llama a `Encargado.Revisar` y `Edificio.Vencer`;
    - con SIGTERM llama a `ApagarTodas`.
  - `arrancador`: corre `os.Executable()` con
    `serve --detras-de-porteria --http 127.0.0.1:<puerto libre>` más `--confinar`, o con `HeredaEntorno`
    `--vedar <dir del edificio>`;
    - en Linux, con `Pdeathsig: SIGKILL`, para que un proceso no quede huérfano si se cae la portería;
    - su salida va al log con `[<id>] ` adelante.
  - el ruteo (`porteria.ServeHTTP`), en orden:
    1. borra todo encabezado `X-Cogo-*` que manda el cliente;
    2. `/healthz`;
    3. `/auth/*`;
    4. `/mcp` y `/o/<id>/mcp` con Bearer:
       - la raíz va a la oficina `DeLaRaiz`;
       - una llave va a su oficina; con `/o/<otra>/` da 403;
       - si `Llave.Permite(mcpToolName(body))` es falso, da 403 y queda anotado;
    5. `/api/*` sin `/o/`: sólo la raíz, a la oficina `DeLaRaiz`, como titular; cualquier otra cosa da 403;
    6. `/o/<id>/...` con sesión de persona: tiene que tener papel en esa oficina, si no 404; las llaves reciben 403;
    7. `/edificio/api/...`: tarea 10;
    8. el resto es el hall (tarea 10).
  - al pasar a una oficina:
    - saca `Authorization` y `Cookie`;
    - pone `HdrSecreto`, `HdrQuien` (`root`, `token:<nombre>` o `user:<correo>`), `HdrSoloLectura`, `HdrTitular`
      (verdadero para la raíz y para una titular; nunca para una llave) y `HdrBase` (`/o/<id>`);
    - el proxy usa `FlushInterval: -1` por el streaming de MCP;
    - `503` con `Retry-After: 5` para `ErrLleno`, y `503` con el motivo para `ErrConProblemas`.
  - los límites de pedidos, en la portería: por llave (10/40) y por IP (20/60).

- [ ] **Paso 1: las pruebas que fallan.** En `porteria_test.go`, con un `Edificio` en `t.TempDir()` y un `Arrancador`
  que levanta `httptest.Server` que devuelven los encabezados que recibieron:
  - `TestEncabezadosFalsificados`: un pedido con `X-Cogo-Titular: 1` y `X-Cogo-Quien: root` de un miembro llega con
    titular `0` y `user:<su correo>`;
  - `TestLlaveASuOficina`: `/mcp` con la llave de `casa` llega a `casa`; `/o/diego/mcp` con esa llave da 403;
  - `TestLlaveRevocada401`;
  - `TestAlcanceRechaza`: una llave con `["recall"]` que llama a `capture` da 403 y queda en la auditoría de la
    portería;
  - `TestLlaveEnApi403`: `/o/casa/api/notes` con Bearer de llave da 403;
  - `TestRaizCompat`: `POST /api/journal/importar` con la raíz llega a la oficina `DeLaRaiz` con titular `1`;
  - `TestPersonaSinPapel404`: una persona en `/o/<ajena>/` recibe 404; quien administra el edificio, también;
  - `TestCaminoConTrampa`: `/o/../x/`, `/o/Diego/` y `/o/a%2f..%2fb/` dan 404 y el arrancador no corrió;
  - `TestCorreoFueraDeLista`: una sesión de un correo sacado de la lista recibe 401 en el pedido siguiente;
  - `TestLleno503`: con `ErrLleno` se contesta 503 con `Retry-After: 5`;
  - `TestSinAdminsNoArranca`: `cmdEdificio` sin `COGO_ADMINS` devuelve error.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./cmd/cogo/ -run 'Falsificados|ASuOficina|Revocada|Alcance|EnApi|RaizCompat|SinPapel|Trampa|FueraDeLista|Lleno|SinAdmins'`.
- [ ] **Paso 3:** hacerlo.
- [ ] **Paso 4: verlas pasar.** PRUEBA `./cmd/cogo/ ./internal/... -race`.
- [ ] **Paso 5: commit.** `feat: cogo edificio, la portería`.

### Tarea 9: el paso desde el COGO de hoy

**Archivos:**
- Crear: `internal/edificio/migrar.go`
- Modificar: `cmd/cogo/edificio.go`
- Pruebas: `internal/edificio/migrar_test.go`

**Interfaces:**
- Produce: `func (e *Edificio) Migrar(vaultDir, dueno string) (hecho bool, err error)`.
  - Si `oficinas.json` existe, devuelve `false, nil` sin tocar nada.
  - Si no:
    - crea la persona de cada admin;
    - crea la oficina personal de `dueno` con `Carpeta: vaultDir`, `HeredaEntorno` y `DeLaRaiz`;
    - lee `vaultDir/.cogo/tokens.json` crudo (el `List()` de `tokens.Store` esconde el hash) y copia cada llave con el
      mismo hash, nombre, vencimiento, solo lectura y fechas, con alcance vacío y `Creador: dueno`;
    - si un nombre se repite, al segundo le agrega « (2)», « (3)»…;
    - anota todo en la auditoría.
- En `cmdEdificio`, `dueno` es `COGO_DUENO_DEL_VAULT`, o el primer correo de `COGO_ADMINS`. La carpeta es `COGO_VAULT`,
  o `/vault`. Si esa carpeta no existe, no migra nada.

- [ ] **Paso 1: las pruebas que fallan.**
  - `TestMigrarCopiaLlaves`: con un `tokens.json` de tres llaves (dos con el mismo nombre), las tres entran con su
    secreto original por `VerificarLlave`, y los nombres quedan `a`, `a (2)` y `b`;
  - `TestMigrarNoTocaTokens`: el `tokens.json` queda igual byte a byte;
  - `TestMigrarUnaSolaVez`: la segunda llamada devuelve `false` y no cambia nada;
  - `TestMigrarSinTokens`: sin `tokens.json` crea la oficina y ninguna llave;
  - `TestMigrarOficinaDeLaRaiz`: queda con `DeLaRaiz` y `HeredaEntorno`.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./internal/edificio/ -run Migrar`.
- [ ] **Paso 3:** hacerlo y llamarlo desde `cmdEdificio`.
- [ ] **Paso 4: verlas pasar.** PRUEBA `./internal/edificio/ ./cmd/cogo/`.
- [ ] **Paso 5: commit.** `feat(edificio): el COGO de hoy pasa a ser la primera oficina`.

### Tarea 10: el hall

**Archivos:**
- Crear:
  - `internal/edificio/hall/` con `index.html`, `hall.js`, `hall.css` y `embed.go`. Reusa `escriba-ui.css` y
    `fonts.css` de `internal/web/assets`.
  - `cmd/cogo/hall_api.go`: `/edificio/api`
- Pruebas: `cmd/cogo/hall_api_test.go`

**Interfaces:**
- Consume: todos los métodos de `Edificio` y `Encargado.Estado` / `Reintentar`.
- Produce, `/edificio/api` (JSON; con sesión de persona, o con la raíz sólo para lo de quien administra el edificio):

| Ruta | Qué |
|---|---|
| `GET yo` | correo, si administra, sus oficinas con su papel, si está prendida o con problemas, invitaciones y vínculos que esperan su respuesta |
| `POST oficinas` | abrir una compartida `{nombre}` |
| `GET/PATCH oficinas/<id>` | detalle (miembros, invitaciones, cierre); cambiar el nombre |
| `POST oficinas/<id>/invitar` · `responder` · `papel` · `sacar` · `irse` | membresía |
| `POST oficinas/<id>/cerrar` · `reabrir` · `siempre-prendida` · `reintentar` | ciclo de vida |
| `GET/POST oficinas/<id>/llaves`, `POST llaves/<id>/revocar` | llaves; el `POST` devuelve el secreto una sola vez |
| `GET/POST oficinas/<id>/vinculos`, `POST vinculos/<id>/responder` · `cortar` | vínculos |
| `GET/POST/DELETE personas` | sólo quien administra (y la raíz) |
| `GET admin/oficinas` · `admin/vinculos` · `admin/auditoria` · `admin/cerradas` | sólo quien administra (y la raíz); las oficinas con nombre, tipo, titulares, cantidad de miembros, tamaño en disco, prendida y con problemas; las cerradas con cuándo se borran |

- Las llaves no entran a `/edificio/api` (403). La raíz no puede crear oficinas ni llaves (403).
- El semáforo de una oficina prendida se pide a su `/api/…`. El que lo arma elige el endpoint del visor que ya da el
  conteo por color. Apagada, se muestra el último que se vio, guardado en memoria de la portería.
- La pantalla sigue la maqueta v2:
  - la cinta con «Ver como»: «Edificio» (en corte) o «Hall» (directorio), recordada en `localStorage`;
  - el detalle de la oficina es el mismo en las dos;
  - los modales para crear una llave, invitar, cerrar (dice que se guarda 30 días) y sacar a una persona;
  - el secreto de una llave nueva, con ojito y copiar, y el aviso «No se vuelve a mostrar».
- Tablas con paginador: personas, oficinas (admin), llaves, miembros, vínculos y auditoría.
- Si la raíz todavía entra a la oficina de Diego, el hall le muestra a Diego el aviso de la sección 7.5 del diseño.

- [ ] **Paso 1: las pruebas que fallan.** En `hall_api_test.go`:
  - `TestYoMuestraSoloLoSuyo`;
  - `TestMiembroNoVeLlavesAjenasNiRevoca`;
  - `TestSecretoUnaSolaVez`: `GET` de las llaves no trae el secreto ni el hash;
  - `TestRaizNoCreaLlaves`: la raíz recibe 403 en `POST oficinas/x/llaves` y 200 en `GET personas`;
  - `TestLlaveNoEntraAlHall`;
  - `TestNoAdminNoVePersonas`: 403;
  - `TestCerrarYReabrirPorApi`.
- [ ] **Paso 2: verlas fallar.** PRUEBA `./cmd/cogo/ -run 'Yo|LlavesAjenas|UnaSolaVez|RaizNo|NoEntraAlHall|NoAdmin|ReabrirPorApi'`.
- [ ] **Paso 3:** hacer la API y la pantalla. La pantalla, siguiendo la maqueta y las reglas del principio.
- [ ] **Paso 4: verlas pasar,** más `node --check internal/edificio/hall/hall.js`, y una prueba que busca `innerHTML`,
  `confirm(` y `alert(` en `hall.js` y no encuentra ninguno (`TestHallSinInnerHTML`).
- [ ] **Paso 5: mirarlo.** Levantar `cogo edificio` en local con dos oficinas y datos de ejemplo. Sacar captura de las
  dos vistas, en ancho de escritorio y de teléfono. Comparar con la maqueta.
- [ ] **Paso 6: commit.** `feat(edificio): el hall`.

### Tarea 11: dos oficinas de verdad

**Archivos:**
- Pruebas: `cmd/cogo/edificio_integracion_test.go`, con la etiqueta de build `integracion`

**Interfaces:**
- Consume: todo lo anterior. Compila el binario con `go build` en `t.TempDir()` y lo usa como `os.Executable()` del
  arrancador.

- [ ] **Paso 1: las pruebas.**
  - `TestDosOficinasNoSeMezclan`, con la portería y dos oficinas de verdad:
    - cambiar un parámetro por `/o/a/api/parametros` como titular no cambia el de `b`;
    - un `capture` por MCP con la llave de `a` no aparece en `search` con la llave de `b`;
    - el journal y la auditoría de cada una están en su carpeta;
  - `TestProcesoSinSecreto401`: un pedido directo a la dirección del proceso de `a`, sin el secreto, da 401;
  - `TestNotaCitaOtraOficina`: un `capture` en `b` con evidencia `/edificio/oficinas/a/<nota>.md:1-5`, después
    `verify`, deja la prueba rota y la nota de `b` no tiene texto de `a`;
  - `TestSeApagaYVuelve`: con `Quieta` de 2 s, la oficina se apaga y el pedido siguiente la vuelve a prender y
    contesta.
- [ ] **Paso 2: correrlas.** PRUEBA `-tags integracion ./cmd/cogo/ -run 'DosOficinas|SinSecreto|CitaOtra|SeApaga'`.
  Esperado: verde. Si alguna falla, es un error de las tareas 1 a 10 y se arregla ahí, con su prueba.
- [ ] **Paso 3: el CI.** Sumar `go test -tags integracion ./cmd/cogo/` al workflow `.github/workflows/docker.yml`,
  después de `go test ./...`.
- [ ] **Paso 4: commit.** `test: dos oficinas de verdad en el edificio`.

### Tarea 12: versión y documentación

**Archivos:**
- Modificar:
  - `cmd/cogo/serve.go`, `internal/web/web.go` y `plugins/cogo/.claude-plugin/plugin.json`: versión 0.3.0;
  - `docs/deploy.md`: sección «El edificio»;
  - `README.md` y `README.es.md`: una línea cada uno;
  - `docs/seguridad.md`: lo que ve quien administra el edificio.

**Contenido:**
- `deploy.md`, «El edificio»:
  - `cogo edificio --http :8080`;
  - el volumen `/edificio`;
  - las variables `COGO_ADMINS`, `COGO_DUENO_DEL_VAULT` y `COGO_EDIFICIO_MAX_PRENDIDAS`;
  - la migración;
  - cómo volver atrás;
  - lo de la sección 7.10 del diseño, tal cual.
- `seguridad.md`:
  - el encierro de las rutas;
  - el secreto de cada proceso;
  - los encabezados que la portería borra.

- [ ] **Paso 1:** hacer los cambios.
- [ ] **Paso 2: verlo.** PRUEBA `./...`, que incluye la prueba que obliga a que las tres versiones coincidan. Esperado:
  verde.
- [ ] **Paso 3: commit.** `release: 0.3.0, el edificio de oficinas`.

---

El deploy no es una tarea de este plan. Va con el OK de Diego y sigue la sección 9 del diseño.
