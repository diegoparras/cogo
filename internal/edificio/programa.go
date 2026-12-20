package edificio

import "strings"

// ProgramaLegible traduce el texto crudo con que se presenta un cliente MCP (clientInfo.name o User-Agent) a un
// nombre para mostrar. Por contenido y sin mayúsculas; lo desconocido se muestra recortado a 40 letras.
func ProgramaLegible(crudo string) string {
	crudo = strings.TrimSpace(crudo)
	if crudo == "" {
		return "programa desconocido"
	}
	m := strings.ToLower(crudo)
	has := func(s string) bool { return strings.Contains(m, s) }
	switch {
	case has("claude-code") || has("claude code"):
		return "Claude Code"
	case has("claude") && has("desktop"):
		return "Claude Desktop"
	case has("codex"):
		return "Codex"
	case has("cursor"):
		return "Cursor"
	case has("secretaria"):
		return "SecretarIA"
	}
	if r := []rune(crudo); len(r) > 40 {
		return string(r[:40])
	}
	return crudo
}

// EsClienteDeCogo dice si el texto es de un cliente propio de COGO (el hook o el puente de Claude Desktop):
// sus pedidos no cuentan como el programa del agente.
func EsClienteDeCogo(crudo string) bool {
	m := strings.ToLower(crudo)
	return strings.Contains(m, "cogo-cli") || strings.Contains(m, "cogo-mcpb")
}
