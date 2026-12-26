package identity

import (
	"errors"
	"testing"
	"time"
)

// A recusa diz o token e o motivo, e continua sendo a que quem chama já reconhecia.
func TestRecusaDoToken(t *testing.T) {
	agora := time.Now()
	ontem := agora.Add(-time.Hour)
	for nome, c := range map[string]struct {
		tok   EnrollmentToken
		texto string
		why   string
	}{
		"vale":                  {EnrollmentToken{ID: 1, ExpiresAt: agora.Add(time.Hour), MaxUses: 1}, "", ""},
		"sem limite nem prazo":  {EnrollmentToken{ID: 1, Uses: 900}, "", ""},
		"venceu":                {EnrollmentToken{ID: 3, ExpiresAt: ontem, MaxUses: 1}, "enrollment recusado: token 3 expirado", RefusedExpired},
		"acabou":                {EnrollmentToken{ID: 4, ExpiresAt: agora.Add(time.Hour), MaxUses: 2, Uses: 2}, "enrollment recusado: token 4 esgotado", RefusedUsedUp},
		"revogado vem primeiro": {EnrollmentToken{ID: 5, ExpiresAt: ontem, RevokedAt: &ontem}, "enrollment recusado: token 5 revogado", RefusedRevoked},
	} {
		err := c.tok.Refuses(agora)
		if c.texto == "" {
			if err != nil {
				t.Errorf("%s: %v", nome, err)
			}
			continue
		}
		var r *RefusedError
		if err == nil || err.Error() != c.texto || !errors.Is(err, ErrEnrollmentRejected) || !errors.As(err, &r) || r.TokenID != c.tok.ID || r.Reason != c.why {
			t.Errorf("%s: %v (%+v)", nome, err, r)
		}
		if c.tok.Renewable() != (c.why != RefusedRevoked) {
			t.Errorf("%s: só o revogado não ganha prazo novo", nome)
		}
	}
	if (EnrollmentToken{Order: 7}).Renewable() {
		t.Error("o token de uma ficha de provisionamento vale com a autorização dela: não se renova por fora")
	}
	if err := UnknownToken(); err.Error() != "enrollment recusado: token desconhecido" || !errors.Is(err, ErrEnrollmentRejected) {
		t.Error(err)
	}
}

func TestChaveDoComputadorSemID(t *testing.T) {
	for _, c := range []struct {
		k    Keys
		quer string
	}{
		{Keys{HardwareKey: "a", InstallID: "b", Serial: "c"}, "hw:a"}, {Keys{InstallID: "b"}, "so:b"}, {Keys{Serial: "c"}, ""},
	} {
		if got := c.k.Computer(); got != c.quer {
			t.Errorf("%+v: %q", c.k, got)
		}
	}
}
