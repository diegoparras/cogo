package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/diegoparras/cogo/internal/core"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// registrarSearch registra el tool `search`. Ver tools.go para lo que comparten.
func registrarSearch(s *mcp.Server, d *deps) {
	dir, loadVault, contradictions := d.dir, d.loadVault, d.contradictions
	mcp.AddTool(s, &mcp.Tool{
		Name:        "search",
		Description: "List notes matching a query. The text gives one line per hit (id, color, a one-line summary); structuredContent carries the full notes (`resultados`: id, project, type, full text, author, verified date, color, and `estado` when a note is not active). Ranks by MEANING (embeddings) when an embedding model is configured, else keyword BM25.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, any, error) {
		vault, err := loadVault()
		if err != nil {
			return errResult(err), nil, nil
		}
		// Optional semantic ranking; on any failure it falls through to keyword.
		if in.Query != "" {
			if ep := embedProvider(dir); ep != nil && ep.EmbedAvailable() {
				if out, orden, ok := semanticSearch(ctx, dir, vault, contradictions(), in, ep); ok {
					return textResult(out), resultadosDe(vault, orden), nil
				}
			}
		}
		hits := core.Search(vault, contradictions(), in.Query, in.Project, today(), in.Limit, in.IncludeArchived)
		if len(hits) == 0 {
			return textResult("no matching notes"), resultadosDe(vault, nil), nil
		}
		orden := make([]ordenado, 0, len(hits))
		var b strings.Builder
		for _, h := range hits {
			estado := h.State
			if estado == "" && h.Latent {
				estado = "dormant"
			}
			orden = append(orden, ordenado{ID: h.ID, Color: h.Color.String(), Estado: estado})
			fmt.Fprintf(&b, "- %s `%s` — %s", h.Color, h.ID, h.Summary)
			if h.State != "" {
				fmt.Fprintf(&b, " [%s]", h.State)
			}
			if h.Latent {
				// Aparece en la búsqueda pero NO en el pack. Decirlo evita que un
				// agente la dé por parte de su contexto: si la quiere usar tiene
				// que abrirla, y abrirla es exactamente lo que la devuelve.
				b.WriteString(" [dormant — not in your pack; open it to bring it back]")
			}
			b.WriteString("\n")
		}
		return textResult(b.String()), resultadosDe(vault, orden), nil
	})
}

// ordenado es un acierto de la búsqueda: qué nota y de qué color, en el orden en que se lista.
type ordenado struct{ ID, Color, Estado string }

// resultadoNota y resultadosOut son el structuredContent de search: siempre un objeto con la lista (vacía, no null).
// `texto` es el cuerpo entero de la nota, no el resumen de una línea del texto.
type resultadoNota struct {
	ID         string `json:"id"`
	Proyecto   string `json:"proyecto"`
	Tipo       string `json:"tipo"`
	Texto      string `json:"texto"`
	Autor      string `json:"autor,omitempty"`
	Verificada string `json:"verificada"`
	Color      string `json:"color"`
	// Estado repite el rótulo del texto: archived, retracted, superseded o dormant. La nota activa no lo trae.
	Estado string `json:"estado,omitempty"`
}

type resultadosOut struct {
	Resultados []resultadoNota `json:"resultados"`
}

// resultadosDe arma los datos ordenados desde los aciertos, sea por palabras o por significado.
func resultadosDe(vault map[string]*core.Note, orden []ordenado) resultadosOut {
	out := resultadosOut{Resultados: []resultadoNota{}}
	for _, o := range orden {
		n := vault[o.ID]
		if n == nil {
			continue
		}
		out.Resultados = append(out.Resultados, resultadoNota{
			ID: n.ID, Proyecto: n.Project, Tipo: n.Type, Texto: n.Body, Autor: n.Author,
			Verificada: n.LastVerified.String(), Color: o.Color, Estado: o.Estado,
		})
	}
	return out
}
