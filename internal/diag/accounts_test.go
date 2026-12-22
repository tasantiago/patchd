package diag

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestSituacaoDaContaNoWindows(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	const dia = 24 * 3600
	fim := uint32(agora.Unix())
	for nome, c := range map[string]struct {
		flags, venceu, idade, validade, acaba uint32
		quer                                  protocol.DiagAccount
		vence                                 int // dias até vencer; -1: não vence
	}{
		"em ordem":               {0x200, 0, 30 * dia, 90 * dia, timeqForever, protocol.DiagAccount{}, 60},
		"bloqueada":              {0x210, 0, 30 * dia, 90 * dia, timeqForever, protocol.DiagAccount{Locked: true}, 60},
		"desativada":             {0x202, 0, 0, timeqForever, timeqForever, protocol.DiagAccount{Disabled: true}, -1},
		"senha vencida":          {0x200, 1, 100 * dia, 90 * dia, timeqForever, protocol.DiagAccount{PasswordExpired: true}, -1},
		"senha que não vence":    {0x10200, 0, 900 * dia, 90 * dia, timeqForever, protocol.DiagAccount{}, -1},
		"domínio sem validade":   {0x200, 0, 900 * dia, timeqForever, timeqForever, protocol.DiagAccount{}, -1},
		"validade da conta":      {0x200, 0, 0, 90 * dia, fim - 1, protocol.DiagAccount{Expired: true}, 90},
		"a conta acaba amanhã":   {0x200, 0, 0, 90 * dia, fim + dia, protocol.DiagAccount{}, 90},
		"política própria (PSO)": {0x200, 0, 120 * dia, 90 * dia, timeqForever, protocol.DiagAccount{}, -1}, // o controlador diz que vale
		"zero é nunca, no Win":   {0x200, 0, 0, 0, 0, protocol.DiagAccount{}, -1},
	} {
		x := netAccount(`EXEMPLO\ana.souza`, false, c.flags, c.venceu, c.idade, c.validade, c.acaba, agora)
		if x.Locked != c.quer.Locked || x.Disabled != c.quer.Disabled || x.Expired != c.quer.Expired || x.PasswordExpired != c.quer.PasswordExpired || x.Local {
			t.Errorf("%s: %+v", nome, x)
		}
		switch {
		case c.vence < 0 && x.PasswordExpiresAt != nil:
			t.Errorf("%s: vence em %s", nome, x.PasswordExpiresAt)
		case c.vence >= 0 && (x.PasswordExpiresAt == nil || !x.PasswordExpiresAt.Equal(agora.AddDate(0, 0, c.vence))):
			t.Errorf("%s: %+v", nome, x.PasswordExpiresAt)
		}
	}
}

func TestSenhaDaContaNoLinux(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for linha, quer := range map[string]struct {
		ok, venceu bool
		em         string
	}{
		"ana P 2026-10-01 0 90 7 -1":         {true, false, "2026-12-30"},
		"ana P 10/01/2026 0 90 7 -1":         {true, false, "2026-12-30"},
		"ana P 2026-01-01 0 90 7 -1":         {true, true, ""},
		"ana PS 2026-01-01 0 99999 7 -1 (x)": {true, false, ""},
		"ana P 2026-01-01 0 -1 7 -1":         {true, false, ""},
		"ana P nunca 0 90 7 -1":              {true, false, ""},
		"ana L 2026-01-01 0 90 7 -1":         {false, false, ""}, // entra por chave
		"ana NP 2026-01-01 0 90 7 -1":        {false, false, ""},
		"bia P 2026-01-01 0 90 7 -1":         {false, false, ""},
		"passwd: unknown user ana":           {false, false, ""},
		"":                                   {false, false, ""},
	} {
		x, ok := parsePasswdStatus("ana", linha, agora)
		em := ""
		if x.PasswordExpiresAt != nil {
			em = x.PasswordExpiresAt.Format(time.DateOnly)
		}
		if ok != quer.ok || x.PasswordExpired != quer.venceu || em != quer.em || x.Disabled || x.Locked {
			t.Errorf("%q: %v %+v %s", linha, ok, x, em)
		}
	}
}

func TestPergunaPorCadaConta(t *testing.T) {
	var ordem []string
	pergunta := func(_ context.Context, _ *Collector, n string) (protocol.DiagAccount, error) {
		ordem = append(ordem, n)
		switch n {
		case "falha":
			return protocol.DiagAccount{}, errors.New("sem rede")
		case "nuvem":
			return protocol.DiagAccount{}, errNotHere
		}
		return protocol.DiagAccount{Account: n}, nil
	}
	var d protocol.Diagnosis
	set, err := askAccounts(t.Context(), nil, []string{"ana", "ANA", "", "falha", "bia"}, pergunta)
	if err != nil {
		t.Fatal(err)
	}
	if set(&d); len(d.Accounts) != 2 || len(ordem) != 3 {
		t.Errorf("%+v %v", d.Accounts, ordem)
	}
	if _, err := askAccounts(t.Context(), nil, []string{"falha"}, pergunta); err == nil || errors.Is(err, errNotHere) {
		t.Errorf("a falha aparece: %v", err)
	}
	for _, l := range [][]string{nil, {"nuvem"}} {
		if _, err := askAccounts(t.Context(), nil, l, pergunta); !errors.Is(err, errNotHere) {
			t.Errorf("%v: %v", l, err)
		}
	}
}
