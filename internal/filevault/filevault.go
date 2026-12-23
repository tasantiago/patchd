// Package filevault liga o FileVault de um Mac a pedido da TI e entrega a chave de recuperação à guarda do servidor
// (docs/filevault.md), sem MDM. O código não depende do sistema em que compila, para ser testado em qualquer um.
//
// Uma chave de recuperação que se perde é um disco que ninguém abre. Por isso o macOS a escreve num arquivo só do root, na
// pasta do agente, antes de qualquer outra coisa; o agente a fecha para a guarda e só então apaga o arquivo; e o envelope só
// sai do Mac depois de o servidor confirmar que o tem. Parar no meio, em qualquer ponto, não perde a chave.
package filevault

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	fdesetupPath = "/usr/bin/fdesetup"
	plutilPath   = "/usr/bin/plutil"

	orderFile = "pedido.json"
	// deferredFile: onde o macOS escreve a chave quando a pessoa liga o FileVault. freshFile: a de uma troca.
	deferredFile = "ligado.plist"
	freshFile    = "nova.plist"
	partial      = ".escrevendo"

	// Every: de quanto em quanto tempo o agente procura uma chave nova e insiste na entrega.
	Every = time.Minute
	// maxWait: o mais que ele espera entre uma entrega que falhou e a próxima.
	maxWait = 10 * time.Minute
	// settle: quanto o macOS tem para escrever a chave depois de o disco aparecer cifrado, e uma escrita para terminar.
	settle = 5 * time.Minute
	// never: o valor com que o macOS pergunta a cada entrada na conta, sem nunca exigir.
	never = 9999
)

// Title e Notice: o recado à pessoa que vai ligar.
const (
	Title  = "Proteger o disco deste Mac"
	Notice = "A equipe de TI pediu para ligar o FileVault neste Mac: ele cifra o disco, para ninguém ler os seus arquivos se o computador for perdido.\n\nSalve o que estiver aberto, saia da conta e entre de novo. O macOS vai perguntar: responda que sim. Se ele mostrar uma chave de recuperação, não precisa anotar: a TI já a guarda."
)

// Keeper cuida do FileVault deste Mac. Os campos são injetáveis nos testes.
type Keeper struct {
	// Exec roda um comando do sistema. stdin é a entrada; out, se não for vazio, é o arquivo que recebe a saída, para que ela
	// não se perca se o agente parar.
	Exec func(ctx context.Context, stdin, out, name string, args ...string) (string, error)
	// Owners: as contas que abrem o disco. ok falso: não deu para ler.
	Owners func(ctx context.Context) (list []string, ok bool)
	Users  func(ctx context.Context) ([]protocol.LoggedUser, error)
	Tell   func(ctx context.Context, title, text string) (string, error)
	// Open abre o que veio fechado para a caixa deste Mac; BoxKeyID é a impressão dela.
	Open     func(purpose string, sealed []byte) ([]byte, error)
	BoxKeyID string
	Machine  string // o ID deste Mac: vai dentro do envelope
	Send     func(ctx context.Context, k protocol.DiskKey) error
	Now      func() time.Time
	Warn     func(msg string, args ...any)
	Changed  func() // o estado mudou: vale contar já

	dir   string
	mu    sync.Mutex // um pedido, ou uma passada, por vez
	order *order
	// view é o que o estado do check-in mostra: lido sem esperar uma entrega que demora.
	view atomic.Pointer[protocol.MacFileVault]
	// wait e next: quanto esperar, e até quando, depois de uma entrega que falhou.
	wait time.Duration
	next time.Time
}

// order é o pedido que espera, gravado: vale depois de reiniciar.
type order struct {
	JobID   int64     `json:"job_id"`
	Escrow  []byte    `json:"escrow"`            // a chave pública da guarda
	Waiting string    `json:"waiting,omitempty"` // protocol.FileVaultLogin ou FileVaultTerminal; "" é uma troca no meio
	Since   time.Time `json:"since"`
	OnAt    time.Time `json:"on_at,omitzero"` // quando o disco apareceu cifrado
	Problem string    `json:"problem,omitempty"`
}

// Dir: a pasta do FileVault, dentro da do agente.
func Dir(dataDir string) string { return filepath.Join(dataDir, "filevault") }

// New lê o pedido que ficou de antes.
func New(dataDir string) *Keeper {
	k := &Keeper{Exec: run, dir: Dir(dataDir), Now: time.Now, Warn: func(string, ...any) {}, Changed: func() {}}
	k.order = readOrder(k.dir)
	k.view.Store(k.look())
	return k
}

