package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/agentsmd"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// El reglamento llega con la conexión: el servidor declara la extensión de
// skills, la lista, la entrega por URI y sirve el SKILL.md como recurso, con
// un digest que cambia si cambia el texto. Y las instrucciones lo resumen para
// los clientes que no hablan la extensión.
func TestLaSkillViajaPorMCP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientT, serverT := mcp.NewInMemoryTransports()
	go func() { _ = newMCPServerCon(t.TempDir(), opcionesMCP{Perfil: PerfilSimple}).Run(ctx, serverT) }()
	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	if err := mcp.AddSendingCustomMethod[*skillsListParams, *skillsListResult](cli, "skills/list"); err != nil {
		t.Fatal(err)
	}
	if err := mcp.AddSendingCustomMethod[*skillsGetParams, *skillsGetResult](cli, "skills/get"); err != nil {
		t.Fatal(err)
	}
	cs, err := cli.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	ini := cs.InitializeResult()
	if _, ok := ini.Capabilities.Extensions[extSkills]; !ok {
		t.Fatalf("el servidor tiene que declarar %s: %+v", extSkills, ini.Capabilities.Extensions)
	}
	if !strings.Contains(ini.Instructions, "authorize") || !strings.Contains(ini.Instructions, "pack") {
		t.Errorf("las instrucciones resumen el protocolo: %q", ini.Instructions)
	}

	lista, err := mcp.CallCustomMethod[*skillsListParams, *skillsListResult](ctx, cs, "skills/list", &skillsListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(lista.Skills) != 1 || lista.Skills[0].Frontmatter["name"] != "cogo" || lista.ResultType != "complete" {
		t.Fatalf("skills/list: %+v", lista)
	}
	if d := lista.Skills[0].Resources[0].Digest; !strings.HasPrefix(d, "sha256:") || len(d) != 71 {
		t.Errorf("cada archivo lleva su digest: %q", d)
	}

	una, err := mcp.CallCustomMethod[*skillsGetParams, *skillsGetResult](ctx, cs, "skills/get", &skillsGetParams{URI: skillCogoURI})
	if err != nil || una.Skill.URI != skillCogoURI {
		t.Fatalf("skills/get: %v %+v", err, una)
	}
	if _, err := mcp.CallCustomMethod[*skillsGetParams, *skillsGetResult](ctx, cs, "skills/get", &skillsGetParams{URI: "skill://otra"}); err == nil {
		t.Error("una skill desconocida se rechaza")
	}

	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: skillCogoFile})
	if err != nil {
		t.Fatal(err)
	}
	if len(rr.Contents) != 1 || rr.Contents[0].Text != agentsmd.Skill() {
		t.Error("resources/read devuelve el mismo SKILL.md que el plugin")
	}
}

// Por HTTP sin estado (el COGO alojado) la skill también se lista.
func TestLaSkillViajaPorHTTP(t *testing.T) {
	ts := httptest.NewServer(handlerMCP(newMCPServer(t.TempDir())))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	_ = mcp.AddSendingCustomMethod[*skillsListParams, *skillsListResult](cli, "skills/list")
	cs, err := cli.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	lista, err := mcp.CallCustomMethod[*skillsListParams, *skillsListResult](ctx, cs, "skills/list", &skillsListParams{})
	if err != nil || len(lista.Skills) != 1 {
		t.Fatalf("skills/list por HTTP: %v %+v", err, lista)
	}
}
