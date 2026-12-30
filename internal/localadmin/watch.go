package localadmin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/tempadmin"
)

const (
	watchFile = "admin-local-suporte.json"
	// watchEvery: de quanto em quanto a conta é conferida entre um check-in e outro.
	watchEvery = time.Minute
	// sudoEvery: a pergunta ao sudo roda um programa e fica no log dele. Sem mudança nos arquivos de que ele depende, só de tempos em tempos.
	sudoEvery = 6 * time.Hour
)

// keptAccount: como o patchd deixou a conta de suporte na última troca.
type keptAccount struct {
	Account string `json:"account"`
	UID     string `json:"uid"`
	Shell   string `json:"shell"`
	Expired bool   `json:"expired,omitempty"` // já estava vencida, e o patchd não mexeu nisso
	Mark    string `json:"mark"`              // o resumo do que o shadow guarda da senha: só serve para ver se mudou
}

// Watch confere se alguém mexeu na conta de suporte de um Linux depois da última troca de senha feita pelo patchd: a senha, o bloqueio, o sudo,
// ou a conta inteira. Só lê: quem conserta é a próxima troca, que o servidor pede. O que sai daqui para o servidor são só os nomes do que mudou.
type Watch struct {
	dir     string
	sys     linuxSupport
	warn    func(msg string, args ...any)
	Changed func() // o que há de errado mudou: o servidor deve saber já

	mu       sync.Mutex // também impede a conferência no meio de uma troca
	kept     *keptAccount
	sudoOf   string // de que arquivos veio a última resposta do sudo
	sudoAt   time.Time
	sudoLost bool
	last     string // os problemas da última conferência
}

func newWatch(dir string, sys linuxSupport, warn func(string, ...any)) *Watch {
	w := &Watch{dir: dir, sys: sys, warn: warn}
	w.sys.kept = func(account string) (keptAccount, bool) { // chamada com w.mu fechado, pelo Set
		if w.kept == nil || w.kept.Account != account {
			return keptAccount{}, false
		}
		return *w.kept, true
	}
	raw, err := os.ReadFile(w.path()) // #nosec G304 -- a pasta de dados do próprio agente
	if err == nil {
		err = json.Unmarshal(raw, &w.kept)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		w.kept = nil
		warn("conta de suporte: não deu para ler como ela estava; a conferência volta na próxima troca", "error", err)
	}
	return w
}

func (w *Watch) path() string { return filepath.Join(w.dir, watchFile) }

// Set põe a senha na conta de suporte, devolve o que ela perdeu e guarda como ficou.
func (w *Watch) Set(ctx context.Context, account, pw string, old []string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	detail, err := w.sys.set(ctx, account, pw, old)
	if err != nil {
		return detail, err
	}
	// A senha já é a nova: o que falhar daqui em diante não pode virar falha da troca.
	k, err := w.sys.look(account)
	if err == nil && k == nil {
		err = errors.New("a conta sumiu logo depois da troca")
	}
	w.kept, w.sudoOf, w.last = k, "", ""
	if err == nil {
		var raw []byte
		if raw, err = json.Marshal(k); err == nil {
			err = platform.WriteAtomic(w.path(), raw)
		}
	}
	if err != nil {
		w.warn("conta de suporte: não deu para guardar como ela ficou; mudanças por fora podem não ser percebidas", "error", err)
	}
	return detail, nil
}

// look: como a conta está agora. nil: não existe.
func (l linuxSupport) look(account string) (*keptAccount, error) {
	user, err := l.entry("passwd", account)
	if err != nil || user == nil {
		return nil, err
	}
	shadow, err := l.entry("shadow", account)
	if err != nil {
		return nil, err
	}
	if len(user) < 7 || len(shadow) < 2 {
		return nil, fmt.Errorf("a linha da conta %s está fora do formato", account)
	}
	return &keptAccount{Account: account, UID: user[2], Shell: user[6], Expired: l.expired(shadow), Mark: markOf(shadow[1])}, nil
}

