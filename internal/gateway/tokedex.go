package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/atomico"
)

// Tokedex (Artificial Analysis, MIT) publica un catálogo de modelos: el precio
// de cada uno con la documentación de donde sale y la fecha en que se revisó,
// y para muchos, su índice de inteligencia, cuánto cuesta y cuánto tarda una
// tarea de ese índice.
//
// COGO lo usa para dos cosas:
//
//   - Precios con fuente. COGO no inventa precios ("un precio inventado es un
//     ahorro inventado"); estos no son inventados: cada uno dice de dónde sale.
//     Se guardan en .cogo/precios.json con la fuente y la fecha, y nunca pisan
//     un precio que la persona cargó a mano.
//   - Sugerencias de ruteo. Para un modelo que usás, qué modelo más barato del
//     mismo proveedor rinde parecido en el índice. Es una sugerencia: un
//     benchmark no son tus tareas, y el ruteo igual se prueba en experimento.

// URLTokedex es de donde se baja el catálogo (COGO_TOKEDEX_URL lo cambia).
const URLTokedex = "https://tokedex.artificialanalysis.ai/catalog.json"

const maxCatalogo = 8 << 20

// Solo los proveedores a los que la puerta llega directo: el precio de un
// revendedor (Bedrock, Azure, OpenRouter...) es otro precio.
var prefijosPropios = map[string]string{
	"anthropic-messages":      "anthropic",
	"openai-chat-completions": "openai",
	"openai-responses":        "openai",
	"xai-chat-completions":    "xai",
	"xai-responses":           "xai",
}

// FuenteTokedex marca un precio que vino del catálogo.
const FuenteTokedex = "tokedex"

// Benchmark es lo que Artificial Analysis midió de un modelo.
type Benchmark struct {
	Inteligencia  float64 `json:"inteligencia"`       // Intelligence Index, 0-100
	CostoTarea    float64 `json:"costo_tarea_usd"`    // una tarea del índice, en dólares
	SegundosTarea float64 `json:"segundos_tarea"`     // cuánto tarda
	Estimado      bool    `json:"estimado,omitempty"` // el índice es una estimación
	Razonamiento  bool    `json:"razonamiento"`       // la variante medida razona
	Variante      string  `json:"variante,omitempty"` // default, high, ...
}

// ModeloTokedex es un modelo del catálogo, de un proveedor al que llega la puerta.
type ModeloTokedex struct {
	Modelo    string     `json:"modelo"`
	Proveedor string     `json:"proveedor"`
	Precio    Precio     `json:"precio"`
	Bench     *Benchmark `json:"benchmark,omitempty"`
}