func readOrder(dir string) *order {
	raw, err := os.ReadFile(filepath.Join(dir, orderFile)) // #nosec G304 -- a pasta de dados do próprio agente
	var o order
	if err != nil || json.Unmarshal(raw, &o) != nil || o.JobID == 0 || len(o.Escrow) == 0 {
		return nil
	}
	return &o
}

func (k *Keeper) at(name string) string { return filepath.Join(k.dir, name) }

// save grava o pedido; nil o apaga.
func (k *Keeper) save(o *order) error {
	k.order = o
	if o == nil {
		if err := os.Remove(k.at(orderFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(k.dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(k.at(orderFile), raw)
}

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{jobs.ErrRefused}, a...)...)
}

// status: ligado, e se há um pedido adiado no macOS.
func (k *Keeper) status(ctx context.Context) (on, deferred bool, err error) {
	out, err := k.Exec(ctx, "", "", fdesetupPath, "status")
	switch {
	case strings.Contains(out, "FileVault is On"):
		return true, false, nil
	case strings.Contains(out, "FileVault is Off"):
		return false, strings.Contains(out, "Deferred enablement appears to be active"), nil
	}
	return false, false, fmt.Errorf("o macOS não diz se o FileVault está ligado: %s: %w", strings.TrimSpace(out), cmpErr(err))
}

func cmpErr(err error) error {
	if err == nil {
		return errors.New("resposta que não entendi")
	}
	return err
}

// Do atende o job.
func (k *Keeper) Do(ctx context.Context, jobID int64, p jobs.FileVaultParams) (string, error) {
	if err := p.Validate(); err != nil {
		return "", refuse("%w", err)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	// Uma chave que ficou de antes sai primeiro: o pedido novo escreveria por cima. Sem o pedido dela, vale a guarda deste.
	if escrow, err := p.EscrowKey(); err == nil && len(escrow) > 0 {
		if k.order == nil {
			k.order = &order{JobID: jobID, Escrow: escrow, Since: k.Now().UTC()}
		}
		k.collect(ctx)
		if k.stuck() {
			return "", refuse("há uma chave deste Mac que ainda não foi fechada para a guarda; o agente continua tentando")
		}
		if k.order != nil && k.order.JobID == jobID {
			k.order = nil
		}
	}
	secret := ""
	if sealed, err := p.Sealed(); err != nil {
		return "", refuse("envelope ilegível")
	} else if sealed != nil {
		if p.BoxKey != k.BoxKeyID {
			return "", refuse("o envelope foi fechado para outra chave deste computador; o próximo contato manda a certa")
		}
		purpose := diskkey.PurposeMachine
		if p.Account != "" {
			purpose = adminpw.PurposeMachine
		}
		b, err := k.Open(purpose, sealed)
		if err != nil {
			return "", refuse("o envelope não abre neste computador")
		}
		secret = string(b)
		clear(b)
	}
	on, deferred, err := k.status(ctx)
	if err != nil {
		return "", refuse("%w", err)
	}
	switch p.Action {
	case jobs.FileVaultOn:
		if on {
			return "", refuse("o FileVault já está ligado neste Mac; para guardar a chave dele, use Guardar a chave")
		}
		if p.Account != "" {
			return k.renew(ctx, jobID, p, "FileVault ligado", "enable", login(p.Account, secret))
		}
		return k.ask(ctx, jobID, p)
	case jobs.FileVaultCancel:
		return k.cancel(ctx, on, deferred)
	}
	if !on {
		return "", refuse("o FileVault está desligado neste Mac")
	}
	switch p.Action {
	case jobs.FileVaultKeep:
		if p.Account != "" {
			return k.renew(ctx, jobID, p, "chave nova feita", "changerecovery", login(p.Account, secret))
		}
		escrow, err := p.EscrowKey()
		if err != nil {
			return "", refuse("a chave da guarda é ilegível")
		}
		if err := k.save(&order{JobID: jobID, Escrow: escrow, Waiting: protocol.FileVaultTerminal, Since: k.Now().UTC()}); err != nil {
			return "", err
		}
		k.changed()
		return "falta uma pessoa neste Mac, no Terminal: sudo patchd-agent filevault", nil
	case jobs.FileVaultRotate:
		if err := k.valid(ctx, secret); err != nil {
			return "", err
		}
		return k.renew(ctx, jobID, p, "chave trocada", "changerecovery", entry("Password", secret))
	default: // conferir
		if err := k.valid(ctx, secret); err != nil {
			return "", err
		}
		return "a chave guardada abre este disco", nil
	}
}

// valid pergunta ao macOS se a chave abre o disco.
func (k *Keeper) valid(ctx context.Context, key string) error {
	if err := diskkey.Check(key); err != nil {
		return refuse("%w", err)
	}
	out, err := k.Exec(ctx, plist(entry("Password", key)), "", fdesetupPath, "validaterecovery", "-inputplist")
	switch strings.TrimSpace(out) {
	case "true":
		return nil
	case "false": // sai com 11
		return refuse("%w", jobs.ErrStaleDiskKey)
	}
	return fmt.Errorf("conferir a chave: %s: %w", strings.TrimSpace(out), cmpErr(err))
}

// renew roda o comando do fdesetup que faz uma chave nova, e a entrega.
func (k *Keeper) renew(ctx context.Context, jobID int64, p jobs.FileVaultParams, done, verb, auth string) (string, error) {
	escrow, err := p.EscrowKey()
	if err != nil {
		return "", refuse("a chave da guarda é ilegível")
	}
	// O pedido vai antes para o disco: sem ele, a chave que ficar no arquivo não teria para onde ir.
	before := k.order
	if err := k.save(&order{JobID: jobID, Escrow: escrow, Since: k.Now().UTC()}); err != nil {
		return "", err
	}
	args := []string{verb, "-inputplist", "-outputplist"}
	if verb == "changerecovery" {
		args = []string{verb, "-personal", "-inputplist", "-outputplist"}
	}
	out, err := k.Exec(ctx, plist(auth), k.at(freshFile+partial), fdesetupPath, args...)
	if err == nil {
		err = os.Rename(k.at(freshFile+partial), k.at(freshFile))
	}
	if err != nil {
		if k.key(ctx, freshFile+partial) == "" { // nada foi feito
			_ = os.Remove(k.at(freshFile + partial))
			_ = k.save(before)
			return "", fmt.Errorf("o macOS não aceitou: %s: %w", strings.TrimSpace(out), err)
		}
		k.Warn("FileVault: o comando falhou, e deixou uma chave; ela vai para a guarda", "error", err)
	}
	k.collect(ctx)
	if k.stuck() {
		return "", errors.New("a chave nova existe, e ainda não foi fechada para a guarda; o agente continua tentando")
	}
	k.changed()
	if k.deliver(ctx) {
		return done + "; a guarda recebeu a chave", nil
	}
	return done + "; a chave vai para a guarda no próximo contato com o servidor", nil
}

// ask deixa o macOS perguntar à pessoa quando ela entrar de novo na conta.
func (k *Keeper) ask(ctx context.Context, jobID int64, p jobs.FileVaultParams) (string, error) {
	owners, ok := k.Owners(ctx)
	if !ok {
		return "", refuse("não deu para ver quais contas abrem o disco deste Mac")
	}
	if len(owners) == 0 {
		return "", refuse("nenhuma conta deste Mac tem o token seguro, e sem ele não dá para ligar o FileVault (docs/macos.md)")
	}
	users, err := k.Users(ctx)
	if err != nil {
		return "", refuse("não deu para ver quem está usando o Mac: %w", err)
	}
	front := ""
	for _, u := range users {
		if u.Active && u.Session == protocol.SessionConsole {
			front = u.Account
		}
	}
	if front != "" && !slices.Contains(owners, front) {
		return "", refuse("quem está usando o Mac (%s) não abre o disco dele; quem abre: %s", front, strings.Join(owners, ", "))
	}
	escrow, err := p.EscrowKey()
	if err != nil {
		return "", refuse("a chave da guarda é ilegível")
	}
	before := k.order
	if err := k.save(&order{JobID: jobID, Escrow: escrow, Waiting: protocol.FileVaultLogin, Since: k.Now().UTC()}); err != nil {
		return "", err
	}
	limit := never
	if p.Force > 0 {
		limit = p.Force
	}
	args := []string{"enable", "-defer", k.at(deferredFile), "-forceatlogin", strconv.Itoa(limit), "-dontaskatlogout"}
	if front != "" {
		args = append(args, "-user", front)
	}
	if out, err := k.Exec(ctx, "", "", fdesetupPath, args...); err != nil {
		_ = k.save(before)
		return "", fmt.Errorf("o macOS não aceitou o pedido: %s: %w", strings.TrimSpace(out), err)
	}
	k.changed()
	if front == "" {
		return "o macOS vai perguntar a quem entrar primeiro neste Mac", nil
	}
	if _, err := k.Tell(ctx, Title, Notice); err != nil {
		k.Warn("FileVault: o recado não apareceu na tela", "error", err)
	}
	return fmt.Sprintf("o macOS vai perguntar a %s quando entrar de novo na conta", front), nil
}

// cancel desfaz o pedido. Com o FileVault já ligado, não toca nele: o mesmo comando o desligaria.
func (k *Keeper) cancel(ctx context.Context, on, deferred bool) (string, error) {
	if on {
		if k.order != nil && k.order.Waiting == protocol.FileVaultTerminal {
			if err := k.save(nil); err != nil {
				return "", err
			}
			k.changed()
			return "pedido desfeito; o FileVault continua ligado", nil
		}
		return "", refuse("o FileVault já está ligado neste Mac: não há pedido a desfazer")
	}
	if deferred {
		_, _ = k.Exec(ctx, "", "", fdesetupPath, "disable") // sai com 1 ("already Off") mesmo quando desfaz
		if on, still, err := k.status(ctx); err != nil || on || still {
			return "", errors.New("o macOS não desfez o pedido")
		}
	}
	if err := k.save(nil); err != nil {
		return "", err
	}
	k.changed()
	return "pedido desfeito", nil
}

// key lê a chave que o macOS escreveu no arquivo; "" se não há, ou se ainda não terminou de escrever.
func (k *Keeper) key(ctx context.Context, name string) string {
	if st, err := os.Stat(k.at(name)); err != nil || st.Size() == 0 {
		return ""
	}
	out, err := k.Exec(ctx, "", "", plutilPath, "-extract", "RecoveryKey", "raw", "-o", "-", "--", k.at(name))
	if s := strings.TrimSpace(out); err == nil && diskkey.Check(s) == nil {
		return s
	}
	return ""
}

func (k *Keeper) files() []string { return []string{deferredFile, freshFile, freshFile + partial} }

// stuck: há uma chave legível no disco, esperando ser fechada.
func (k *Keeper) stuck() bool {
	return slices.ContainsFunc(k.files(), func(f string) bool { st, err := os.Stat(k.at(f)); return err == nil && st.Size() > 0 })
}

// collect fecha para a guarda a chave que o macOS escreveu, e só então apaga o arquivo dele. O pedido termina aqui.
func (k *Keeper) collect(ctx context.Context) {
	for _, f := range k.files() {
		st, err := os.Stat(k.at(f))
		if err != nil || k.order == nil {
			continue
		}
		key := k.key(ctx, f)
		if key == "" {
			if k.Now().Sub(st.ModTime()) > settle && k.order.Problem == "" {
				k.problem("o macOS escreveu a chave de um jeito que o agente não entende")
			}
			continue
		}
		if err := k.wrap(key); err != nil {
			k.Warn("FileVault: a chave não foi fechada para a guarda; tento de novo", "error", err)
			k.problem("a chave não foi fechada para a guarda: " + err.Error())
			continue
		}
		if err := errors.Join(os.Remove(k.at(f)), k.save(nil)); err != nil {
			k.Warn("FileVault: sobrou o arquivo da chave", "error", err)
		}
		k.changed()
	}
}

func (k *Keeper) problem(why string) {
	if k.order == nil || k.order.Problem == why {
		return
	}
	k.order.Problem = why
	if err := k.save(k.order); err != nil {
		k.Warn("FileVault: gravar o pedido", "error", err)
	}
	k.changed()
}

func (k *Keeper) wrap(key string) error {
	sealed, err := diskkey.Seal(k.order.Escrow, k.Machine, key)
	if err != nil {
		return err
	}
	now := k.Now().UTC()
	raw, err := json.Marshal(protocol.DiskKey{JobID: k.order.JobID, KeyID: machinebox.KeyID(k.order.Escrow), Sealed: base64.StdEncoding.EncodeToString(sealed), MadeAt: now})
	if err != nil {
		return err
	}
	return platform.WriteAtomic(k.at(fmt.Sprintf("guarda-%d.json", now.UnixNano())), raw)
}

var envelopeName = regexp.MustCompile(`^guarda-[0-9]+\.json$`)

func (k *Keeper) envelopes() (names []string) {
	entries, _ := os.ReadDir(k.dir) // em ordem de nome, que é a da data
	for _, e := range entries {
		if envelopeName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names
}

// deliver entrega as chaves fechadas, da mais antiga para a mais nova. Verdadeiro: não falta nenhuma.
func (k *Keeper) deliver(ctx context.Context) bool {
	for _, n := range k.envelopes() {
		raw, err := os.ReadFile(k.at(n)) // #nosec G304 -- a pasta de dados do próprio agente
		var key protocol.DiskKey
		if err == nil {
			err = json.Unmarshal(raw, &key)
		}
		if err == nil {
			err = k.Send(ctx, key)
		}
		if err != nil {
			k.Warn("FileVault: a chave ainda não chegou à guarda; tento de novo", "error", err)
			return false
		}
		if err := os.Remove(k.at(n)); err != nil {
			k.Warn("FileVault: apagar o envelope entregue", "error", err)
			return false
		}
		k.changed()
	}
	return true
}

// insist tenta a entrega. Se falha, espera cada vez mais até a próxima.
func (k *Keeper) insist(ctx context.Context) {
	now := k.Now()
	switch {
	case now.Before(k.next):
	case k.deliver(ctx):
		k.wait, k.next = 0, time.Time{}
	default:
		k.wait = min(max(2*k.wait, Every), maxWait)
		k.next = now.Add(k.wait)
	}
}

// Tick procura uma chave nova, insiste na entrega e confere se o pedido ainda está de pé.
func (k *Keeper) Tick(ctx context.Context) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.collect(ctx)
	k.insist(ctx)
	k.view.Store(k.look()) // o arquivo da chave pode ter aparecido, ainda pela metade
	if k.order == nil || k.order.Waiting != protocol.FileVaultLogin || k.stuck() {
		return
	}
	switch on, deferred, err := k.status(ctx); {
	case err != nil:
	case on && k.order.OnAt.IsZero():
		k.order.OnAt = k.Now().UTC()
		if err := k.save(k.order); err != nil {
			k.Warn("FileVault: gravar o pedido", "error", err)
		}
	case on && k.Now().Sub(k.order.OnAt) > settle:
		k.problem("o FileVault foi ligado por outro caminho, e a chave não veio: use Guardar a chave")
	case !on && !deferred && k.Now().Sub(k.order.Since) > settle:
		k.problem("o pedido não está mais no macOS: alguém o desfez neste Mac. Peça de novo")
	}
}

// Loop repete o Tick até ctx acabar.
func (k *Keeper) Loop(ctx context.Context) {
	t := time.NewTicker(Every)
	defer t.Stop()
	for {
		k.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Report: o que falta, para o check-in. nil: nada.
func (k *Keeper) Report() *protocol.MacFileVault {
	if k == nil {
		return nil
	}
	return k.view.Load()
}

func (k *Keeper) changed() {
	k.view.Store(k.look())
	k.Changed()
}

func (k *Keeper) look() *protocol.MacFileVault {
	unsent := k.stuck() || len(k.envelopes()) > 0
	if k.order == nil {
		if !unsent {
			return nil
		}
		return &protocol.MacFileVault{Unsent: true}
	}
	return &protocol.MacFileVault{JobID: k.order.JobID, Waiting: k.order.Waiting, Since: k.order.Since, Unsent: unsent, Problem: k.order.Problem}
}

var (
	// ErrNoOrder: ninguém pediu, no painel, para guardar a chave deste Mac.
	ErrNoOrder = errors.New("o painel ainda não pediu a chave deste Mac: peça em Segurança › FileVault › Guardar a chave, e espere um minuto")
	// ErrOnTheWay: a chave feita há pouco ainda não foi recolhida pelo serviço.
	ErrOnTheWay = errors.New("uma chave nova já foi feita e está a caminho da guarda: espere um minuto e veja no painel")
)

// Terminal faz uma chave nova com alguém no Terminal: o próprio macOS pergunta a conta e a senha, e o patchd não as vê. O serviço
// acha a chave no arquivo e a entrega.
func Terminal(ctx context.Context, dataDir string) error { return terminal(ctx, dataDir, attached) }

func terminal(ctx context.Context, dataDir string, ask func(ctx context.Context, out, name string, args ...string) error) error {
	k := New(dataDir)
	switch {
	case k.stuck():
		return ErrOnTheWay
	case k.order == nil || k.order.Waiting != protocol.FileVaultTerminal:
		return ErrNoOrder
	}
	tmp := k.at(freshFile + partial)
	if err := ask(ctx, tmp, fdesetupPath, "changerecovery", "-personal", "-outputplist"); err != nil {
		if st, serr := os.Stat(tmp); serr == nil && st.Size() == 0 {
			_ = os.Remove(tmp)
		}
		return err
	}
	if err := os.Rename(tmp, k.at(freshFile)); err != nil && !errors.Is(err, fs.ErrNotExist) { // não existe: o serviço já a recolheu
		return err
	}
	return nil
}

// login: a conta e a senha, para a entrada do fdesetup.
func login(account, pw string) string { return entry("Username", account) + entry("Password", pw) }

func entry(key, value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value)) // um strings.Builder não falha
	return "<key>" + key + "</key><string>" + b.String() + "</string>"
}

func plist(entries string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict>` + entries + `</dict></plist>`
}
