package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/auth"
	"github.com/diegoparras/cogo/internal/decision"
	"github.com/diegoparras/cogo/internal/portero"
)

// Una escritura con una herramienta, sin nada que la respalde: COGO frena y la
// deja en la bandeja. Aprobada ahí, la MISMA llamada pasa una sola vez.
func TestHerramientaPorLaBandeja(t *testing.T) {
	soltarRegistro()
	dir := t.TempDir()
	d := nuevasDeps(dir)
	autorizar := autorizarHerramienta(d)
	texto := `call github.create_issue with {"title":"bug"}`

	r := autorizar(context.Background(), "token:Claude Code", texto, "reversible")
	if r.Pasa || !strings.Contains(r.Motivo, "COGO inbox") || r.Recibo == "" {
		t.Fatalf("sin respaldo, frena y queda en la bandeja: %+v", r)
	}
	dec := decision.Abrir(dir)
	recibo, ok := dec.PendienteEnBandeja(texto, time.Now().UTC())
	if !ok || recibo != r.Recibo {
		t.Fatalf("el pedido espera con ese recibo: %v %s", ok, recibo)
	}
	if err := dec.Resolver(recibo, decision.Aprobada, "user:diego", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if r := autorizar(context.Background(), "token:Claude Code", `call github.create_issue with {"title":"otro"}`, "reversible"); r.Pasa {
		t.Fatal("la aprobación no sirve para otra llamada")
	}
	if r := autorizar(context.Background(), "token:Claude Code", texto, "reversible"); !r.Pasa {
		t.Fatalf("la misma llamada, aprobada, pasa: %+v", r)
	}
	if r := autorizar(context.Background(), "token:Claude Code", texto, "reversible"); r.Pasa {
		t.Fatal("y pasa una sola vez")
	}
}

// El portero no arranca sin auth en COGO, y guarda su secreto con permisos de
// dueño.
func TestElPorteroExigeAuthYSecreto(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COGO_PORTERO_ADDR", "127.0.0.1:0")
	t.Setenv("COGO_PORTERO_SECRET", "")
	t.Setenv("COGO_MCP_TOKEN", "")
	t.Setenv("AUTH_MODE", "")
	sinAuth, _ := auth.FromEnv(context.Background())
	if _, err := configurarPortero(nuevasDeps(dir), sinAuth, portero.Abrir(dir)); err == nil {
		t.Fatal("sin auth, el portero no arranca")
	}
	t.Setenv("COGO_MCP_TOKEN", "raiz-de-prueba")
	conAuth, _ := auth.FromEnv(context.Background())
	parar, err := configurarPortero(nuevasDeps(dir), conAuth, portero.Abrir(dir))
	if err != nil || parar == nil {
		t.Fatalf("con auth, arranca: %v", err)
	}
	parar()
	info, err := os.Stat(ArchivoSecretoDelPortero(dir))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("el secreto queda en un archivo solo del dueño: %v %v", err, info)
	}
	t.Setenv("COGO_PORTERO_SECRET", "corto")
	if _, err := configurarPortero(nuevasDeps(dir), conAuth, portero.Abrir(dir)); err == nil {
		t.Fatal("un secreto corto no sirve")
	}
}
