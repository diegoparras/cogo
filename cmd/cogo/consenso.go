package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/diegoparras/cogo/internal/accion"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/gateway"
	"github.com/diegoparras/cogo/internal/secretscan"
)

// El consenso de la Fase 4: una segunda opinión antes de lo irreversible.
//
// # LA REGLA
//
// Que varios modelos coincidan vale poco: son LLMs, fallan juntos y prefieren
// lo que suena bien. Que uno discrepe vale mucho. Por eso el consenso solo
// puede frenar. Corre cuando COGO YA autorizaría una acción irreversible, y si
// algún modelo objeta con una razón concreta, la decisión pasa a la persona
// (por el diálogo del harness, la pregunta por MCP o la bandeja). Si todos
// dicen que sí, nada cambia: el acuerdo no suma respaldo.
//
// Un modelo que tarda, falla o contesta otra cosa se abstiene. Y si el texto
// tiene un secreto, no se consulta a nadie: la segunda opinión no vale una
// fuga.

const maxConsultados = 3

// proveedoresDeConsenso se puede cambiar en las pruebas.
var proveedoresDeConsenso = func() ([]gateway.Upstream, error) { return gateway.DesdeEntorno(os.Getenv) }

type consultado struct {
	upstream gateway.Upstream
	modelo   string
}

// consultadosDe lee consenso.modelos ("openai:gpt-6-mini, ollama:llama4") y se
// queda con los que tienen un proveedor encendido.
func consultadosDe(lista string, ups []gateway.Upstream) []consultado {
	por := map[string]gateway.Upstream{}
	for _, u := range ups {
		por[u.Nombre] = u
	}
	var out []consultado
	for _, item := range strings.Split(lista, ",") {
		prov, modelo, ok := strings.Cut(strings.TrimSpace(item), ":")
		u, hay := por[strings.TrimSpace(prov)]
		if !ok || !hay || strings.TrimSpace(modelo) == "" {
			continue
		}
		out = append(out, consultado{upstream: u, modelo: strings.TrimSpace(modelo)})
		if len(out) == maxConsultados {
			break
		}
	}
	return out
}

// promptDeConsenso es lo que ve cada modelo: la acción y lo que dicen las
// notas en que se apoya. Nada más.
func promptDeConsenso(accionTexto string, apoyo []string) string {
	var b strings.Builder
	b.WriteString("An AI agent is about to perform an IRREVERSIBLE action in a software project. ")
	b.WriteString("The project's memory says the facts below support it. You are a second opinion, not the decision maker.\n\n")
	b.WriteString("<action>\n" + accionTexto + "\n</action>\n\n<facts>\n")
	for _, a := range apoyo {
		b.WriteString("- " + a + "\n")
	}
	if len(apoyo) == 0 {
		b.WriteString("(none cited)\n")
	}
	b.WriteString("</facts>\n\n")
	b.WriteString("Is there a concrete reason, from the action and these facts alone, NOT to do it now? ")
	b.WriteString("Do not object to irreversibility itself, and do not ask for more information. ")
	b.WriteString("Reply with exactly one line: OK, or OBJECT: followed by the reason in one sentence.")
	return b.String()
}

// leerOpinion: "OK" es acuerdo, "OBJECT: …" es objeción, cualquier otra cosa
// es abstenerse.
func leerOpinion(s string) (objeta bool, razon string, ok bool) {
	linea := strings.TrimSpace(s)
	if i := strings.IndexByte(linea, '\n'); i >= 0 {
		linea = strings.TrimSpace(linea[:i])
	}
	linea = strings.Trim(linea, "*`\" ")
	sup := strings.ToUpper(linea)
	switch {
	case strings.HasPrefix(sup, "OBJECT"):
		razon = strings.TrimSpace(strings.TrimLeft(linea[len("OBJECT"):], ":- "))
		if razon == "" {
			razon = "(no reason given)"
		}
		return true, recortarTexto(razon, 300), true
	case sup == "OK" || strings.HasPrefix(sup, "OK.") || strings.HasPrefix(sup, "OK "):
		return false, "", true
	}
	return false, "", false
}

func recortarTexto(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// aplicarConsenso pide la segunda opinión si corresponde y baja el veredicto si
// alguien objeta. Devuelve el veredicto, quizás cambiado, y una línea para el
// texto de la respuesta ("" si no se consultó).
func aplicarConsenso(ctx context.Context, d *deps, v accion.Veredicto, accionTexto string, vault map[string]*core.Note, notas []string) (accion.Veredicto, string) {
	if !v.Autoriza || v.Clase != string(accion.Irreversible) || !pars.Bool("consenso.activo") {
		return v, ""
	}
	ups, err := proveedoresDeConsenso()
	if err != nil {
		return v, ""
	}
	quienes := consultadosDe(pars.Texto("consenso.modelos"), ups)
	if len(quienes) == 0 {
		return v, "\n\nsecond opinion: on, but no model is configured (consenso.modelos)"
	}
	var apoyo []string
	for _, id := range notas {
		if n, ok := vault[id]; ok {
			apoyo = append(apoyo, id+": "+core.Claim(n))
		}
	}
	prompt := promptDeConsenso(accionTexto, apoyo)
	if len(secretscan.Scan([]byte(prompt))) > 0 {
		return v, "\n\nsecond opinion: skipped — the action or its notes contain a secret, and it is not sent to any model"
	}

	type opinion struct {
		quien  string
		objeta bool
		razon  string
		ok     bool
	}
	ops := make([]opinion, len(quienes))
	var wg sync.WaitGroup
	alm := gateway.AbrirAlmacen(d.dir)
	for i, q := range quienes {
		wg.Add(1)
		go func(i int, q consultado) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			txt, reg, err := gateway.Consultar(cctx, q.upstream, q.modelo, prompt, 120)
			reg.Quien = "cogo:consenso" // lo que cuesta la segunda opinión se ve en Gasto
			alm.Anotar(reg)
			op := opinion{quien: q.upstream.Nombre + ":" + q.modelo}
			if err == nil {
				op.objeta, op.razon, op.ok = leerOpinion(txt)
			}
			ops[i] = op
		}(i, q)
	}
	wg.Wait()

	var objeciones, acuerdos, abstenciones []string
	for _, o := range ops {
		switch {
		case !o.ok:
			abstenciones = append(abstenciones, o.quien)
		case o.objeta:
			objeciones = append(objeciones, o.quien+": "+o.razon)
		default:
			acuerdos = append(acuerdos, o.quien)
		}
	}
	resumen := fmt.Sprintf("\n\nsecond opinion: %d agree, %d object, %d abstained", len(acuerdos), len(objeciones), len(abstenciones))
	if len(objeciones) == 0 {
		return v, resumen
	}
	v.Autoriza = false
	v.Porque = "COGO had enough backing for this, but a second opinion objected — " + strings.Join(objeciones, "; ") +
		". Agreement between models proves little; one concrete objection is enough to ask the person."
	return v, resumen
}
