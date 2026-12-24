package afuera

import (
	"os"
	"testing"
	"time"
)

func TestAfueraAnotarYSacar(t *testing.T) {
	dir := t.TempDir()
	if len(Emisores(dir)) != 0 {
		t.Fatal("sin archivo, vacío")
	}
	if err := Anotar(dir, "token:ana", true); err != nil {
		t.Fatal(err)
	}
	if err := Anotar(dir, "token:beto", true); err != nil {
		t.Fatal(err)
	}
	e := Emisores(dir)
	if !e["token:ana"] || !e["token:beto"] || len(e) != 2 {
		t.Fatalf("emisores: %v", e)
	}
	if err := Anotar(dir, "token:ana", false); err != nil {
		t.Fatal(err)
	}
	e = Emisores(dir)
	if e["token:ana"] || !e["token:beto"] {
		t.Fatalf("después de sacar: %v", e)
	}

	// Un archivo que no cambia no se reescribe.
	p := ruta(dir)
	viejo := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, viejo, viejo); err != nil {
		t.Fatal(err)
	}
	if err := Anotar(dir, "token:beto", true); err != nil { // ya estaba
		t.Fatal(err)
	}
	if err := Anotar(dir, "token:nadie", false); err != nil { // no estaba
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if !st.ModTime().Before(time.Now().Add(-30 * time.Minute)) {
		t.Error("el archivo se reescribió sin cambios")
	}
	// Sin restos de temporales.
	ents, _ := os.ReadDir(dir + "/.cogo")
	if len(ents) != 1 {
		t.Errorf("quedaron archivos de más: %v", ents)
	}
}

func TestAfueraArchivoRoto(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(dir+"/.cogo", 0o755)
	_ = os.WriteFile(ruta(dir), []byte("{no es json"), 0o644)
	if len(Emisores(dir)) != 0 {
		t.Fatal("un archivo roto es vacío")
	}
	if err := Anotar(dir, "token:x", true); err != nil || !Emisores(dir)["token:x"] {
		t.Fatalf("anotar sobre archivo roto: %v", err)
	}
}

// Si no se puede escribir la lista, el emisor igual queda anotado en el proceso: fallar cerrado.
func TestAnotarSinPoderEscribirQuedaEnMemoria(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/.cogo", []byte("no soy una carpeta"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Anotar(dir, "token:visita", true); err == nil {
		t.Fatal("la escritura tenía que fallar")
	}
	if !Emisores(dir)["token:visita"] {
		t.Fatal("el emisor de afuera tiene que seguir penalizado aunque no se pudo escribir")
	}
	if err := Anotar(dir, "token:visita", false); err == nil {
		t.Fatal("la escritura tenía que fallar")
	}
	if Emisores(dir)["token:visita"] {
		t.Fatal("dejó de ser de afuera: sale de la memoria")
	}
}
