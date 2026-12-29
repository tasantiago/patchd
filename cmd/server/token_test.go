package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/store"
)

// comandoToken roda o patchd-server token num schema próprio.
func comandoToken(t *testing.T) (roda func(args ...string) (int, string, string), url string) {
	t.Helper()
	url = bancoDoTerminal(t)
	look := func(k string) (string, bool) { return url, k == "PATCHD_DATABASE_URL" }
	return func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		rc := runToken(args, look, &out, &errs)
		return rc, out.String(), errs.String()
	}, url
}

// bancoDoTerminal é o endereço de um schema próprio e descartável do PATCHD_TEST_DATABASE_URL.
func bancoDoTerminal(t *testing.T) string {
	t.Helper()
	base := os.Getenv("PATCHD_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("PATCHD_TEST_DATABASE_URL não definido: teste com PostgreSQL pulado")
	}
	ctx := context.Background()
	admin, err := store.Connect(ctx, base, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r := make([]byte, 6)
	_, _ = rand.Read(r)
	schema := "teste_" + hex.EncodeToString(r)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); admin.Close() })
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "search_path=" + schema
}

// Criar, ver, renovar e revogar pelo terminal: o token renovado volta a registrar com o mesmo valor, e quem ficou de fora aparece na lista.
func TestTokenPeloTerminal(t *testing.T) {
	roda, url := comandoToken(t)
	certo := func(quer string, args ...string) string {
		t.Helper()
		rc, out, errs := roda(args...)
		if rc != exitOK || !strings.Contains(out+errs, quer) {
			t.Fatalf("%v: %d\n%s%s", args, rc, out, errs)
		}
		return out
	}
	errado := func(quer string, args ...string) {
		t.Helper()
		if rc, out, errs := roda(args...); rc == exitOK || !strings.Contains(errs, quer) {
			t.Errorf("%v: %d\n%s%s", args, rc, out, errs)
		}
	}
	comum := strings.TrimSpace(certo("token 1 criado", "create", "-uses", "2", "-ttl", "2h", "-note", "piloto"))
	if !strings.HasPrefix(comum, identity.EnrollmentPrefix) {
		t.Fatalf("na saída, só o token: %q", comum)
	}
	// O -relay e o -both dos scripts de antes não fazem diferença: o token é igual aos outros.
	certo("token 2 criado: limite de usos 1", "create", "-relay", "-ttl", "24h")
	certo("token 3 criado: limite de usos 30, validade sem vencimento", "create", "-both", "-uses", "30", "-ttl", "0")

	ctx := context.Background()
	pool, err := store.Connect(ctx, url, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	st := store.NewPostgres(pool)
	if _, err := pool.Exec(ctx, `UPDATE enrollment_tokens SET expires_at = now() - interval '1 hour' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "hw:1", TokenID: 1, Reason: identity.RefusedExpired, Hostname: "LAB-01", OSFamily: "windows", Address: "192.0.2.10", LastAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "hw:2", Reason: identity.RefusedUnknown, ViaRelay: true, LastAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	linhas := strings.Split(strings.TrimSpace(certo("LAB-01", "refused")), "\n")
	if len(linhas) != 3 || strings.Join(strings.Fields(linhas[1])[:5], " ") != "LAB-01 windows 192.0.2.10 1 expirado" || !strings.Contains(linhas[2], "pelo relé") {
		t.Errorf("os recusados:\n%s", strings.Join(linhas, "\n"))
	}
	if out := certo("expirado", "list"); strings.Contains(out, comum) {
		t.Error("a lista mostra o token")
	}

	for quer, args := range map[string][]string{
		"informe -id":                {"renew"},
		"-uses deve ficar":           {"renew", "-id", "1", "-uses", "-1"},
		"-ttl deve ser":              {"renew", "-id", "1", "-ttl", "721h"},
		"token 9 não existe":         {"renew", "-id", "9"},
		"flag provided but not":      {"renew", "-prazo", "1h"},
		"comando desconhecido \"x\"": {"x"},
	} {
		errado(quer, args...)
	}
	certo("token 1 renovado: mais 5 máquina(s)", "renew", "-id", "1", "-uses", "5", "-ttl", "48h")
	certo("token 2 renovado: mais ilimitado máquina(s), validade sem vencimento", "renew", "-id", "2", "-uses", "0", "-ttl", "0")
	_, cred := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, identity.Hash(comum), identity.NewMachine{ID: identity.NewMachineID(), CredentialHash: cred, Keys: identity.Keys{HardwareKey: "1"}}); err != nil {
		t.Fatalf("o mesmo valor, renovado: %v", err)
	}
	if out := certo("", "refused"); strings.Contains(out, "LAB-01") {
		t.Errorf("quem entrou sai da lista:\n%s", out)
	}
	certo("token 1 revogado", "revoke", "-id", "1")
	errado("não volta", "renew", "-id", "1")
}
