package main

import (
	"reflect"
	"testing"
)

func TestModoDeArranque(t *testing.T) {
	casos := []struct {
		nombre string
		args   []string
		modo   string
		quiere []string
		falla  bool
	}{
		{"sin modo deja serve", []string{"serve", "-http", ":8080"}, "", []string{"serve", "-http", ":8080"}, false},
		{"modo serve deja serve", []string{"serve", "-http", ":8080"}, "serve", []string{"serve", "-http", ":8080"}, false},
		{"modo edificio cambia serve por edificio", []string{"serve", "-http", ":8080"}, "edificio", []string{"edificio", "-http", ":8080"}, false},
		{"modo edificio con espacios y mayúsculas", []string{"serve", "-http", ":8080"}, " Edificio ", []string{"edificio", "-http", ":8080"}, false},
		{"modo edificio no toca otros comandos", []string{"health"}, "edificio", []string{"health"}, false},
		{"modo desconocido falla", []string{"serve", "-http", ":8080"}, "edifisio", nil, true},
		{"sin comando no toca nada", []string{}, "edificio", []string{}, false},
		{"modo edificio no toca una oficina", []string{"serve", "--detras-de-porteria", "--http", "127.0.0.1:0"}, "edificio",
			[]string{"serve", "--detras-de-porteria", "--http", "127.0.0.1:0"}, false},
		{"modo edificio no toca una oficina con un guion", []string{"serve", "-detras-de-porteria"}, "edificio",
			[]string{"serve", "-detras-de-porteria"}, false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			got, err := modoDeArranque(c.args, c.modo)
			if c.falla {
				if err == nil {
					t.Fatalf("esperaba un error y no hubo")
				}
				return
			}
			if err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if !reflect.DeepEqual(got, c.quiere) {
				t.Fatalf("quería %v, salió %v", c.quiere, got)
			}
		})
	}
}
