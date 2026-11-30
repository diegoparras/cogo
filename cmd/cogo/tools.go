package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/artifact"
	"github.com/diegoparras/cogo/internal/contra"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/ghsource"
	"github.com/diegoparras/cogo/internal/scrub"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// deps es lo que todos los tools necesitan del proceso: el vault, el caché,
// el escáner, el almacén de artefactos. Antes vivían como variables
// capturadas por dieciséis closures dentro de una función de seiscientas
// líneas; ahora cada tool está en su archivo y recibe esto.
type deps struct {
	dir            string
	scrubber       scrub.Scrubber
	store          artifact.Store
	cache          *core.VaultCache
	loadVault      func() (map[string]*core.Note, error)
	contradictions func() map[string]bool
}

// registradores es la lista de tools, uno por archivo. El orden es el de
// tools/list.
var registradores = []registrador{
	{"pack", registrarPack, false},
	{"stash", registrarStash, false},
	{"recall", registrarRecall, false},
	{"reflect", registrarReflect, false},
	{"lease", registrarLease, false},
	{"search", registrarSearch, false},
	{"open", registrarOpen, false},
	{"gap", registrarGap, false},
	{"authorize", registrarAuthorize, false},
	{"capture", registrarCapture, false},
	{"verify", registrarVerify, false},
	{"archive", registrarArchive, false},
	{"restore", registrarRestore, false},
	{"remove", registrarRemove, false},
	// Las radiografías miran el diálogo, no el vault. Se pueden dejar afuera.
	{"guard", registrarGuard, true},
	{"xray", registrarXray, true},
}

type registrador struct {
	nombre      string
	f           func(*mcp.Server, *deps)
	radiografia bool // no lee ni escribe el vault; opcional en `serve`
}

// Los perfiles deciden qué tools ve el agente. Un chat no necesita dieciséis
// herramientas: necesita consultar, contar lo que encontró, preguntar, pedir
// permiso y ponerse al día. Un agente de código usa el resto. Y las
// radiografías no son memoria: se encienden a propósito.
const (
	PerfilSimple   = "simple"   // las cinco puertas
	PerfilCompleto = "completo" // todo lo que toca el vault (el valor por defecto)
	PerfilTodo     = "todo"     // completo + guard y xray
)

// perfilSimple son las cinco puertas, en palabras de persona: consultar (pack),
// contar (capture), preguntar (gap), pedir permiso (authorize) y ponerse al día
// (recall).
var perfilSimple = map[string]bool{"pack": true, "capture": true, "gap": true, "authorize": true, "recall": true}

// opcionesMCP es lo que `serve` decide sobre qué se expone.
type opcionesMCP struct {
	Perfil          string // simple | completo | todo; vacío = completo
	SinRadiografias bool   // compatibilidad: deja afuera guard y xray aunque el perfil sea "todo"
}

// validarPerfil rechaza un perfil desconocido en vez de caer en silencio a otro.
func validarPerfil(p string) error {
	switch p {
	case "", PerfilSimple, PerfilCompleto, PerfilTodo:
		return nil
	}
	return fmt.Errorf("perfil desconocido %q: usá simple, completo o todo", p)
}

// incluye dice si el perfil expone ese tool.
func (o opcionesMCP) incluye(r registrador) bool {
	p := o.Perfil
	if p == "" {
		p = PerfilCompleto
	}
	if r.radiografia {
		return p == PerfilTodo && !o.SinRadiografias
	}
	if p == PerfilSimple {
		return perfilSimple[r.nombre]
	}
	return true
}

// radiografiasEncendidas dice si guard y xray están a la vista, para que el
// visor muestre o esconda sus pestañas con el mismo criterio que el MCP.
func (o opcionesMCP) radiografiasEncendidas() bool {
	return o.Perfil == PerfilTodo && !o.SinRadiografias
}

// newMCPServer arma el servidor con el perfil por defecto: el mismo que expone
// `serve` sin banderas, y el que lista el manifiesto del .mcpb.
func newMCPServer(dir string) *mcp.Server { return newMCPServerCon(dir, opcionesMCP{}) }

