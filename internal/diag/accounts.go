package diag

import (
	"context"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/protocol"
)

// As contas de quem está conectado (docs/diagnostico.md): bloqueada, desativada, com a senha vencida ou
// perto de vencer. Só pergunta; nada muda na conta.

// accountBlock pergunta por cada conta conectada. A que não deu para ler vira a falha do bloco, sem
// segurar as outras. ask devolve errNotHere quando este sistema não sabe dizer daquela conta.
func accountBlock(ask func(ctx context.Context, c *Collector, account string) (protocol.DiagAccount, error)) func(context.Context, *Collector) (func(*protocol.Diagnosis), error) {
	return func(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
		users, err := hoststate.LoggedUsers(ctx)
		if err != nil {
			return nil, err
		}
		names := make([]string, len(users))
		for i, u := range users {
			names[i] = u.Account
		}
		return askAccounts(ctx, c, names, ask)
	}
}

func askAccounts(ctx context.Context, c *Collector, names []string, ask func(context.Context, *Collector, string) (protocol.DiagAccount, error)) (func(*protocol.Diagnosis), error) {
	var list []protocol.DiagAccount
	var failed error
	seen := map[string]bool{}
	for _, n := range names {
		if k := strings.ToLower(n); n == "" || seen[k] || len(list) == protocol.MaxDiagAccounts {
			continue
		} else {
			seen[k] = true
		}
		x, err := ask(ctx, c, n)
		if err != nil {
			failed = err
			continue
		}
		list = append(list, x)
	}
	if len(list) == 0 {
		if failed == nil {
			failed = errNotHere // ninguém conectado
		}
		return nil, failed
	}
	return func(d *protocol.Diagnosis) { d.Accounts = list }, nil
}

// O que a rede de contas do Windows diz de uma conta (USER_INFO_3 e USER_MODALS_INFO_0).
const (
	ufDisabled     = 0x2
	ufLockout      = 0x10
	ufDontExpire   = 0x10000
	timeqForever   = 0xFFFFFFFF
	secondsPerYear = 366 * 24 * 3600
)

// netAccount traduz a resposta. age: há quantos segundos a senha foi trocada; maxAge: a validade dela;
// ends: quando a conta acaba, em segundos desde 1970.
func netAccount(account string, local bool, flags, expired, age, maxAge, ends uint32, now time.Time) protocol.DiagAccount {
	x := protocol.DiagAccount{Account: account, Local: local, Disabled: flags&ufDisabled != 0, Locked: flags&ufLockout != 0, PasswordExpired: expired != 0}
	if ends != 0 && ends != timeqForever {
		x.Expired = !now.Before(time.Unix(int64(ends), 0))
	}
	if flags&ufDontExpire == 0 && maxAge != 0 && maxAge != timeqForever && maxAge < 10*secondsPerYear && !x.PasswordExpired {
		at := now.Add(time.Duration(maxAge)*time.Second - time.Duration(age)*time.Second).UTC().Truncate(time.Minute)
		x.PasswordExpiresAt = &at
	}
	return x
}

// parsePasswdStatus lê a linha do "passwd -S": conta, estado (P, L ou NP), a data da última troca, o
// mínimo, o máximo, o aviso e a inatividade, em dias. A data vem em ISO ou em MM/DD/AAAA, conforme a versão.
func parsePasswdStatus(account, line string, now time.Time) (protocol.DiagAccount, bool) {
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != account || f[1] != "P" && f[1] != "PS" {
		return protocol.DiagAccount{}, false // L e NP: sem senha para vencer (entra por chave)
	}
	x := protocol.DiagAccount{Account: account, Local: true}
	changed, err := time.Parse(time.DateOnly, f[2])
	if err != nil {
		if changed, err = time.Parse("01/02/2006", f[2]); err != nil {
			return x, true
		}
	}
	var days int
	for _, r := range f[4] {
		if r < '0' || r > '9' || days > 99999 {
			return x, true
		}
		days = days*10 + int(r-'0')
	}
	if days < 99999 { // 99999: não vence
		at := changed.AddDate(0, 0, days).UTC()
		if x.PasswordExpired = !now.Before(at); !x.PasswordExpired {
			x.PasswordExpiresAt = &at
		}
	}
	return x, true
}
