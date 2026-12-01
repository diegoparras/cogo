package fallo

import (
	"testing"
	"time"
)

func TestAnotarYLeer(t *testing.T) {
	s := Abrir(t.TempDir())
	if err := s.Anotar(Fallo{Disputa: "cx_1", A: "n1", B: "n2", Ganador: "quizás"}); err == nil {
		t.Fatal("un fallo inventado no se anota")
	}
	if err := s.Anotar(Fallo{Disputa: "cx_1", A: "n1", B: "n2", AutorA: "token:Claude", AutorB: "token:ChatGPT", Ganador: GanaA, Cuando: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if fs := s.Leer(); len(fs) != 1 || fs[0].Ganador != GanaA {
		t.Fatalf("se lee lo anotado: %+v", fs)
	}
}

func TestHistorial(t *testing.T) {
	var fs []Fallo
	add := func(id, ganador, tema string) {
		fs = append(fs, Fallo{Disputa: id, A: id + "a", B: id + "b", AutorA: "token:Claude", AutorB: "token:ChatGPT", Tema: tema, Ganador: ganador})
	}
	for i := 0; i < 6; i++ {
		add("d"+string(rune('0'+i)), GanaA, "decision")
	}
	add("e1", GanaB, "command")
	add("e2", Ninguna, "command")
	add("e3", Ambas, "command")
	// Una disputa fallada dos veces: cuenta la última.
	add("d0", GanaB, "decision")
	// Una IA contra sí misma: no cuenta.
	fs = append(fs, Fallo{Disputa: "s", A: "x", B: "y", AutorA: "token:Claude", AutorB: "token:Claude", Ganador: GanaA})

	h := Historial(fs)
	por := map[string]Credito{}
	for _, c := range h {
		por[c.Autor] = c
	}
	cl, gpt := por["token:Claude"], por["token:ChatGPT"]
	if cl.Total.Ganadas != 5 || cl.Total.Perdidas != 3 || cl.Total.Empates != 1 {
		t.Fatalf("Claude: 5 ganadas (6 menos la que cambió), 3 perdidas, 1 empate: %+v", cl.Total)
	}
	if gpt.Total.Ganadas != 2 || gpt.Total.Perdidas != 6 {
		t.Fatalf("ChatGPT: %+v", gpt.Total)
	}
	if cl.Total.Piso == nil || *cl.Total.Piso <= 0 || *cl.Total.Piso >= 5.0/8 {
		t.Fatalf("con 8 decididas hay piso, y es menor que la tasa observada: %+v", cl.Total)
	}
	if c := cl.PorTema["command"]; !c.PocosDatos || c.Piso != nil || c.Perdidas != 2 {
		t.Fatalf("en command hay pocos datos: no opina: %+v", c)
	}
}

func TestNombreDeAutor(t *testing.T) {
	for in, want := range map[string]string{"token:Claude Code": "Claude Code", "oauth:ChatGPT": "ChatGPT", "": "sin firma", "root": "root"} {
		if got := NombreDeAutor(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}
