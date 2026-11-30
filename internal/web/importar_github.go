package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/ghsource"
	"github.com/diegoparras/cogo/internal/importar"
	"github.com/diegoparras/cogo/internal/secretscan"
)

// Arranque en frío desde el visor: importar lo que un repo de GitHub ya tiene
// escrito —README, CLAUDE.md, AGENTS.md, docs/, ADRs— como notas amarillas,
// citadas con github:// para que COGO las pueda volver a chequear contra el
// repo. Es `cogo importar`, pero sin bajar el repo a disco: el asistente de
// bienvenida lo llama en su primer paso, para que nadie arranque con el vault
// vacío.
//
// Lee y no guarda el repo: lo que persiste son las notas y sus citas.

const (
	importarMaxArchivos = 80        // un repo enorme no traba el arranque; se avisa lo que quedó afuera
	importarMaxBytes    = 256 << 10 // un documento de más de 256 KB no es un documento
)

// handleImportarGitHub: POST {repo, ref, project, dry}.
func (s *Server) handleImportarGitHub(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Repo    string `json:"repo"`
		Ref     string `json:"ref"`
		Project string `json:"project"`
		Dry     bool   `json:"dry"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	owner, repo, ok := repoDe(in.Repo)
	if !ok {
		writeJSON(w, map[string]any{"ok": false, "error": "escribí el repo como owner/nombre o con su dirección de GitHub"})
		return
	}
	proyecto := strings.TrimSpace(in.Project)
	if proyecto == "" {
		proyecto = strings.ToLower(repo)
	}
	ref := strings.TrimSpace(in.Ref)

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	gh := ghsource.FromEnv()
	arbol, truncado, err := gh.FullTree(ctx, owner, repo, ref)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var rutas []string
	grandes := 0
	for _, e := range arbol {
		if e.Type != "file" || !importar.EsFuente(e.Path) {
			continue
		}
		if e.Size > importarMaxBytes {
			grandes++
			continue
		}
		rutas = append(rutas, e.Path)
	}
	sort.Strings(rutas)
	omitidos := 0
	if len(rutas) > importarMaxArchivos {
		omitidos = len(rutas) - importarMaxArchivos
		rutas = rutas[:importarMaxArchivos]
	}
	var archivos []importar.Archivo
	ilegibles := 0
	for _, p := range rutas {
		b, _, _, err := gh.FileContent(ctx, owner, repo, ref, p)
		if err != nil {
			ilegibles++
			continue
		}
		archivos = append(archivos, importar.Archivo{Rel: p, Contenido: b})
	}

	vault, okv := s.load(w)
	if !okv {
		return
	}
	notas, res := importar.NotasDe(archivos, importar.Opciones{
		Proyecto: proyecto, Hoy: s.today(),
		Existe: func(id string) bool { _, ya := vault[id]; return ya },
		Citar:  importar.CitaGitHub(owner, repo, ref),
	})
	// Ninguna nota con un secreto entra al vault: la misma regla que capture.
	var limpias []*core.Note
	for _, n := range notas {
		if _, bloqueada := secretscan.Nota(n); bloqueada {
			res.Saltadas["posible secreto"]++
			continue
		}
		limpias = append(limpias, n)
	}
	if ilegibles > 0 {
		res.Saltadas["ilegible"] += ilegibles
	}
	if grandes > 0 {
		res.Saltadas["demasiado grande"] += grandes
	}

	creadas := []string{}
	if !in.Dry {
		for _, n := range limpias {
			path := filepath.Join(s.dir, n.ID+".md")
			if _, err := os.Stat(path); err == nil {
				res.Saltadas["ya existía"]++
				continue
			}
			if err := core.WriteNoteFile(path, n); err != nil {
				writeJSON(w, map[string]any{"ok": false, "error": "no se pudo escribir " + n.ID + ": " + err.Error()})
				return
			}
			creadas = append(creadas, n.ID)
		}
	} else {
		for _, n := range limpias {
			creadas = append(creadas, n.ID)
		}
	}
	writeJSON(w, map[string]any{
		"ok": true, "dry": in.Dry, "project": proyecto,
		"archivos": res.Archivos, "secciones": res.Secciones,
		"creadas": creadas, "saltadas": res.Saltadas,
		"omitidos": omitidos, "arbol_truncado": truncado,
	})
}

// repoDe acepta "owner/nombre", "github.com/owner/nombre" o la dirección entera.
func repoDe(s string) (owner, repo string, ok bool) {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://", "http://", "github.com/", "www.github.com/"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
	owner, repo, ok = strings.Cut(s, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return "", "", false
	}
	return owner, repo, true
}
