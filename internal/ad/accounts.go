package ad

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/ldap"
	"github.com/tasantiago/patchd/internal/panel"
)

// accountsTimeout: o prazo de uma conferência inteira (uma conexão, uma busca por conta).
const accountsTimeout = 30 * time.Second

// uacDisabled: ACCOUNTDISABLE, no userAccountControl.
const uacDisabled = 0x2

// Accounts diz como estão as contas names (sAMAccountName), lendo o AD com a conta de leitura user. É o único uso de uma
// conta que não é a da própria pessoa (docs/contas-desativadas.md). Erros: panel.ErrBadCredentials (a conta de leitura
// foi recusada) ou *UnavailableError; num erro não sai resultado pela metade.
func (d *Directory) Accounts(ctx context.Context, user, password string, names []string, now time.Time) (map[string]panel.AccountState, error) {
	if password == "" || !panel.ValidUsername(user) {
		return nil, fmt.Errorf("%w: conta de leitura fora do padrão ou sem senha", panel.ErrBadCredentials)
	}
	ctx, cancel := context.WithTimeout(ctx, accountsTimeout)
	defer cancel()
	c, err := ldap.DialTLS(ctx, d.addr, d.tls)
	if err != nil {
		return nil, &UnavailableError{Reason: describe(err)}
	}
	defer c.Close()
	if err := c.Bind(user+"@"+d.cfg.Domain, password); err != nil {
		if re, ok := errors.AsType[*ldap.ResultError](err); ok && re.Code == ldap.ResultInvalidCredentials {
			return nil, fmt.Errorf("%w: %s", panel.ErrBadCredentials, bindReason(re.Message))
		}
		return nil, &UnavailableError{Reason: "bind: " + describe(err)}
	}
	find := func(name string) (ldap.Entry, error) {
		return d.findEntry(c, d.cfg.baseDN(), ldap.And(ldap.Equal("objectClass", "user"), ldap.Equal("sAMAccountName", name)),
			"userAccountControl", "accountExpires")
	}
	out := make(map[string]panel.AccountState, len(names))
	missing := 0
	for _, n := range names {
		if !panel.ValidUsername(n) {
			out[n] = panel.AccountUnknown
			continue
		}
		e, err := find(n)
		switch {
		case errors.Is(err, errNotFound):
			out[n] = panel.AccountMissing
			missing++
		case err != nil:
			return nil, &UnavailableError{Reason: "busca das contas: " + err.Error()}
		default:
			out[n] = accountState(e, now)
		}
	}
	// Ninguém achado, nem a própria conta de leitura: a base de busca está errada, e não a equipe inteira apagada.
	if missing > 0 && missing == len(names) {
		if _, err := find(user); err != nil {
			return nil, &UnavailableError{Reason: "nenhuma conta achada na base de busca (confira PATCHD_LDAP_BASE_DN)"}
		}
	}
	return out, nil
}

func accountState(e ldap.Entry, now time.Time) panel.AccountState {
	// Sem permissão para ler o atributo, o AD não devolve erro: ele só não vem.
	uac, err := strconv.ParseInt(strings.TrimSpace(e.First("userAccountControl")), 10, 64)
	if err != nil {
		return panel.AccountUnknown
	}
	if uac&uacDisabled != 0 {
		return panel.AccountDisabled
	}
	// accountExpires: centenas de nanossegundos desde 1601; 0 e o maior int64 querem dizer "nunca".
	const never, epoch = 1<<63 - 1, 11644473600
	if v, err := strconv.ParseInt(strings.TrimSpace(e.First("accountExpires")), 10, 64); err == nil && v > 0 && v != never &&
		!now.Before(time.Unix(v/1e7-epoch, 0)) {
		return panel.AccountExpired
	}
	return panel.AccountActive
}
