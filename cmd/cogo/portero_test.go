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

// Para Docker: todo lo que agentgateway lee va a una carpeta compartida, con
// las rutas de esa carpeta y la dirección con la que llega a COGO.
func TestExportarElPortero(t *testing.T) {
	dir := t.TempDir()
	salida := t.TempDir() + "/portero"
	cat := portero.Abrir(dir)
	if err := cat.PonerServicio(portero.Servicio{Nombre: "github", Tipo: portero.TipoMCP, Direccion: "https://api.githubcopilot.com/mcp/"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COGO_PORTERO_SECRET", "")
	t.Setenv("COGO_PORTERO_ADDR", "0.0.0.0:9100")
	t.Setenv("COGO_PORTERO_HOST", "cogo:9100")
	if err := cmdPortero([]string{"config", "-vault", dir, "-salida", salida}); err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(salida + "/agentgateway.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(y), "host: cogo:9100") || !strings.Contains(string(y), salida+"/portero.secret") {
		t.Fatalf("la configuración usa la dirección y las rutas que ve agentgateway:\n%s", y)
	}
	secreto, _ := os.ReadFile(salida + "/portero.secret")
	original, _ := os.ReadFile(ArchivoSecretoDelPortero(dir))
	info, _ := os.Stat(salida + "/portero.secret")
	if string(secreto) != string(original) || info.Mode().Perm() != 0o600 {
		t.Fatal("el mismo secreto, solo para su dueño")
	}
}