// markOf resume o campo da senha. O "!" na frente é só o bloqueio.
func markOf(field string) string {
	sum := sha256.Sum256([]byte("patchd conta de suporte\x00" + strings.TrimLeft(field, "!")))
	return hex.EncodeToString(sum[:])
}

// Report: a conta de suporte agora, para o estado do check-in. nil: ainda não há com que comparar, ou não deu para conferir.
func (w *Watch) Report(ctx context.Context) *protocol.SupportAccess {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.kept == nil {
		return nil
	}
	problems, err := w.check(ctx)
	if err != nil {
		w.warn("conta de suporte: não deu para conferir", "error", err)
		return nil
	}
	return &protocol.SupportAccess{Account: w.kept.Account, Problems: problems}
}

func (w *Watch) check(ctx context.Context) (problems []string, err error) {
	k := *w.kept
	user, err := w.sys.entry("passwd", k.Account)
	if err != nil {
		return nil, err
	}
	if len(user) < 7 || user[2] != k.UID {
		return []string{protocol.SupportGone}, nil
	}
	shadow, err := w.sys.entry("shadow", k.Account)
	if err != nil {
		return nil, err
	}
	field := ""
	if len(shadow) > 1 {
		field = shadow[1]
	}
	locked := strings.HasPrefix(field, "!") || strings.HasPrefix(field, "*")
	if markOf(field) != k.Mark && !locked {
		problems = append(problems, protocol.SupportPassword)
	}
	if locked || w.sys.expired(shadow) && !k.Expired || closedShell(user[6]) && !closedShell(k.Shell) {
		problems = append(problems, protocol.SupportLocked)
	}
	if k.Account != linuxRoot && w.lostSudo(ctx, k.Account) {
		problems = append(problems, protocol.SupportNoSudo)
	}
	return problems, nil
}

// lostSudo: a conta já não administra o computador com a própria senha. Sem resposta do sudo, vale a última: não se acusa sem saber.
func (w *Watch) lostSudo(ctx context.Context, account string) bool {
	from, now := w.sys.sudoFiles(), w.sys.now()
	if since := now.Sub(w.sudoAt); from == w.sudoOf && since >= 0 && since < sudoEvery {
		return w.sudoLost
	}
	lost := !w.sys.has(linuxSudo)
	if !lost {
		p, err := tempadmin.SudoPower(ctx, w.sys.run, account)
		if err != nil {
			w.warn("conta de suporte: o sudo não respondeu", "error", err)
			return w.sudoLost
		}
		lost = !p.Own()
	}
	w.sudoOf, w.sudoAt, w.sudoLost = from, now, lost
	return lost
}

// sudoFiles resume os arquivos de que a resposta do sudo depende.
func (l linuxSupport) sudoFiles() string {
	etc := filepath.Join(l.root, "etc")
	names := []string{filepath.Join(l.root, linuxSudo), filepath.Join(etc, "group"), filepath.Join(etc, "sudoers"), filepath.Join(etc, "nsswitch.conf")}
	rules, _ := filepath.Glob(filepath.Join(etc, "sudoers.d", "*"))
	var b strings.Builder
	for _, n := range slices.Concat(names, rules) {
		if i, err := os.Stat(n); err == nil {
			fmt.Fprintf(&b, "%s|%d|%d|%o\n", n, i.Size(), i.ModTime().UnixNano(), i.Mode())
		}
	}
	return b.String()
}

// Run confere a conta entre um check-in e outro, e chama o Changed quando o que há de errado muda.
func (w *Watch) Run(ctx context.Context) {
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.tick(ctx)
		}
	}
}

func (w *Watch) tick(ctx context.Context) {
	r := w.Report(ctx)
	if r == nil {
		return
	}
	now := strings.Join(r.Problems, ",")
	w.mu.Lock()
	changed := now != w.last
	w.last = now
	w.mu.Unlock()
	if changed && w.Changed != nil {
		w.Changed()
	}
}
