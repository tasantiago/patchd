package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O instalador baixado de novo leva outro segredo, do mesmo token: a contagem, o prazo e a revogação são um só.
func testarTokenReaberto(t *testing.T, st interface {
	CreateEnrollmentToken(ctx context.Context, hash []byte, note string, expiresAt time.Time, maxUses int) (int64, error)
	CopyEnrollmentToken(ctx context.Context, id int64, hash []byte, by string) (bool, error)
	EnrollmentTokens(ctx context.Context) ([]identity.EnrollmentToken, error)
	RenewEnrollmentToken(ctx context.Context, id int64, expiresAt time.Time, more int) (bool, error)
	RevokeEnrollmentToken(ctx context.Context, id int64) (bool, error)
	Enroll(ctx context.Context, tokenHash []byte, nm identity.NewMachine) ([]protocol.IdentityLink, error)
}) {
	ctx, vence := t.Context(), time.Now().Add(time.Hour)
	segredo := func() []byte { _, h := identity.NewSecret(identity.EnrollmentPrefix); return h }
	primeiro, outro, alheio := segredo(), segredo(), segredo()
	id, err := st.CreateEnrollmentToken(ctx, primeiro, "GPO", vence, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateEnrollmentToken(ctx, alheio, "outro", vence, 1); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.CopyEnrollmentToken(ctx, id, outro, "ana"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := st.CopyEnrollmentToken(ctx, id+100, segredo(), "ana"); ok || err != nil {
		t.Fatal("token que não existe", ok, err)
	}
	n := 0
	entra := func(hash []byte) string {
		t.Helper()
		n++
		_, cred := identity.NewSecret(identity.CredentialPrefix)
		_, err := st.Enroll(ctx, hash, identity.NewMachine{ID: "tk-" + string(rune('a'+n)), CredentialHash: cred, AgentVersion: "v1"})
		var recusa *identity.RefusedError
		if errors.As(err, &recusa) {
			if recusa.TokenID != id {
				t.Errorf("a recusa é do token %d, quero %d", recusa.TokenID, id)
			}
			return recusa.Reason
		}
		if err != nil {
			t.Fatal(err)
		}
		return "entrou"
	}
	usos := func() (total, de int) {
		l, err := st.EnrollmentTokens(ctx)
		if err != nil || len(l) != 2 {
			t.Fatal(l, err)
		}
		for _, x := range l {
			if x.ID == id {
				total = x.Uses
			} else {
				de = x.Uses
			}
		}
		return total, de
	}
	if a, b := entra(outro), entra(primeiro); a != "entrou" || b != "entrou" {
		t.Fatal(a, b)
	}
	if u, x := usos(); u != 2 || x != 0 {
		t.Errorf("contam juntos, e só no token certo: %d %d", u, x)
	}
	if r := entra(outro); r != identity.RefusedUsedUp {
		t.Errorf("esgotado vale para os dois: %q", r)
	}
	if ok, err := st.RenewEnrollmentToken(ctx, id, vence, 1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if r := entra(outro); r != "entrou" {
		t.Errorf("a renovação vale para os dois: %q", r)
	}
	if _, err := st.RenewEnrollmentToken(ctx, id, vence, 0); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RevokeEnrollmentToken(ctx, id); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if a, b := entra(outro), entra(primeiro); a != identity.RefusedRevoked || b != identity.RefusedRevoked {
		t.Errorf("revogar derruba os dois: %q %q", a, b)
	}
	if ok, _ := st.CopyEnrollmentToken(ctx, id, segredo(), "ana"); ok {
		t.Error("o revogado não se abre de novo")
	}
}

func TestTokenReabertoMemoria(t *testing.T) { testarTokenReaberto(t, NewMemory()) }

func TestTokenReabertoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarTokenReaberto(t, NewPostgres(pool))
}
