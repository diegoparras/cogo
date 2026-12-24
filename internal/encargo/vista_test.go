package encargo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func encargoDePrueba() Encargo {
	t0 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	return Encargo{ID: 7, Titulo: "Fix", Pedido: "Do it", De: "token:ana", Para: "token:beto", Dueno: "token:beto",
		DuenoDesde: t0, Estado: EnCurso, Creado: t0, Novedad: t0,
		Hilo:     []Mensaje{{Autor: "token:ana", Texto: "hi", Cuando: t0}},
		Entrega:  &Entrega{Resultado: "done"},
		Historia: []Evento{{Tipo: "creado", Quien: "token:ana", Cuando: t0}}}
}

func TestAVistaListaSinTextos(t *testing.T) {
	v := AVista(encargoDePrueba(), false)
	b, _ := json.Marshal(v)
	s := string(b)
	for _, no := range []string{`"pedido"`, `"hilo"`, `"historia"`, `"entrega"`, `"enlace"`} {
		if strings.Contains(s, no) {
			t.Errorf("la fila de la lista no lleva %s: %s", no, s)
		}
	}
	if v.ID != 7 || v.Titulo != "Fix" || v.Estado != EnCurso || v.DuenoDesde == nil {
		t.Errorf("faltan los datos de la fila: %+v", v)
	}
}

func TestAVistaEntera(t *testing.T) {
	v := AVista(encargoDePrueba(), true)
	if v.Pedido != "Do it" || len(v.Hilo) != 1 || v.Hilo[0].Texto != "hi" || v.Entrega == nil || len(v.Historia) != 1 {
		t.Fatalf("la vista entera lleva pedido, hilo, entrega e historia: %+v", v)
	}
	v.Enlace = "/o/ab12/#encargos?id=7"
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), `"enlace":"/o/ab12/#encargos?id=7"`) {
		t.Errorf("el enlace viaja cuando está: %s", b)
	}
}
