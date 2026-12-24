package main

import (
	"context"
	"fmt"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/huella"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type huellaIn struct {
	Huellas []huella.Huella `json:"huellas" jsonschema:"1 to 100 footprints"`
}

type estadoIn struct {
	IDs []string `json:"ids" jsonschema:"1 to 100 footprint ids"`
}

type huellaOut struct {
	Guardadas  int              `json:"guardadas"`
	Rechazadas []huella.Rechazo `json:"rechazadas"`
}

type estadoOut struct {
	Huellas []huella.Estado `json:"huellas"`
}

// llaveDe es de quién son las huellas: la llave que llama. Sin llave (stdio) es `root`.
func llaveDe(ctx context.Context) string {
	if c := auth.CallerCtx(ctx); c != "" {
		return c
	}
	return "root"
}

func registrarHuella(s *mcp.Server, d *deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "huella",
		Description: "For a client with a memory of its own: leave a footprint of each memory, never its text. Each item: " +
			"`accion` (nacer | confirmar | contradecir | quitar), `id` (like mail:abc123), `fecha` (YYYY-MM-DD), `origen` " +
			"(human | tercero | agent), `tipo` (one lowercase word) and optionally `prueba` (secretaria://evidencia/<ref>). " +
			"`quitar` only needs `id`. Anything else is rejected and not stored. Footprints are not notes: pack, search and " +
			"recall never show them. Ask their color with `estado`.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in huellaIn) (*mcp.CallToolResult, any, error) {
		quien := llaveDe(ctx)
		n, rechazadas, err := huella.Compartido(d.dir).Anotar(quien, in.Huellas)
		if err != nil {
			return errResult(err), nil, nil
		}
		ids := make([]string, 0, len(in.Huellas))
		for _, h := range in.Huellas {
			ids = append(ids, h.ID)
		}
		comprobarPendientes(d, quien, ids)
		txt := fmt.Sprintf("Saved %d of %d footprints; %d rejected for their form.", n, len(in.Huellas), len(rechazadas))
		if rechazadas == nil {
			rechazadas = []huella.Rechazo{}
		}
		return textResult(txt), huellaOut{n, rechazadas}, nil
	})
}

func registrarEstado(s *mcp.Server, d *deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "estado",
		Description: "The color (green, yellow, red, ungraded), the reason and whether it went dormant (`latente`) of up " +
			"to 100 footprints left with `huella`, in the order you ask. It does not wait for the network: proofs are " +
			"checked in the background, so ask again later. Each call counts as a consultation.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in estadoIn) (*mcp.CallToolResult, any, error) {
		quien := llaveDe(ctx)
		es, err := huella.Compartido(d.dir).Estados(quien, in.IDs, huella.Opciones{
			Afuera:           auth.AfueraCtx(ctx),
			VentanaDias:      pars.Entero("frescura.otros"),
			DiasSinConsultar: pars.Entero("olvido.dias_sin_consultar"),
		})
		if err != nil {
			return errResult(err), nil, nil
		}
		comprobarPendientes(d, quien, in.IDs)
		colores, desconocidas := map[string]int{}, 0
		for _, e := range es {
			if e.Conocida {
				colores[e.Color]++
			} else {
				desconocidas++
			}
		}
		txt := fmt.Sprintf("%d footprints: %d green, %d yellow, %d red, %d ungraded, %d unknown.", len(es),
			colores["green"], colores["yellow"], colores["red"], colores["ungraded"], desconocidas)
		return textResult(txt), estadoOut{es}, nil
	})
}

func comprobarPendientes(d *deps, quien string, ids []string) {
	d.comprobador.Pedir(quien, huella.Compartido(d.dir).Pendientes(quien, ids, huella.Cada))
}
