package ad_test

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/ad"
	"github.com/tasantiago/patchd/internal/ldap/ldaptest"
	"github.com/tasantiago/patchd/internal/panel"
)

func TestSituacaoDasContas(t *testing.T) {
	const base = "DC=exemplo,DC=test"
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	filetime := func(d time.Duration) string { return fmt.Sprint((now.Add(d).Unix() + 11644473600) * 1e7) }
	u := func(nome string, x ldaptest.User) ldaptest.User { x.DN = "CN=" + nome + ",OU=TI," + base; return x }
	s := ldaptest.Start(t, ldaptest.Directory{Domain: "exemplo.test", Users: map[string]ldaptest.User{
		"svc.leitura": u("Leitura", ldaptest.User{Password: "senha-da-leitura"}),
		"ana":         u("Ana", ldaptest.User{}),
		"bruno":       u("Bruno", ldaptest.User{Disabled: true}),
		"carla":       u("Carla", ldaptest.User{Expires: filetime(-time.Hour)}),
		"davi":        u("Davi", ldaptest.User{Expires: filetime(time.Hour)}),
		"eva":         u("Eva", ldaptest.User{Expires: "9223372036854775807"}),
		"fabio":       u("Fabio", ldaptest.User{Disabled: true, HideState: true}),
		"gina":        u("Gina", ldaptest.User{Locked: true}),
	}})
	abre := func(baseDN string) *ad.Directory {
		d, err := ad.New(ad.Config{Host: s.Host(), Domain: "exemplo.test", BaseDN: baseDN, AdminGroup: "admins", RootCAs: s.CertPool(), Timeout: 3 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := abre("")
	quer := map[string]panel.AccountState{"ana": panel.AccountActive, "bruno": panel.AccountDisabled, "carla": panel.AccountExpired, "davi": panel.AccountActive,
		"eva": panel.AccountActive, "fabio": panel.AccountUnknown, "gina": panel.AccountActive, "ninguem": panel.AccountMissing, "a b*": panel.AccountUnknown}
	got, err := d.Accounts(t.Context(), "svc.leitura", "senha-da-leitura", []string{"ana", "bruno", "carla", "davi", "eva", "fabio", "gina", "ninguem", "a b*"}, now)
	if err != nil || !maps.Equal(got, quer) {
		t.Errorf("%v %v\nquero %v", got, err, quer)
	}
	// Uma conta só, apagada de verdade: a de leitura aparece, então a base está certa.
	if got, err := d.Accounts(t.Context(), "svc.leitura", "senha-da-leitura", []string{"ninguem"}, now); err != nil || got["ninguem"] != panel.AccountMissing {
		t.Errorf("apagada: %v %v", got, err)
	}
	// A base errada não vira "todo mundo foi apagado".
	var ue *ad.UnavailableError
	if got, err := abre("OU=Outra,"+base).Accounts(t.Context(), "svc.leitura", "senha-da-leitura", []string{"ana", "bruno"}, now); !errors.As(err, &ue) || got != nil ||
		!strings.Contains(err.Error(), "PATCHD_LDAP_BASE_DN") {
		t.Errorf("base errada: %v %v", got, err)
	}
	if _, err := d.Accounts(t.Context(), "svc.leitura", "errada", []string{"ana"}, now); !errors.Is(err, panel.ErrBadCredentials) || !strings.Contains(err.Error(), "senha inválida") {
		t.Errorf("senha errada: %v", err)
	}
	n := s.Binds.Load()
	if _, err := d.Accounts(t.Context(), "svc.leitura", "", []string{"ana"}, now); !errors.Is(err, panel.ErrBadCredentials) || s.Binds.Load() != n {
		t.Errorf("senha vazia chegou ao AD: %v", err)
	}
}