func newMCPServerCon(dir string, o opcionesMCP) *mcp.Server {
	return newMCPServerDeps(nuevasDeps(dir), o)
}

// newMCPServerDeps arma un servidor sobre dependencias ya creadas, para que los
// servidores de cada perfil compartan el mismo caché, escáner y almacén.
func newMCPServerDeps(d *deps, o opcionesMCP) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "cogo", Version: version}, opcionesServidorMCP())
	registrarSkill(s)
	for _, r := range registradores {
		if !o.incluye(r) {
			continue
		}
		r.f(s, d)
	}
	return s
}

// nuevasDeps arma lo que comparten los tools. Está separado de newMCPServer
// porque el hook de la CLI usa la misma política de `authorize` sin levantar
// un servidor.
func nuevasDeps(dir string) *deps {
	scrubber := scrub.FromEnv()
	store := artifact.FromEnv(dir) // R2 if COGO_R2_* is set, else disk under .cogo/artifacts
	// Resolve "artifact://<sha>" evidence against the store: present → the citation
	// holds; gone → it breaks and the color degrades. Content-addressed, so it can
	// only exist or not — verify recomputes instead of trusting a stale claim.
	core.SetArtifactChecker(func(sha string) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ok, _ := store.Has(ctx, sha)
		return ok
	})
	// Resolve "github://owner/repo@ref/path" evidence against the GitHub API, so a
	// hosted COGO (no working copy on disk) can still check file citations — and
	// so a note stays green only while the cited file's blob SHA hasn't moved.
	gh := ghsource.FromEnv()
	core.SetGitHubResolver(func(owner, repo, ref, path string) (string, bool, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		sha, found, err := gh.FileSHA(ctx, owner, repo, ref, path)
		if err != nil {
			return "", false, false // couldn't check: stays unchecked
		}
		return sha, found, true
	})
	cache := core.NewVaultCache(dir) // mtime-keyed reads: the MCP is a long-running server
	// loadVault reads the vault and checks that evidence refs resolve, so the
	// color an agent consumes reflects broken citations (see core.ResolveEvidence).
	// Evidence roots are re-read each call (tiny file) so UI edits take effect live.
	loadVault := func() (map[string]*core.Note, error) {
		v, err := cache.Load()
		if err != nil {
			return nil, err
		}
		core.ResolveEvidence(v, core.LoadEvidenceRoots(dir))
		return v, nil
	}
	// contradictions is the set of note ids under an OPEN contradiction, read fresh
	// from the persisted store each call (tiny file). Feeding it to the color engine
	// is what makes an agent over MCP see red-by-contradiction — the same paint the
	// visor shows — instead of a color blind to the store the human curates.
	contradictions := func() map[string]bool { return contra.Open(dir).OpenNoteSet() }

	return &deps{dir: dir, scrubber: scrubber, store: store, cache: cache,
		loadVault: loadVault, contradictions: contradictions}
}

// servidoresPorPerfil devuelve el servidor que corresponde a cada perfil de
// token. Un token sin perfil (o la raíz, o una sesión) usa el del servidor. Los
// demás se arman la primera vez que se piden y comparten las dependencias: un
// solo vault, un solo caché. Como cada servidor solo registra los tools de su
// perfil, un tool ajeno no se puede ni listar ni llamar: el límite es por
// construcción, no un filtro que alguien se pueda olvidar.
func servidoresPorPerfil(d *deps, base opcionesMCP, porDefecto *mcp.Server) func(perfil string) *mcp.Server {
	var mu sync.Mutex
	hechos := map[string]*mcp.Server{}
	defecto := base.Perfil
	if defecto == "" {
		defecto = PerfilCompleto
	}
	return func(perfil string) *mcp.Server {
		if perfil == "" || perfil == defecto || validarPerfil(perfil) != nil {
			return porDefecto
		}
		mu.Lock()
		defer mu.Unlock()
		if s, ok := hechos[perfil]; ok {
			return s
		}
		s := newMCPServerDeps(d, opcionesMCP{Perfil: perfil, SinRadiografias: base.SinRadiografias})
		hechos[perfil] = s
		return s
	}
}
