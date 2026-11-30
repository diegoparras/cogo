package tokens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateVerifyRevoke(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)

	secret, tok, err := s.Create("Claude Code", "", false, "2026-07-04")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "cogo_") {
		t.Errorf("secret should be prefixed: %q", secret)
	}
	if tok.Hash != "" {
		t.Error("Create must not return the hash to the caller")
	}

	// The plaintext verifies; a wrong one doesn't.
	if got, ok := s.Verify(secret, "2026-07-04"); !ok || got.Label != "Claude Code" {
		t.Errorf("valid secret should verify, got %+v ok=%v", got, ok)
	}
	if _, ok := s.Verify("cogo_wrong", "2026-07-04"); ok {
		t.Error("wrong secret must not verify")
	}

	// List never leaks the hash.
	for _, l := range s.List() {
		if l.Hash != "" {
			t.Error("List() leaked a hash")
		}
	}

	// It persists hashed (never plaintext) and reloads.
	raw, _ := os.ReadFile(filepath.Join(dir, ".cogo", "tokens.json"))
	if strings.Contains(string(raw), secret) {
		t.Error("plaintext secret must NOT be on disk")
	}
	if _, ok := Open(dir).Verify(secret, "2026-07-04"); !ok {
		t.Error("token should survive a reload")
	}

	// Revoke kills it.
	if !s.Revoke(tok.ID) {
		t.Error("revoke should succeed")
	}
	if _, ok := s.Verify(secret, "2026-07-04"); ok {
		t.Error("revoked token must not verify")
	}
}

func TestExpiryAndReadOnly(t *testing.T) {
	s := Open(t.TempDir())

	sec, _, _ := s.Create("temporal", "2026-08-01", true, "2026-07-04")
	// Before expiry: verifies, and carries the read-only flag.
	got, ok := s.Verify(sec, "2026-07-15")
	if !ok || !got.ReadOnly {
		t.Errorf("pre-expiry read-only token should verify with ReadOnly=true, got %+v ok=%v", got, ok)
	}
	// After expiry: rejected.
	if _, ok := s.Verify(sec, "2026-08-02"); ok {
		t.Error("expired token must not verify")
	}
}

func TestElTokenGuardaSuPerfil(t *testing.T) {
	s := Open(t.TempDir())
	sec, tok, err := s.CreateConPerfil("ChatGPT", "", false, "simple", "2026-11-30")
	if err != nil || tok.Profile != "simple" {
		t.Fatalf("perfil al crear: %v %q", err, tok.Profile)
	}
	if got, ok := s.Verify(sec, "2026-11-30"); !ok || got.Profile != "simple" {
		t.Fatalf("Verify devuelve el perfil: %v %q", ok, got.Profile)
	}
	if l := s.List(); len(l) != 1 || l[0].Profile != "simple" {
		t.Fatalf("List muestra el perfil: %+v", l)
	}
}

// Un permiso del login estándar: la llave de acceso vence en una hora; la de
// renovación rota, así que usarla dos veces falla; y solo la renueva el mismo
// cliente para la misma audiencia.
func TestPermisoOAuthVenceYRota(t *testing.T) {
	s := Open(t.TempDir())
	ahora := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return ahora })
	const cliente, aud = "https://chatgpt.example/client.json", "https://cogo.example/mcp"
	p, err := s.OtorgarOAuth("ChatGPT", cliente, aud, "simple", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Verify(p.Acceso, "2026-11-30"); !ok || got.Profile != "simple" || got.Kind != KindOAuth {
		t.Fatalf("la llave de acceso sirve y trae su perfil: %v %+v", ok, got)
	}
	if l := s.List(); l[0].RefreshHash != "" || l[0].Hash != "" {
		t.Fatal("List nunca muestra hashes")
	}

	ahora = ahora.Add(VidaAcceso + time.Second)
	if _, ok := s.Verify(p.Acceso, "2026-11-30"); ok {
		t.Fatal("vencida la hora, la llave de acceso no sirve")
	}
	if _, err := s.Renovar(p.Renovacion, "https://otro.example/c.json", aud); err == nil {
		t.Fatal("otro cliente no puede renovar")
	}
	if _, err := s.Renovar(p.Renovacion, cliente, "https://otro.example/mcp"); err == nil {
		t.Fatal("otra audiencia no puede renovar")
	}
	n, err := s.Renovar(p.Renovacion, cliente, aud)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Verify(n.Acceso, "2026-11-30"); !ok {
		t.Fatal("la llave nueva sirve")
	}
	if _, err := s.Renovar(p.Renovacion, cliente, aud); err == nil {
		t.Fatal("la llave de renovación vieja no sirve dos veces")
	}
	if !s.Revoke(n.Token.ID) {
		t.Fatal("el permiso se revoca como cualquier token")
	}
	if _, ok := s.Verify(n.Acceso, "2026-11-30"); ok {
		t.Fatal("revocado, no sirve")
	}
}
