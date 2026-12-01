package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diegoparras/cogo/internal/contra"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/decision"
	"github.com/diegoparras/cogo/internal/fallo"
)

// Dos IAs dicen lo contrario sobre el puerto de Redis.
func servidorConDisputa(t *testing.T) (*Server, *http.ServeMux, string) {
	t.Helper()
	s := testServer(t)
	nota := func(id, autor, claim string) {
		n := &core.Note{ID: id, Type: "architecture", Project: "fisherboy", Author: autor,
			LastVerified: core.MustDate("2026-06-20"), Body: "## Claim\n" + claim}
		if err := core.WriteNoteFile(filepath.Join(s.dir, id+".md"), n); err != nil {
			t.Fatal(err)
		}
	}
	nota("puerto-claude", "token:Claude Code", "Redis escucha en el 6379.")
	nota("puerto-gpt", "oauth:ChatGPT", "Redis escucha en el 6380.")
	s.contra.Merge([]contra.Found{{A: "puerto-claude", B: "puerto-gpt", Reason: "puertos distintos"}}, "2026-06-29", func(string) bool { return true })
	s.contradictions = s.contra.OpenNoteSet()
	mux := http.NewServeMux()
	s.Mount(mux)
	return s, mux, s.contra.List()[0].ID
}

func bandeja(t *testing.T, mux *http.ServeMux) map[string]json.RawMessage {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/bandeja", nil))
	if rec.Code != 200 {
		t.Fatalf("bandeja: %d %s", rec.Code, rec.Body)
	}
	var out map[string]json.RawMessage
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func postJSON(mux *http.ServeMux, ruta, cuerpo string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", ruta, strings.NewReader(cuerpo)))
	return rec
}

func TestLaBandejaMuestraLaDisputaYElFalloRetiraALaQuePierde(t *testing.T) {
	s, mux, id := servidorConDisputa(t)
	var ds []disputaVista
	json.Unmarshal(bandeja(t, mux)["disputas"], &ds)
	if len(ds) != 1 || !ds[0].EntreIAs || ds[0].A.Nombre == ds[0].B.Nombre || ds[0].A.Claim == "" {
		t.Fatalf("una disputa entre dos IAs, con lo que dice cada una: %+v", ds)
	}

	if rec := postJSON(mux, "/api/bandeja/fallo", `{"disputa":"`+id+`","ganador":"quizás"}`); rec.Code != 400 {
		t.Fatalf("un fallo inventado no pasa: %d", rec.Code)
	}
	ganador := fallo.GanaA
	if ds[0].A.ID != "puerto-claude" {
		ganador = fallo.GanaB
	}
	if rec := postJSON(mux, "/api/bandeja/fallo", `{"disputa":"`+id+`","ganador":"`+ganador+`"}`); rec.Code != 200 {
		t.Fatalf("fallo: %d %s", rec.Code, rec.Body)
	}
	vault, _ := s.cache.Load()
	if vault["puerto-gpt"].Status != core.StateRetracted || vault["puerto-claude"].Status != "" {
		t.Fatal("la que pierde se retira; la que gana queda")
	}
	if s.contra.Resumen().Abiertas != 0 || s.contradictions["puerto-claude"] {
		t.Fatal("la disputa se cierra y deja de pintar rojo")
	}
	out := bandeja(t, mux)
	var credito []fallo.Credito
	json.Unmarshal(out["credito"], &credito)
	if len(credito) != 2 || string(out["disputas"]) != "[]" {
		t.Fatalf("queda en el historial de las dos IAs: %s", out["credito"])
	}
	for _, c := range credito {
		if (c.Autor == "token:Claude Code") != (c.Total.Ganadas == 1) || !c.Total.PocosDatos {
			t.Fatalf("Claude ganó una, ChatGPT perdió una; con una sola, pocos datos: %+v", c)
		}
	}
	if rec := postJSON(mux, "/api/bandeja/fallo", `{"disputa":"`+id+`","ganador":"a"}`); rec.Code != 404 {
		t.Fatal("una disputa cerrada no se vuelve a fallar")
	}
}

func TestLasDosValen(t *testing.T) {
	s, mux, id := servidorConDisputa(t)
	if rec := postJSON(mux, "/api/bandeja/fallo", `{"disputa":"`+id+`","ganador":"ambas"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	vault, _ := s.cache.Load()
	if vault["puerto-gpt"].Status != "" || vault["puerto-claude"].Status != "" || s.contra.Resumen().Descartadas != 1 {
		t.Fatal("ninguna se retira y la contradicción queda descartada para siempre")
	}
}

func TestPermisoDesdeLaBandeja(t *testing.T) {
	s, mux, _ := servidorConDisputa(t)
	dec := decision.Abrir(s.dir)
	ahora := time.Now().UTC()
	_ = dec.Pedir(decision.Pedido{Recibo: "rc_1", Accion: "drop table users", Via: decision.ViaBandeja, Cuando: ahora})
	_ = dec.Pedir(decision.Pedido{Recibo: "rc_2", Accion: "rm -rf build", Via: decision.ViaHook, Cuando: ahora})
	var ps []permisoVista
	json.Unmarshal(bandeja(t, mux)["permisos"], &ps)
	if len(ps) != 1 || ps[0].Recibo != "rc_1" {
		t.Fatalf("solo los pedidos de la bandeja; los del hook se contestan en el harness: %+v", ps)
	}
	if rec := postJSON(mux, "/api/bandeja/permiso", `{"recibo":"rc_2","aprobar":true}`); rec.Code != 404 {
		t.Fatal("un pedido del hook no se aprueba desde acá")
	}
	if rec := postJSON(mux, "/api/bandeja/permiso", `{"recibo":"rc_1","aprobar":true}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if d := dec.Estados(time.Now().UTC())["rc_1"]; d.Estado != decision.Aprobada {
		t.Fatalf("aprobado: %+v", d)
	}
}
