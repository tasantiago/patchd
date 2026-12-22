package diag

import (
	"os/user"
	"strings"
	"testing"
	"time"
)

// Pergunta de verdade por uma conta local: a de quem roda o teste, que não está bloqueada nem desativada.
func TestContaDeVerdade(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	_, nome, ok := strings.Cut(u.Username, `\`)
	if !ok || strings.HasSuffix(nome, "$") || strings.EqualFold(nome, "system") {
		t.Skipf("%s não é uma conta de pessoa", u.Username)
	}
	x, err := netUser(nil, u.Username, nome, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", x)
	if x.Locked || x.Disabled || x.Expired || x.PasswordExpired || !x.Local {
		t.Errorf("%+v", x)
	}
	if x.PasswordExpiresAt != nil && (x.PasswordExpiresAt.Before(time.Now()) || x.PasswordExpiresAt.After(time.Now().AddDate(11, 0, 0))) {
		t.Errorf("a validade não faz sentido: %s", x.PasswordExpiresAt)
	}
	if _, err := netUser(nil, "x", "nao-existe-aqui", true, time.Now()); err == nil {
		t.Error("conta que não existe")
	}
	if _, err := domainController("dominio-que-nao-existe.invalid"); err == nil {
		t.Error("domínio que não existe")
	}
}
