package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/diegoparras/cogo/internal/agentsmd"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// La skill de COGO, servida por el propio MCP.
//
// # POR QUÉ
//
// El protocolo de COGO —consultar antes de actuar, pedir permiso antes de lo
// irreversible, contar lo verificado sin escribir el color— vivía en archivos
// que había que copiar a cada proyecto: AGENTS.md, CLAUDE.md, el plugin. Con la
// extensión de skills de MCP (`io.modelcontextprotocol/skills`, SEP-2640), el
// reglamento llega con la conexión: el cliente lo lista, lo lee y lo carga
// cuando hace falta, y si COGO lo cambia, todos lo reciben.
//
// # CÓMO
//
// Una skill es un directorio con un SKILL.md (frontmatter con name y
// description). Se publica como recurso (`skill://cogo/SKILL.md`, que se lee
// con resources/read) y se anuncia con dos métodos propios: skills/list y
// skills/get. Cada archivo lleva su digest, para que el cliente detecte un
// cambio y pida aprobación de nuevo.
//
// Para los clientes que todavía no hablan la extensión, el mismo protocolo, en
// corto, va en las `instructions` del servidor, que casi todos muestran.

const (
	extSkills     = "io.modelcontextprotocol/skills"
	skillCogoURI  = "skill://cogo"
	skillCogoFile = "skill://cogo/SKILL.md"
	skillsTTLMs   = 10 * 60 * 1000 // diez minutos: el texto cambia con una versión, no a cada rato
)

// instruccionesCOGO es el protocolo en corto, para las `instructions` del
// servidor MCP. En inglés, como las descripciones de las tools.
const instruccionesCOGO = `COGO is this project's governed memory: every note carries a trust color that COGO computes (green = verified, yellow = probable, red = assumption). You obey the color; you never write it.
1. Before answering or changing anything here, call pack for colored context on the topic. Red notes are assumptions: do not rely on them.
2. Before a costly or irreversible action (deploy, migration, delete, publish, force push), call authorize with what you are about to do and the notes you rely on. If it says NOT AUTHORIZED, do not do it. If it says the request is waiting in the person's COGO inbox, tell the person; once they approve it there, call authorize again with the same action and the receipt.
3. When you verify something, call capture with the evidence and the check; COGO decides the color.
4. If you are about to guess, record the question with gap instead.
5. After a context compaction, or to catch up with another agent, call recall.`

// skillsListParams / skillsGetParams / resultados: la forma de la extensión.
type skillsListParams struct {
	mcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type skillsGetParams struct {
	mcp.ParamsBase
	URI string `json:"uri"`
}

type skillArchivo struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillEntrada struct {
	URI         string         `json:"uri"`
	Frontmatter map[string]any `json:"frontmatter"`
	Resources   []skillArchivo `json:"resources"`
}

type skillsListResult struct {
	mcp.ResultBase
	Skills     []skillEntrada `json:"skills"`
	NextCursor string         `json:"nextCursor,omitempty"`
	ResultType string         `json:"resultType"`
	TTLMs      int            `json:"ttlMs"`
	CacheScope string         `json:"cacheScope"`
}

type skillsGetResult struct {
	mcp.ResultBase
	Skill      skillEntrada `json:"skill"`
	ResultType string       `json:"resultType"`
	TTLMs      int          `json:"ttlMs"`
	CacheScope string       `json:"cacheScope"`
}

// frontmatter lee los campos `clave: valor` del bloque entre los dos `---`.
func frontmatter(md string) map[string]any {
	out := map[string]any{}
	if !strings.HasPrefix(md, "---\n") {
		return out
	}
	fin := strings.Index(md[4:], "\n---")
	if fin < 0 {
		return out
	}
	for _, linea := range strings.Split(md[4:4+fin], "\n") {
		k, v, ok := strings.Cut(linea, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

// skillCOGO arma la entrada de la skill a partir del texto canónico (el mismo
// que el plugin de Claude Code; ver internal/agentsmd).
func skillCOGO() (skillEntrada, string) {
	texto := agentsmd.Skill()
	suma := sha256.Sum256([]byte(texto))
	return skillEntrada{
		URI:         skillCogoURI,
		Frontmatter: frontmatter(texto),
		Resources: []skillArchivo{{
			URI: skillCogoFile, Digest: "sha256:" + hex.EncodeToString(suma[:]), Size: len(texto),
		}},
	}, texto
}

// opcionesServidorMCP declara la extensión de skills y lleva las instrucciones.
func opcionesServidorMCP() *mcp.ServerOptions {
	caps := &mcp.ServerCapabilities{}
	caps.AddExtension(extSkills, map[string]any{"directoryRead": false})
	return &mcp.ServerOptions{Instructions: instruccionesCOGO, Capabilities: caps}
}

// registrarSkill publica el SKILL.md como recurso y responde skills/list y
// skills/get. Va en todos los perfiles: el reglamento es para todos.
func registrarSkill(s *mcp.Server) {
	entrada, texto := skillCOGO()
	s.AddResource(&mcp.Resource{
		URI: skillCogoFile, Name: "cogo-skill", MIMEType: "text/markdown",
		Description: "The COGO protocol as an Agent Skill: when to look things up, ask permission and record what you verified.",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: skillCogoFile, MIMEType: "text/markdown", Text: texto}}}, nil
	})
	_ = mcp.AddReceivingCustomMethod(s, "skills/list",
		func(ctx context.Context, ss *mcp.ServerSession, p *skillsListParams) (*skillsListResult, error) {
			return &skillsListResult{Skills: []skillEntrada{entrada}, ResultType: "complete", TTLMs: skillsTTLMs, CacheScope: "public"}, nil
		})
	_ = mcp.AddReceivingCustomMethod(s, "skills/get",
		func(ctx context.Context, ss *mcp.ServerSession, p *skillsGetParams) (*skillsGetResult, error) {
			if p == nil || (p.URI != skillCogoURI && p.URI != skillCogoFile) {
				// La extensión pide -32602 para una URI que no existe.
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("skill desconocida: %q", uriDe(p))}
			}
			return &skillsGetResult{Skill: entrada, ResultType: "complete", TTLMs: skillsTTLMs, CacheScope: "public"}, nil
		})
}

func uriDe(p *skillsGetParams) string {
	if p == nil {
		return ""
	}
	return p.URI
}
