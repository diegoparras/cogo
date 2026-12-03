package gateway

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// El almacén de lo medido: una línea JSON por pedido, un archivo por mes, al
// lado del vault (.cogo/gateway/2026-11.jsonl). Solo números: ni el pedido ni
// la respuesta se guardan.

// Almacen guarda y resume los registros.
type Almacen struct {
	dir string
	mu  sync.Mutex
}

// AbrirAlmacen usa .cogo/gateway dentro del vault.
func AbrirAlmacen(vault string) *Almacen {
	return &Almacen{dir: filepath.Join(vault, ".cogo", "gateway")}
}

// Anotar agrega un registro. Un error al escribir no frena al pedido: medir no
// puede romper el trabajo.
func (a *Almacen) Anotar(r Registro) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(a.dir, r.Hora.UTC().Format("2006-01")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(r)
	_, _ = f.Write(append(b, '\n'))
}

// Leer devuelve los registros desde una hora (lee los meses que hagan falta).
func (a *Almacen) Leer(desde time.Time) []Registro {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []Registro
	for m := time.Date(desde.Year(), desde.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(time.Now().UTC()); m = m.AddDate(0, 1, 0) {
		f, err := os.Open(filepath.Join(a.dir, m.Format("2006-01")+".jsonl"))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var r Registro
			if json.Unmarshal(sc.Bytes(), &r) == nil && !r.Hora.Before(desde) {
				out = append(out, r)
			}
		}
		f.Close()
	}
	return out
}

// Precio es lo que cuesta un modelo, en dólares por millón de tokens.
type Precio struct {
	Entrada        float64 `json:"entrada"`
	Salida         float64 `json:"salida"`
	CacheLectura   float64 `json:"cache_lectura"`
	CacheEscritura float64 `json:"cache_escritura"`
	// De dónde salió. Vacío: lo cargó la persona a mano. "tokedex": del
	// catálogo de Artificial Analysis, con su documentación y su fecha.
	Fuente        string `json:"fuente,omitempty"`
	Documentacion string `json:"documentacion,omitempty"`
	Revisado      string `json:"revisado,omitempty"`
}

// LeerPrecios lee .cogo/precios.json: {"prefijo-del-modelo": {...}}. COGO no
// trae precios de fábrica: cambian, y un precio inventado es un ahorro
// inventado.
func LeerPrecios(vault string) map[string]Precio {
	b, err := os.ReadFile(filepath.Join(vault, ".cogo", "precios.json"))
	if err != nil {
		return nil
	}
	var p map[string]Precio
	if json.Unmarshal(b, &p) != nil {
		return nil
	}
	return p
}

// precioDe busca el prefijo más largo que corresponda al modelo.
func precioDe(precios map[string]Precio, modelo string) (Precio, bool) {
	mejor, largo := Precio{}, -1
	for pre, p := range precios {
		if strings.HasPrefix(modelo, pre) && len(pre) > largo {
			mejor, largo = p, len(pre)
		}
	}
	return mejor, largo >= 0
}

// Total es la suma de un grupo de pedidos.
type Total struct {
	Pedidos        int     `json:"pedidos"`
	Errores        int     `json:"errores"`
	Entrada        int64   `json:"entrada"`
	Salida         int64   `json:"salida"`
	CacheLectura   int64   `json:"cache_lectura"`
	CacheEscritura int64   `json:"cache_escritura"`
	CostoUSD       float64 `json:"costo_usd"`
}

func (t *Total) sumar(r Registro, p Precio, conPrecio bool) {
	t.Pedidos++
	if r.Status >= 400 {
		t.Errores++
	}
	t.Entrada += r.Entrada
	t.Salida += r.Salida
	t.CacheLectura += r.CacheLectura
	t.CacheEscritura += r.CacheEscritura
	if conPrecio {
		t.CostoUSD += (float64(r.Entrada)*p.Entrada + float64(r.Salida)*p.Salida +
			float64(r.CacheLectura)*p.CacheLectura + float64(r.CacheEscritura)*p.CacheEscritura) / 1e6
	}
}

// Resumen es lo que muestra el visor.
type Resumen struct {
	Desde     time.Time        `json:"desde"`
	Total     Total            `json:"total"`
	PorModelo map[string]Total `json:"por_modelo"`
	PorQuien  map[string]Total `json:"por_quien"`
	SinPrecio []string         `json:"sin_precio"` // modelos usados que no tienen precio cargado
	Mejoras   []Comparacion    `json:"mejoras"`    // Fase 3: base contra variante, por mejora
}

// Resumir suma los registros desde una hora, con los precios que haya.
func Resumir(regs []Registro, precios map[string]Precio, desde time.Time) Resumen {
	res := Resumen{Desde: desde, PorModelo: map[string]Total{}, PorQuien: map[string]Total{}}
	sinPrecio := map[string]bool{}
	for _, r := range regs {
		p, ok := precioDe(precios, r.Modelo)
		if !ok && r.Modelo != "" {
			sinPrecio[r.Modelo] = true
		}
		res.Total.sumar(r, p, ok)
		m := res.PorModelo[r.Modelo]
		m.sumar(r, p, ok)
		res.PorModelo[r.Modelo] = m
		q := res.PorQuien[r.Quien]
		q.sumar(r, p, ok)
		res.PorQuien[r.Quien] = q
	}
	for m := range sinPrecio {
		res.SinPrecio = append(res.SinPrecio, m)
	}
	sort.Strings(res.SinPrecio)
	res.Mejoras = Comparar(regs, precios)
	return res
}
