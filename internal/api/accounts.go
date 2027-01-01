package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
)

// A conta desativada no AD (docs/contas-desativadas.md): enquanto ela está assim, o robô do Telegram não a atende e as sessões
// dela no painel acabam. Nada é apagado: o vínculo e o autenticador ficam, e a conta reativada volta sozinha.

// accountsEvery: de quanto em quanto tempo o servidor pergunta ao AD.
const accountsEvery = 5 * time.Minute

// AccountChecker diz como estão as contas no AD (internal/ad). panel.ErrAccountsOff: não está configurado.
type AccountChecker func(ctx context.Context, names []string) (map[string]panel.AccountState, error)

// WithAccountCheck liga a conferência das contas.
func WithAccountCheck(f AccountChecker) Option {
	return func(a *api) { a.accounts.check = f }
}

type accountsState struct {
	check AccountChecker
	run   sync.Mutex // uma conferência por vez
	mu    sync.Mutex
	last  accountsResult
}

// accountsResult: a última conferência deste servidor.
type accountsResult struct {
	At, OKAt time.Time
	Off      bool
	Err      string
	Checked  int
	Hidden   []string // achadas, sem permissão para ler a situação
	Missing  []string // nunca achadas: não bloqueia, pode ser só a base de busca
}

func (a *api) accountsLoop(ctx context.Context) {
	if a.accounts.check == nil {
		return
	}
	t := time.NewTicker(accountsEvery)
	defer t.Stop()
	for {
		a.accountsPass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// accountsPass confere quem tem vínculo com o Telegram ou sessão aberta. Com o AD fora do ar, fica tudo como estava.
func (a *api) accountsPass(ctx context.Context) accountsResult {
	a.accounts.run.Lock()
	defer a.accounts.run.Unlock()
	a.accounts.mu.Lock()
	prev := a.accounts.last
	a.accounts.mu.Unlock()

	res := accountsResult{OKAt: prev.OKAt}
	err := a.accountsCheck(ctx, &res)
	res.At = a.now()
	switch {
	case ctx.Err() != nil:
		return prev // o servidor está saindo
	case errors.Is(err, panel.ErrAccountsOff):
		res = accountsResult{At: res.At, Off: true}
	case err != nil:
		res.Err = err.Error()
		if res.Err != prev.Err {
			a.logger.Warn("contas do AD: não deu para conferir quem foi desativado; fica como estava", "error", err)
		}
	default:
		res.OKAt = res.At
		if prev.OKAt.IsZero() || prev.Err != "" {
			a.logger.Info("contas do AD conferidas", "contas", res.Checked, "sem_permissao_de_leitura", len(res.Hidden), "nao_achadas", len(res.Missing))
		}
	}
	a.accounts.mu.Lock()
	a.accounts.last = res
	a.accounts.mu.Unlock()
	return res
}

type accountKey struct{ source, name string }

func (a *api) accountsCheck(ctx context.Context, res *accountsResult) error {
	links, err := a.store.TelegramLinks(ctx)
	if err != nil {
		return fmt.Errorf("ler os vínculos: %w", err)
	}
	sessions, err := a.store.PanelSessions(ctx)
	if err != nil {
		return fmt.Errorf("ler as sessões: %w", err)
	}
	fromAD := func(source string) bool { return source == panel.SourceAD || source == panel.SourceOIDC }
	open := map[accountKey]bool{}
	var names []string
	for _, l := range links {
		if fromAD(l.Source) {
			names = append(names, strings.ToLower(l.Username))
		}
	}
	for _, s := range sessions {
		if fromAD(s.Source) {
			open[accountKey{s.Source, s.Username}] = true
			names = append(names, strings.ToLower(s.Username))
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	states, err := a.accounts.check(ctx, names) // mesmo sem ninguém: confere a conta de leitura
	if err != nil {
		return err
	}
	res.Checked = len(names)
	end := map[accountKey]string{}
	for k := range open {
		if st := states[strings.ToLower(k.name)]; st == panel.AccountDisabled || st == panel.AccountExpired {
			end[k] = string(st)
		}
	}
	linked := map[string]bool{}
	for _, l := range links {
		if !fromAD(l.Source) {
			continue
		}
		reason, k := "", accountKey{l.Source, l.Username}
		switch st := states[strings.ToLower(l.Username)]; st {
		case panel.AccountActive:
		case panel.AccountDisabled, panel.AccountExpired:
			reason = string(st)
		case panel.AccountMissing:
			// Só quem já foi achado: a conta de leitura pode não enxergar a unidade dela. No RHBK, o nome pode nem ser do AD.
			if !l.ADSeen || l.Source != panel.SourceAD {
				continue
			}
			linked[strings.ToLower(l.Username)] = true
			reason = string(st)
			if open[k] {
				end[k] = reason
			}
		default:
			continue // sem dados: fica como estava
		}
		if l.Blocked == reason && l.ADSeen {
			continue
		}
		changed, err := a.store.SetTelegramBlocked(ctx, l.Source, l.Username, reason, a.now())
		if err != nil {
			return fmt.Errorf("gravar o bloqueio: %w", err)
		}
		switch {
		case !changed:
		case reason == "":
			a.logger.Info("conta reativada no AD: o robô do Telegram volta a atender", "username", l.Username, "source", l.Source)
			a.auditServer(ctx, "conta.liberada", l.Username, "a conta voltou a valer no AD: o robô do Telegram atende de novo")
		default:
			a.logger.Warn("conta sem valer no AD: o robô do Telegram para de atender", "username", l.Username, "source", l.Source, "motivo", reason)
			a.auditServer(ctx, "conta.bloqueada", l.Username, "conta "+reason+" no AD: o robô do Telegram não atende enquanto estiver assim")
		}
	}
	for k, reason := range end {
		n, err := a.store.EndOtherSessions(ctx, k.source, k.name, nil)
		if err != nil {
			return fmt.Errorf("encerrar as sessões: %w", err)
		}
		if n > 0 {
			a.logger.Warn("conta sem valer no AD: sessões do painel encerradas", "session_user", k.name, "source", k.source, "count", n, "motivo", reason)
			a.auditServer(ctx, "sessao.encerrar", k.name, fmt.Sprintf("%d sessão(ões): conta %s no AD", n, reason))
		}
	}
	for _, n := range names {
		switch states[n] {
		case panel.AccountUnknown:
			res.Hidden = append(res.Hidden, n)
		case panel.AccountMissing:
			if !linked[n] {
				res.Missing = append(res.Missing, n)
			}
		}
	}
	return nil
}

// accountsView: o cartão em Configuração › Acesso.
type accountsView struct {
	On, Checked     bool
	OKAt, Err       string
	N               int
	Hidden, Missing string
	Minutes         int
}

func (a *api) accountsViewNow() *accountsView {
	if a.accounts.check == nil {
		return nil
	}
	a.accounts.mu.Lock()
	r := a.accounts.last
	a.accounts.mu.Unlock()
	v := &accountsView{On: !r.Off, Checked: !r.At.IsZero(), Err: r.Err, N: r.Checked, Minutes: int(accountsEvery / time.Minute),
		Hidden: strings.Join(r.Hidden, ", "), Missing: strings.Join(r.Missing, ", ")}
	if !r.OKAt.IsZero() {
		v.OKAt = a.stamp(r.OKAt)
	}
	return v
}

// checkAccountsAction: POST /painel/configuracao/acesso/conferir-contas. Para não esperar a próxima passada.
func (a *api) checkAccountsAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if a.accounts.check == nil {
		http.NotFound(w, r)
		return
	}
	res := a.accountsPass(r.Context())
	q := "contas=ok"
	switch {
	case res.Off:
		q = "contas=desligada"
	case res.Err != "":
		q = "contas=falhou"
	}
	a.audit(r, s, "conta.conferir", "", strings.TrimPrefix(q, "contas="))
	http.Redirect(w, r, "/painel/configuracao?aba=acesso&"+q+"#contas-ad", http.StatusSeeOther)
}

// blockedRefusal: o que o robô diz a quem está bloqueado.
func blockedRefusal(reason string) string {
	return "🔒 Sua conta está " + reason + " no AD: o robô não atende enquanto ela estiver assim. Se foi engano, peça para reativarem: o acesso volta sozinho, em até " +
		fmt.Sprint(int(accountsEvery/time.Minute)) + " minutos, sem vincular de novo."
}