// LeerCatalogoTokedex interpreta catalog.json.
func LeerCatalogoTokedex(b []byte) ([]ModeloTokedex, error) {
	var cat struct {
		Endpoints []struct {
			EndpointID string `json:"endpointId"`
			Prices     struct {
				Input       *string `json:"input"`
				Output      *string `json:"output"`
				CachedInput *string `json:"cachedInput"`
				CacheWrite  *string `json:"cacheWrite"`
			} `json:"prices"`
			Sources struct {
				Rates struct {
					Kind          string `json:"kind"`
					Documentation string `json:"documentation"`
					RetrievedAt   string `json:"retrievedAt"`
					CapturedAt    string `json:"capturedAt"`
				} `json:"rates"`
			} `json:"sources"`
		} `json:"endpoints"`
		Models []struct {
			ModelID  string `json:"modelId"`
			Variants []struct {
				VariantID         string `json:"variantId"`
				Reasoning         bool   `json:"reasoning"`
				IntelligenceIndex *struct {
					Value     float64 `json:"value"`
					Estimated bool    `json:"estimated"`
				} `json:"intelligenceIndex"`
				CostPerTask *struct {
					USD string `json:"usd"`
				} `json:"costPerTask"`
				TimePerTask *struct {
					Seconds float64 `json:"seconds"`
				} `json:"timePerTask"`
			} `json:"variants"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &cat); err != nil {
		return nil, fmt.Errorf("el catálogo de Tokedex no es JSON válido: %w", err)
	}
	if len(cat.Endpoints) == 0 {
		return nil, fmt.Errorf("el catálogo de Tokedex no trae precios")
	}
	bench := map[string]*Benchmark{}
	for _, m := range cat.Models {
		slug := strings.TrimPrefix(m.ModelID, "aa-release:")
		for _, v := range m.Variants {
			if v.IntelligenceIndex == nil || v.CostPerTask == nil {
				continue
			}
			costo, ok := numero(&v.CostPerTask.USD)
			if !ok {
				continue
			}
			b := &Benchmark{Inteligencia: v.IntelligenceIndex.Value, CostoTarea: costo, Estimado: v.IntelligenceIndex.Estimated,
				Razonamiento: v.Reasoning, Variante: v.VariantID}
			if v.TimePerTask != nil {
				b.SegundosTarea = v.TimePerTask.Seconds
			}
			// Para comparar parejo, el mismo nivel de esfuerzo en todos.
			if ya, hay := bench[slug]; !hay || rangoVariante(v.VariantID) < rangoVariante(ya.Variante) {
				bench[slug] = b
			}
		}
	}
	por := map[string]*ModeloTokedex{}
	for _, e := range cat.Endpoints {
		pre, modelo, ok := strings.Cut(e.EndpointID, "--")
		prov, propio := prefijosPropios[pre]
		if !ok || !propio || modelo == "" {
			continue
		}
		in, ok1 := numero(e.Prices.Input)
		out, ok2 := numero(e.Prices.Output)
		if !ok1 || !ok2 {
			continue
		}
		revisado := e.Sources.Rates.RetrievedAt
		if revisado == "" {
			revisado = e.Sources.Rates.CapturedAt
		}
		p := Precio{Entrada: in, Salida: out, Fuente: FuenteTokedex,
			Documentacion: e.Sources.Rates.Documentation, Revisado: revisado}
		p.CacheLectura, _ = numero(e.Prices.CachedInput)
		p.CacheEscritura, _ = numero(e.Prices.CacheWrite)
		k := prov + "/" + modelo
		// Si el mismo modelo aparece en dos dialectos del mismo proveedor,
		// vale el de chat completions (el que usa la puerta).
		if _, existe := por[k]; existe && pre != "openai-chat-completions" && pre != "xai-chat-completions" {
			continue
		}
		por[k] = &ModeloTokedex{Modelo: modelo, Proveedor: prov, Precio: p, Bench: bench[slugDe(modelo)]}
	}
	out := make([]ModeloTokedex, 0, len(por))
	for _, m := range por {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Proveedor != out[j].Proveedor {
			return out[i].Proveedor < out[j].Proveedor
		}
		return out[i].Modelo < out[j].Modelo
	})
	return out, nil
}

// rangoVariante ordena los niveles de esfuerzo medidos: se compara con el
// mismo en todos los modelos, "high" si está.
func rangoVariante(v string) int {
	for i, x := range []string{"default", "high", "medium", "xhigh", "max", "low"} {
		if v == x {
			return i
		}
	}
	return 99
}

// slugDe: gpt-6.1-sol → gpt-6-1-sol, como lo nombra Artificial Analysis.
func slugDe(modelo string) string {
	return strings.ToLower(strings.ReplaceAll(modelo, ".", "-"))
}

// numero lee un precio: un número finito, no negativo y razonable.
func numero(s *string) (float64, bool) {
	if s == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(*s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100000 {
		return 0, false
	}
	return v, true
}

// BajarCatalogoTokedex lo trae de internet: https, con tiempo y tamaño acotados,
// sin seguir redirecciones a otro host.
func BajarCatalogoTokedex(ctx context.Context, direccion string) ([]byte, error) {
	if direccion == "" {
		direccion = URLTokedex
	}
	u, err := url.Parse(direccion)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("la dirección del catálogo tiene que ser https")
	}
	cli := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Host != u.Host || len(via) > 3 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cogo")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("no se pudo bajar el catálogo de Tokedex: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("el catálogo de Tokedex contestó %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogo+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxCatalogo {
		return nil, fmt.Errorf("el catálogo de Tokedex pesa más de lo esperado")
	}
	return b, nil
}

// Importacion es lo que pasó al traer los precios.
type Importacion struct {
	Agregados    int      `json:"agregados"`
	Actualizados int      `json:"actualizados"`
	Iguales      int      `json:"iguales"`
	Respetados   []string `json:"respetados"` // precios cargados a mano: no se tocan
	Revisado     string   `json:"revisado"`   // la revisión más reciente del catálogo
}

// ImportarPrecios mezcla los precios del catálogo con .cogo/precios.json y
// guarda el catálogo en .cogo/tokedex/catalog.json para las sugerencias.
func ImportarPrecios(vault string, catalogo []byte) (Importacion, error) {
	var imp Importacion
	ms, err := LeerCatalogoTokedex(catalogo)
	if err != nil {
		return imp, err
	}
	precios := LeerPrecios(vault)
	if precios == nil {
		precios = map[string]Precio{}
	}
	for _, m := range ms {
		actual, hay := precios[m.Modelo]
		switch {
		case !hay:
			precios[m.Modelo] = m.Precio
			imp.Agregados++
		case actual.Fuente != FuenteTokedex:
			imp.Respetados = append(imp.Respetados, m.Modelo)
		case actual == m.Precio:
			imp.Iguales++
		default:
			precios[m.Modelo] = m.Precio
			imp.Actualizados++
		}
		if m.Precio.Revisado > imp.Revisado {
			imp.Revisado = m.Precio.Revisado
		}
	}
	sort.Strings(imp.Respetados)
	dir := filepath.Join(vault, ".cogo")
	if err := os.MkdirAll(filepath.Join(dir, "tokedex"), 0o700); err != nil {
		return imp, err
	}
	b, err := json.MarshalIndent(precios, "", "  ")
	if err != nil {
		return imp, err
	}
	if err := atomico.Escribir(filepath.Join(dir, "precios.json"), b, 0o600); err != nil {
		return imp, err
	}
	if err := atomico.Escribir(filepath.Join(dir, "tokedex", "catalog.json"), catalogo, 0o600); err != nil {
		return imp, err
	}
	return imp, nil
}

// CatalogoGuardado devuelve el último catálogo importado (nil si no hay).
func CatalogoGuardado(vault string) []ModeloTokedex {
	b, err := os.ReadFile(filepath.Join(vault, ".cogo", "tokedex", "catalog.json"))
	if err != nil {
		return nil
	}
	ms, _ := LeerCatalogoTokedex(b)
	return ms
}

// Candidato es un modelo más barato que se podría probar en lugar de otro.
type Candidato struct {
	Modelo       string  `json:"modelo"`
	Inteligencia float64 `json:"inteligencia"`
	CostoTarea   float64 `json:"costo_tarea_usd"`
	Ahorro       float64 `json:"ahorro"` // 1 - costo/costo del original, por tarea
	Estimado     bool    `json:"estimado,omitempty"`
	// Mejor: más barato Y al menos igual de inteligente. Ahí no hace falta
	// rutear lo simple: conviene cambiar el modelo en la herramienta.
	Mejor bool `json:"mejor,omitempty"`
}

// Sugerencia es, para un modelo que usás, los candidatos para rutear lo simple.
type Sugerencia struct {
	Modelo       string      `json:"modelo"`
	Proveedor    string      `json:"proveedor"`
	Inteligencia float64     `json:"inteligencia"`
	CostoTarea   float64     `json:"costo_tarea_usd"`
	Candidatos   []Candidato `json:"candidatos"`
	YaRuteado    string      `json:"ya_ruteado,omitempty"`
}

// Sugerir arma las sugerencias para los modelos usados. Un candidato tiene que
// ser del mismo proveedor (el ruteo cambia el modelo, no la puerta), más
// barato por tarea, y del medio de la tabla para arriba en inteligencia:
// al menos la mitad del índice del original. Van los tres más inteligentes.
func Sugerir(ms []ModeloTokedex, usados []string, ruteo map[string]string) []Sugerencia {
	var out []Sugerencia
	vistos := map[string]bool{}
	for _, u := range usados {
		orig := buscarModelo(ms, u)
		if orig == nil || orig.Bench == nil || vistos[orig.Modelo] {
			continue
		}
		vistos[orig.Modelo] = true
		s := Sugerencia{Modelo: u, Proveedor: orig.Proveedor, Inteligencia: orig.Bench.Inteligencia,
			CostoTarea: orig.Bench.CostoTarea, YaRuteado: ruteo[u]}
		for _, m := range ms {
			if m.Proveedor != orig.Proveedor || m.Modelo == orig.Modelo || m.Bench == nil || m.Bench.CostoTarea <= 0 {
				continue
			}
			if m.Bench.CostoTarea >= orig.Bench.CostoTarea || m.Bench.Inteligencia < orig.Bench.Inteligencia/2 {
				continue
			}
			s.Candidatos = append(s.Candidatos, Candidato{Modelo: m.Modelo, Inteligencia: m.Bench.Inteligencia,
				CostoTarea: m.Bench.CostoTarea, Ahorro: 1 - m.Bench.CostoTarea/orig.Bench.CostoTarea, Estimado: m.Bench.Estimado,
				Mejor: m.Bench.Inteligencia >= orig.Bench.Inteligencia})
		}
		sort.Slice(s.Candidatos, func(i, j int) bool { return s.Candidatos[i].Inteligencia > s.Candidatos[j].Inteligencia })
		if len(s.Candidatos) > 3 {
			s.Candidatos = s.Candidatos[:3]
		}
		if len(s.Candidatos) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// buscarModelo encuentra un modelo usado en el catálogo: exacto, o el nombre
// más largo que sea prefijo (claude-haiku-5-5-20261001 → claude-haiku-5-5).
func buscarModelo(ms []ModeloTokedex, usado string) *ModeloTokedex {
	var mejor *ModeloTokedex
	for i := range ms {
		if ms[i].Modelo == usado {
			return &ms[i]
		}
		if strings.HasPrefix(usado, ms[i].Modelo+"-") && (mejor == nil || len(ms[i].Modelo) > len(mejor.Modelo)) {
			mejor = &ms[i]
		}
	}
	return mejor
}

// PonerRuteo agrega (o quita, con destino "") una regla en .cogo/ruteo.json.
func PonerRuteo(vault, modelo, destino string) error {
	modelo, destino = strings.TrimSpace(modelo), strings.TrimSpace(destino)
	if modelo == "" || modelo == destino {
		return fmt.Errorf("una regla va de un modelo a otro")
	}
	ruta := filepath.Join(vault, ".cogo", "ruteo.json")
	m := map[string]string{}
	if b, err := os.ReadFile(ruta); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	if destino == "" {
		delete(m, modelo)
	} else {
		m[modelo] = destino
	}
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return atomico.Escribir(ruta, b, 0o600)
}
