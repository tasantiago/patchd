// Package tempadmin põe uma pessoa no grupo de administradores deste computador e a tira na hora marcada
// (docs/admin-temporario.md). O prazo fica num arquivo do agente: vale depois de reiniciar e sem o servidor.
package tempadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	stateFile = "admin-tempo.json"
	// Every: de quanto em quanto tempo o prazo é conferido.
	Every = 30 * time.Second
	// clockBack: o relógio que voltou mais que isto acabou com o prazo (voltar o relógio não o estica).
	clockBack = 5 * time.Minute
)

// group é quem o sistema trata como administrador. id é o SID da conta; no Mac, o nome dela; no Linux, o número e o nome.
type group interface {
	// Person acha a conta. refusal: por que ela não pode entrar.
	Person(account string) (id, refusal string, err error)
	Has(id string) (bool, error)
	// Add põe a pessoa, ou troca o prazo de quem já está. Onde o próprio sistema sabe guardar o prazo (o sudo), ele vai junto.
	Add(id string, until time.Time) error
	Remove(id string) error
}

type grant struct {
	JobID   int64     `json:"job_id"`
	Account string    `json:"account"`
	ID      string    `json:"id"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	problem string
}

// Keeper guarda quem é administrador por um tempo.
type Keeper struct {
	g       group
	dir     string
	now     func() time.Time
	warn    func(msg string, args ...any)
	Changed func() // alguém entrou ou saiu

	mu     sync.Mutex
	grants []grant
}

func newKeeper(g group, dir string, warn func(string, ...any)) *Keeper {
	k := &Keeper{g: g, dir: dir, now: time.Now, warn: warn}
	raw, err := os.ReadFile(k.path()) // #nosec G304 -- a pasta de dados do próprio agente
	if err == nil {
		err = json.Unmarshal(raw, &k.grants)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		warn("administrador por tempo limitado: ler o estado", "error", err)
	}
	return k
}

func (k *Keeper) path() string { return filepath.Join(k.dir, stateFile) }

func (k *Keeper) save() error {
	raw, err := json.Marshal(k.grants)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(k.path(), raw)
}

func (k *Keeper) changed() {
	if k.Changed != nil {
		k.Changed()
	}
}

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", jobs.ErrRefused, fmt.Sprintf(format, args...))
}

// Do atende o job: põe, muda o prazo de quem já está, ou tira.
func (k *Keeper) Do(_ context.Context, jobID int64, p jobs.TempAdminParams) (string, error) {
	if err := p.Validate(); err != nil {
		return "", refuse("%s", err)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	i := slices.IndexFunc(k.grants, func(g grant) bool { return strings.EqualFold(g.Account, p.Account) })
	if p.Minutes == 0 {
		if i < 0 {
			return p.Account + " já não era administrador por tempo limitado", nil
		}
		if err := k.remove(i); err != nil {
			return "", fmt.Errorf("tirar %s: %w", p.Account, err)
		}
		k.changed()
		return p.Account + " deixou de ser administrador", nil
	}
	now := k.now().UTC()
	until := now.Add(time.Duration(p.Minutes) * time.Minute)
	if i >= 0 {
		old := k.grants[i]
		k.grants[i].Since, k.grants[i].Until, k.grants[i].JobID = now, until, jobID
		if err := k.save(); err != nil {
			k.grants[i] = old
			return "", err
		}
		if err := k.g.Add(old.ID, until); err != nil {
			k.grants[i] = old
			return "", errors.Join(fmt.Errorf("trocar o prazo de %s: %w", p.Account, err), k.save())
		}
		k.changed()
		return fmt.Sprintf("%s continua administrador por %d minutos", p.Account, p.Minutes), nil
	}
	if len(k.grants) >= protocol.MaxTempAdmins {
		return "", refuse("já há %d pessoas com administrador por tempo limitado", len(k.grants))
	}
	id, refusal, err := k.g.Person(p.Account)
	if err != nil {
		return "", fmt.Errorf("achar a conta %s: %w", p.Account, err)
	}
	if refusal != "" {
		return "", refuse("%s", refusal)
	}
	has, err := k.g.Has(id)
	if err != nil {
		return "", err
	}
	if has { // tirar no fim do prazo tiraria um direito que não foi o patchd que deu
		return "", refuse("%s já é administrador deste computador, sem prazo", p.Account)
	}
	// O prazo se grava antes: se o agente parar no meio, a volta dele tira a pessoa.
	k.grants = append(k.grants, grant{JobID: jobID, Account: p.Account, ID: id, Since: now, Until: until})
	if err := k.save(); err != nil {
		k.grants = k.grants[:len(k.grants)-1]
		return "", fmt.Errorf("gravar o prazo: %w", err)
	}
	if err := k.g.Add(id, until); err != nil {
		k.grants = k.grants[:len(k.grants)-1]
		return "", errors.Join(fmt.Errorf("pôr %s no grupo: %w", p.Account, err), k.save())
	}
	k.changed()
	return fmt.Sprintf("%s é administrador deste computador por %d minutos", p.Account, p.Minutes), nil
}

// remove tira a pessoa do grupo e só então esquece dela.
func (k *Keeper) remove(i int) error {
	if err := k.g.Remove(k.grants[i].ID); err != nil {
		return err
	}
	k.grants = slices.Delete(k.grants, i, i+1)
	return k.save()
}

// Tick tira quem passou do prazo. O que falhar fica para a próxima.
func (k *Keeper) Tick() {
	k.mu.Lock()
	defer k.mu.Unlock()
	now, any := k.now(), false
	for i := len(k.grants) - 1; i >= 0; i-- {
		g := k.grants[i]
		if now.Before(g.Until) && !now.Before(g.Since.Add(-clockBack)) {
			continue
		}
		if err := k.remove(i); err != nil {
			if g.problem == "" {
				any = true
			}
			if i < len(k.grants) && k.grants[i].ID == g.ID {
				k.grants[i].problem = err.Error()
			}
			k.warn("administrador por tempo limitado: não saiu; tento de novo", "conta", g.Account, "error", err)
			continue
		}
		k.warn("administrador por tempo limitado: o prazo acabou", "conta", g.Account)
		any = true
	}
	if any {
		k.changed()
	}
}

// Run confere o prazo até ctx acabar.
func (k *Keeper) Run(ctx context.Context) {
	t := time.NewTicker(Every)
	defer t.Stop()
	for {
		k.Tick()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Report: quem é administrador agora, para o check-in.
func (k *Keeper) Report() (out []protocol.TempAdmin) {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, g := range k.grants {
		out = append(out, protocol.TempAdmin{Account: g.Account, Since: g.Since, Until: g.Until, Problem: g.problem})
	}
	return out
}
