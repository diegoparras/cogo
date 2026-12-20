package edificio

import (
	"strings"
	"testing"
)

func TestProgramaLegible(t *testing.T) {
	largo := strings.Repeat("z", 60)
	casos := []struct{ crudo, quiero string }{
		{"claude-code/2.1", "Claude Code"},
		{"Claude Code", "Claude Code"},
		{"Claude Desktop", "Claude Desktop"},
		{"claude-ai desktop", "Claude Desktop"},
		{"claude-code desktop", "Claude Code"},
		{"codex_cli_rs", "Codex"},
		{"Cursor", "Cursor"},
		{"SecretarIA-api", "SecretarIA"},
		{"", "programa desconocido"},
		{"   ", "programa desconocido"},
		{largo, strings.Repeat("z", 40)},
	}
	for _, c := range casos {
		if got := ProgramaLegible(c.crudo); got != c.quiero {
			t.Errorf("ProgramaLegible(%q) = %q, quería %q", c.crudo, got, c.quiero)
		}
	}
}

func TestEsClienteDeCogo(t *testing.T) {
	for crudo, quiero := range map[string]bool{
		"cogo-cli/0.3.0": true, "COGO-MCPB": true, "claude-code": false, "": false,
	} {
		if got := EsClienteDeCogo(crudo); got != quiero {
			t.Errorf("EsClienteDeCogo(%q) = %v", crudo, got)
		}
	}
}
