package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/ad"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/panel"
)

// A conta de leitura do AD (docs/contas-desativadas.md): o nome na tela, a senha só no arquivo.
const (
	adServiceUser     = "PATCHD_LDAP_SERVICE_USER"
	adServicePassword = "PATCHD_LDAP_SERVICE_PASSWORD" // #nosec G101 -- o nome da variável, não a senha
)

// adRefusedFor: recusada a conta de leitura, a mesma senha só é tentada de novo depois disso. Tentar a cada 5 minutos
// uma senha vencida bloquearia a conta no AD.
const adRefusedFor = time.Hour

type adAccounts func(ctx context.Context, user, password string, names []string, now time.Time) (map[string]panel.AccountState, error)

// accountChecker lê a configuração a cada conferência: mudar a conta na tela vale na próxima.
func accountChecker(look config.Lookup, accounts adAccounts, now func() time.Time) api.AccountChecker {
	var mu sync.Mutex
	var refused [sha256.Size]byte
	var until time.Time
	var last error
	return func(ctx context.Context, names []string) (map[string]panel.AccountState, error) {
		v, _ := look(adServiceUser)
		user := panel.NormalizeUsername(v)
		pw, err := config.OptionalSecret(look, adServicePassword)
		switch {
		case user == "":
			return nil, panel.ErrAccountsOff
		case err != nil:
			return nil, errors.New("não deu para ler o arquivo da senha da conta de leitura (deploy/secrets/ldap_service_password)")
		case pw == "":
			return nil, errors.New("falta a senha da conta de leitura em deploy/secrets/ldap_service_password (depois de gravar, reinicie o servidor)")
		}
		mu.Lock()
		defer mu.Unlock()
		key := sha256.Sum256([]byte(user + "\x00" + pw))
		if key == refused && now().Before(until) {
			return nil, last
		}
		out, err := accounts(ctx, user, pw, names, now())
		if errors.Is(err, panel.ErrBadCredentials) {
			refused, until = key, now().Add(adRefusedFor)
			last = fmt.Errorf("o AD recusou a conta de leitura (%s)", strings.TrimPrefix(err.Error(), panel.ErrBadCredentials.Error()+": "))
			return nil, last
		}
		refused = [sha256.Size]byte{}
		return out, err
	}
}

var _ adAccounts = (*ad.Directory)(nil).Accounts
