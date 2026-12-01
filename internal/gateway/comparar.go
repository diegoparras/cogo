package gateway

import (
	"fmt"
	"slices"
)

// La comparación de cada mejora en experimento: base contra variante, con los
// mismos pedidos reales repartidos por turnos.
//
// Qué compara:
//   - costo medio por pedido (con los precios cargados);
//   - qué parte de la entrada salió del caché;
//   - señales de calidad que la puerta puede ver: pedidos con error y respuestas
//     cortadas por límite de tokens. La puerta no sabe si la tarea salió bien:
//     eso lo dice la persona (o, más adelante, la cabeza). Estas señales solo
//     atajan lo evidente.
//
// Y no da un veredicto con pocos datos: hacen falta al menos 30 pedidos por
// grupo.

// MinimoPorGrupo es cuántos pedidos necesita cada grupo para opinar.
const MinimoPorGrupo = 30

// Grupo resume un brazo del experimento.
type Grupo struct {
	Pedidos      int     `json:"pedidos"`
	ConPrecio    int     `json:"con_precio"`
	CostoMedio   float64 `json:"costo_medio_usd"`
	DelCache     float64 `json:"del_cache"`   // fracción de la entrada que salió del caché
	TasaError    float64 `json:"tasa_error"`  // fracción con status >= 400
	TasaCorte    float64 `json:"tasa_corte"`  // fracción cortada por límite de tokens
	Aplicada     float64 `json:"aplicada"`    // fracción en que la mejora cambió el pedido
	LatenciaMs   float64 `json:"latencia_ms"` // media
	costoTotal   float64
	entradaTotal int64
	cacheTotal   int64
}

// Comparacion es el resultado de una mejora.
type Comparacion struct {
	Mejora    string   `json:"mejora"`
	Base      Grupo    `json:"base"`
	Variante  Grupo    `json:"variante"`
	Ahorro    *float64 `json:"ahorro,omitempty"` // 1 - costo variante / costo base
	CalidadOK bool     `json:"calidad_ok"`
	Veredicto string   `json:"veredicto"`
}

// Comparar arma la comparación de cada mejora que aparezca en los registros.
func Comparar(regs []Registro, precios map[string]Precio) []Comparacion {
	var out []Comparacion
	for _, mejora := range []string{MejoraCache, MejoraRuteo} {
		var base, vari Grupo
		for _, r := range regs {
			if !slices.Contains(r.Elegibles, mejora) {
				continue
			}
			switch r.Variante {
			case "base":
				base.sumar(r, precios, mejora)
			case mejora:
				vari.sumar(r, precios, mejora)
			}
		}
		if base.Pedidos == 0 && vari.Pedidos == 0 {
			continue
		}
		base.cerrar()
		vari.cerrar()
		c := Comparacion{Mejora: mejora, Base: base, Variante: vari}
		// La calidad no puede empeorar más de dos puntos en ninguna señal.
		c.CalidadOK = vari.TasaError <= base.TasaError+0.02 && vari.TasaCorte <= base.TasaCorte+0.02
		switch {
		case base.Pedidos < MinimoPorGrupo || vari.Pedidos < MinimoPorGrupo:
			c.Veredicto = fmt.Sprintf("faltan datos: %d y %d de %d pedidos por grupo", base.Pedidos, vari.Pedidos, MinimoPorGrupo)
		case base.ConPrecio < base.Pedidos || vari.ConPrecio < vari.Pedidos || base.CostoMedio == 0:
			c.Veredicto = "faltan precios para comparar en dólares"
		default:
			a := 1 - vari.CostoMedio/base.CostoMedio
			c.Ahorro = &a
			switch {
			case !c.CalidadOK:
				c.Veredicto = "no conviene: empeoran las señales de calidad"
			case a > 0:
				c.Veredicto = fmt.Sprintf("conviene: ahorra %.0f%% por pedido sin empeorar las señales", a*100)
			default:
				c.Veredicto = "no conviene: no ahorra"
			}
		}
		out = append(out, c)
	}
	return out
}

func (g *Grupo) sumar(r Registro, precios map[string]Precio, mejora string) {
	g.Pedidos++
	if p, ok := precioDe(precios, r.Modelo); ok {
		g.ConPrecio++
		g.costoTotal += (float64(r.Entrada)*p.Entrada + float64(r.Salida)*p.Salida +
			float64(r.CacheLectura)*p.CacheLectura + float64(r.CacheEscritura)*p.CacheEscritura) / 1e6
	}
	g.entradaTotal += r.Entrada + r.CacheLectura + r.CacheEscritura
	g.cacheTotal += r.CacheLectura
	if r.Status >= 400 {
		g.TasaError++
	}
	if r.Fin == "max_tokens" || r.Fin == "length" {
		g.TasaCorte++
	}
	if slices.Contains(r.Aplicadas, mejora) {
		g.Aplicada++
	}
	g.LatenciaMs += float64(r.LatenciaMs)
}

func (g *Grupo) cerrar() {
	if g.Pedidos == 0 {
		return
	}
	n := float64(g.Pedidos)
	if g.ConPrecio > 0 {
		g.CostoMedio = g.costoTotal / float64(g.ConPrecio)
	}
	if g.entradaTotal > 0 {
		g.DelCache = float64(g.cacheTotal) / float64(g.entradaTotal)
	}
	g.TasaError /= n
	g.TasaCorte /= n
	g.Aplicada /= n
	g.LatenciaMs /= n
}
