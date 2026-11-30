package web

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diegoparras/cogo/internal/core"
)

// Un GitHub de mentira: el árbol del repo y el contenido de cada archivo.
func githubFalso(t *testing.T, archivos map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/acme/api/git/trees/"):
			var tree []map[string]any
			for p, c := range archivos {
				tree = append(tree, map[string]any{"path": p, "type": "blob", "size": len(c)})
			}
			json.NewEncoder(w).Encode(map[string]any{"tree": tree, "truncated": false})
		case strings.HasPrefix(r.URL.Path, "/repos/acme/api/contents/"):
			p := strings.TrimPrefix(r.URL.Path, "/repos/acme/api/contents/")
			c, ok := archivos[p]
			if !ok {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"type": "file", "encoding": "base64", "sha": "abc",
				"content": base64.StdEncoding.EncodeToString([]byte(c))})
		default:
			http.NotFound(w, r)
		}
	}))
}

// El primer paso del asistente: importar lo que un repo ya tiene escrito. Entra
// como notas amarillas citadas con github://; un secreto no entra; el código no
// se importa; una segunda vez no duplica nada.
func TestImportarUnRepoDeGitHub(t *testing.T) {
	gh := githubFalso(t, map[string]string{
		"README.md":           "# API\n\n## Se despliega con Docker Compose\nEl servicio se levanta con docker compose up en el servidor de producción.\n",
		"docs/secretos.md":    "# Ops\n\n## Credenciales de la base\nLa base usa DATABASE_PASSWORD=supersecreta123456 en producción, no la cambies.\n",
		"src/main.go":         "package main\n",
		"docs/adr/0001-db.md": "# ADR 1\n\n## Elegimos Postgres 16\nPostgres 16 por las réplicas lógicas y porque el equipo ya lo opera.\n",
	})
	defer gh.Close()
	t.Setenv("COGO_GITHUB_API", gh.URL)
	t.Setenv("COGO_GITHUB_TOKEN", "")
	s := testServer(t)

	var out map[string]any
	json.Unmarshal(call(s.handleImportarGitHub, "POST", "/api/importar/github", map[string]any{"repo": "https://github.com/acme/api", "project": "api"}).Body.Bytes(), &out)
	if out["ok"] != true {
		t.Fatalf("importar: %v", out)
	}
	creadas := out["creadas"].([]any)
	if len(creadas) != 2 {
		t.Fatalf("dos notas (README y ADR); el secreto y el código no: %v", out)
	}
	if out["saltadas"].(map[string]any)["posible secreto"] != float64(1) {
		t.Errorf("la sección con un secreto se salta: %v", out["saltadas"])
	}
	n, err := core.ReadNoteFile(filepath.Join(s.dir, creadas[0].(string)+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(n.Evidence[0].Ref, "github://acme/api/") || n.Project != "api" {
		t.Errorf("la nota cita al repo con github:// y es del proyecto: %+v", n.Evidence)
	}

	json.Unmarshal(call(s.handleImportarGitHub, "POST", "/api/importar/github", map[string]any{"repo": "acme/api", "project": "api"}).Body.Bytes(), &out)
	if len(out["creadas"].([]any)) != 0 {
		t.Errorf("importar dos veces no duplica: %v", out)
	}

	json.Unmarshal(call(s.handleImportarGitHub, "POST", "/api/importar/github", map[string]any{"repo": "nada"}).Body.Bytes(), &out)
	if out["ok"] != false {
		t.Errorf("un repo mal escrito se rechaza: %v", out)
	}
}
