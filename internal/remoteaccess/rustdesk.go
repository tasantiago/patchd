// Package remoteaccess configura o RustDesk instalado na máquina para o servidor do patchd
// e lê o ID dele (docs/acesso-remoto.md).
//
// O agente não instala o RustDesk (isso é um programa como os outros: Central, campanha ou
// padronização) e nunca define senha: aponta o cliente para o servidor e a chave anunciados
// no check-in e liga a aprovação na tela (approve-mode=click), em que toda conexão precisa
// ser aceita por quem está na frente da máquina. Tudo pela linha de comando do próprio
// RustDesk (--option, --get-id), que exige o RustDesk instalado e privilégio de
// administrador: o agente roda como SYSTEM.
package remoteaccess

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/protocol"
)

// As opções do RustDesk que o agente mantém (os nomes são os do próprio RustDesk).
const (
	optServer  = "custom-rendezvous-server"
	optKey     = "key"
	optRelay   = "relay-server"
	optNoUDP   = "disable-udp"
	optApprove = "approve-mode"
	optVerify  = "verification-method"
	// approveClick: só aceitando na tela; a senha não abre conexão nenhuma. "" (os dois): a
	// senha ou o aceite, só durante a janela da senha temporária.
	approveClick = "click"
	// verifyPermanent: só a senha permanente (a temporária do job) vale, não a rotativa que o
	// RustDesk mostra na tela da máquina.
	verifyPermanent = "use-permanent-password"
)

// DefaultRecheck: com a mesma configuração e tudo certo, a próxima conferência.
const DefaultRecheck = 6 * time.Hour

// applyBudget: o tempo máximo de uma conferência inteira (o check-in espera por ela).
const applyBudget = 2 * time.Minute

// windowFile: a janela da senha temporária, na pasta de dados (vale depois de reiniciar).
const windowFile = "rustdesk-janela.json"

// As respostas do RustDesk que são recusa, não valor.
var refusals = []string{"Installation and administrative privileges required!", "Settings are disabled!",
	"Changing permanent password is disabled!"}

// RustDesk mantém a configuração do cliente e o estado que vai para o servidor.
type RustDesk struct {
	// Find devolve o caminho do executável do RustDesk instalado ("" se não está instalado).
	Find func() (string, error)
	// Run executa o RustDesk com os argumentos e devolve a saída padrão.
	Run     func(ctx context.Context, exe string, args ...string) (string, error)
	Now     func() time.Time
	Recheck time.Duration
	// ViaRelay: o agente fala com o servidor pelo relé (fora da rede). nil: sempre dentro.
	ViaRelay func() bool
	// Dir: a pasta da janela da senha temporária. Vazio: só na memória.
	Dir string
	// NewSecret: a senha aleatória que fecha a janela (ninguém a conhece). nil: crypto/rand.
	NewSecret func() (string, error)

	mu     sync.Mutex
	cfg    protocol.RemoteAccess
	relay  bool // o caminho da última conferência
	state  *protocol.RemoteAccessState
	until  time.Time // o fim da janela da senha temporária (zero: sem janela)
	loaded bool
	dirty  bool // a janela mudou: a próxima conferência não usa o cache
}

func (r *RustDesk) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// State: o estado da última conferência, para o estado da máquina (nil: nenhuma, ou desligado).
func (r *RustDesk) State() *protocol.RemoteAccessState {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == nil {
		return nil
	}
	s := *r.state
	if s.UnattendedUntil != nil {
		u := *s.UnattendedUntil
		s.UnattendedUntil = &u
	}
	return &s
}

// Apply confere e ajusta o RustDesk para a configuração do check-in. nil: o servidor não
// tem o RustDesk configurado; o agente não mexe no RustDesk (fecha só a janela da senha
// temporária, se houver) e para de informar o estado.
func (r *RustDesk) Apply(ctx context.Context, cfg *protocol.RemoteAccess) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	ctx, cancel := context.WithTimeout(ctx, applyBudget)
	defer cancel()
	if cfg == nil {
		if !r.until.IsZero() {
			if exe, err := r.Find(); err == nil && exe != "" {
				_ = r.closeWindow(ctx, exe)
			}
		}
		r.state, r.cfg = nil, protocol.RemoteAccess{}
		return
	}
	via := r.ViaRelay != nil && r.ViaRelay() && cfg.Relay != ""
	recheck := r.Recheck
	if recheck <= 0 {
		recheck = DefaultRecheck
	}
	if s := r.state; s != nil && !r.dirty && r.cfg == *cfg && r.relay == via && s.Configured && s.ID != "" &&
		r.now().Sub(s.CheckedAt) < recheck && (r.until.IsZero() || r.until.After(r.now())) {
		return
	}
	st := r.check(ctx, *cfg, via)
	st.CheckedAt = r.now().UTC()
	r.cfg, r.relay, r.state, r.dirty = *cfg, via, &st, false
}

// Unattended abre a janela da senha temporária (job acesso_remoto): define a senha no RustDesk
// e aceita conexão por ela até until. A senha não vai para log nem para o estado.
func (r *RustDesk) Unattended(ctx context.Context, password string, until time.Time) (string, error) {
	if r == nil {
		return "", errors.New("este agente não configura o RustDesk")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	now := r.now()
	if !until.After(now) || until.Sub(now) > maxWindow {
		return "", errors.New("janela fora do prazo aceito")
	}
	if len(password) < 8 || len(password) > 128 || strings.ContainsAny(password, " \t\r\n\"") {
		return "", errors.New("senha temporária fora do formato")
	}
	exe, err := r.Find()
	if err != nil {
		return "", err
	}
	if exe == "" {
		return "", errors.New("o RustDesk não está instalado nesta máquina")
	}
	ctx, cancel := context.WithTimeout(ctx, applyBudget)
	defer cancel()
	if err := r.setPassword(ctx, exe, password); err != nil {
		// A senha pode ter sido gravada mesmo sem a confirmação (o RustDesk travou, o prazo
		// acabou): a janela fica vencida desde já, para que esta conferência ou a do Tick a
		// troquem por uma que ninguém conhece.
		r.until, r.dirty = now.UTC(), true
		r.save()
		_ = r.closeWindow(ctx, exe)
		return "", err
	}
	// A janela vale a partir daqui: se algo abaixo falhar, o fim dela ainda fecha a senha.
	r.until, r.dirty = until.UTC(), true
	r.save()
	for _, o := range []struct{ name, value string }{{optVerify, verifyPermanent}, {optApprove, ""}} {
		if err := r.ensure(ctx, exe, o.name, o.value); err != nil {
			_ = r.closeWindow(ctx, exe)
			return "", err
		}
	}
	return "acesso sem aprovação na tela liberado até " + r.until.Format("02/01 15:04") + " UTC; depois, a senha é trocada por uma que ninguém conhece", nil
}

// End fecha a janela agora (job acesso_remoto "encerrar").
func (r *RustDesk) End(ctx context.Context) (string, error) {
	if r == nil {
		return "", errors.New("este agente não configura o RustDesk")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	exe, err := r.Find()
	if err != nil {
		return "", err
	}
	if exe == "" {
		r.clearWindow()
		return "o RustDesk não está instalado; nada a encerrar", nil
	}
	ctx, cancel := context.WithTimeout(ctx, applyBudget)
	defer cancel()
	had := !r.until.IsZero()
	if err := r.closeWindow(ctx, exe); err != nil {
		return "", err
	}
	if !had {
		return "não havia acesso sem aprovação; a senha foi trocada mesmo assim e só o aceite na tela vale", nil
	}
	return "acesso sem aprovação encerrado: a senha foi trocada e só o aceite na tela vale", nil
}

// Tick fecha a janela vencida (o agente chama a cada minuto, fora do check-in). true: fechou.
func (r *RustDesk) Tick(ctx context.Context) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	if r.until.IsZero() || r.until.After(r.now()) {
		return false
	}
	exe, err := r.Find()
	if err != nil || exe == "" {
		r.clearWindow()
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, applyBudget)
	defer cancel()
	return r.closeWindow(ctx, exe) == nil
}

// maxWindow: a janela mais longa (a do job, com folga para relógios diferentes).
const maxWindow = 4*time.Hour + 5*time.Minute

func (r *RustDesk) check(ctx context.Context, cfg protocol.RemoteAccess, via bool) protocol.RemoteAccessState {
	var st protocol.RemoteAccessState
	if err := cfg.Check(); err != nil {
		st.Error = "configuração recusada: " + err.Error()
		return st
	}
	exe, err := r.Find()
	if err != nil {
		st.Error = clip(err.Error())
		return st
	}
	if exe == "" {
		r.clearWindow()
		return st // não instalado
	}
	st.Installed = true
	// A janela vencida fecha antes de tudo (o Tick pode ter falhado).
	if !r.until.IsZero() && !r.until.After(r.now()) {
		if err := r.closeWindow(ctx, exe); err != nil {
			st.Error = clip("fechar o acesso sem aprovação: " + err.Error())
		}
	}
	open := !r.until.IsZero() && r.until.After(r.now())
	server, relay, noUDP, approve := cfg.Server, "", "", approveClick
	if via {
		// Fora da rede: o encontro e o relé pelo relé da nuvem, só TCP (o HAProxy não repassa UDP).
		server, relay, noUDP = cfg.Relay, relayOf(cfg.Relay), "Y"
	}
	if open {
		approve = ""
	}
	want := []struct{ name, value string }{{optServer, server}, {optKey, cfg.Key}, {optRelay, relay}, {optNoUDP, noUDP}, {optApprove, approve}}
	if open {
		want = append(want, struct{ name, value string }{optVerify, verifyPermanent})
	}
	for _, w := range want {
		err := r.ensure(ctx, exe, w.name, w.value)
		if w.name == optServer {
			if cur, e := r.option(ctx, exe, optServer); e == nil && protocol.ValidRustDeskServer(cur) == nil {
				st.Server = cur
			}
		}
		if err != nil && st.Error == "" {
			st.Error = clip(err.Error())
			break
		}
	}
	st.Configured = st.Error == ""
	st.ViaRelay = via && st.Server == cfg.Relay
	if open {
		u := r.until
		st.UnattendedUntil = &u
	}
	out, err := r.run(ctx, exe, "--get-id")
	id := lastLine(out)
	switch {
	case err != nil && st.Error == "":
		st.Error = clip("ler o ID: " + err.Error())
	case protocol.ValidRustDeskID(id):
		st.ID = id
	case st.Error == "":
		st.Error = "o RustDesk ainda não tem ID (o serviço do RustDesk está rodando?)"
	}
	return st
}

// ensure deixa a opção com o valor, lendo antes e conferindo depois.
func (r *RustDesk) ensure(ctx context.Context, exe, name, value string) error {
	cur, err := r.option(ctx, exe, name)
	if err != nil || cur == value {
		return err
	}
	if _, err := r.run(ctx, exe, "--option", name, value); err != nil {
		return err
	}
	if cur, err = r.option(ctx, exe, name); err == nil && cur != value {
		err = fmt.Errorf("o RustDesk não aplicou a opção %s (o serviço do RustDesk está rodando?)", name)
	}
	return err
}

// setPassword define a senha permanente. A saída do RustDesk não traz a senha; o erro também não.
func (r *RustDesk) setPassword(ctx context.Context, exe, password string) error {
	out, err := r.run(ctx, exe, "--password", password)
	if err != nil {
		return errors.New("definir a senha: " + strings.ReplaceAll(err.Error(), password, "***"))
	}
	if lastLine(out) != "Done!" {
		return errors.New("o RustDesk não confirmou a senha: " + clip(strings.ReplaceAll(lastLine(out), password, "***")))
	}
	return nil
}

// closeWindow troca a senha por uma aleatória (que ninguém conhece) e volta ao aceite na tela.
func (r *RustDesk) closeWindow(ctx context.Context, exe string) error {
	gen := r.NewSecret
	if gen == nil {
		gen = randomSecret
	}
	secret, err := gen()
	if err != nil {
		return err
	}
	if err := r.setPassword(ctx, exe, secret); err != nil {
		return err
	}
	if err := r.ensure(ctx, exe, optApprove, approveClick); err != nil {
		return err
	}
	r.clearWindow()
	return nil
}

func (r *RustDesk) clearWindow() {
	if r.until.IsZero() {
		return
	}
	r.until, r.dirty = time.Time{}, true
	r.save()
}

// load lê a janela gravada (uma vez por execução do agente).
func (r *RustDesk) load() {
	if r.loaded {
		return
	}
	r.loaded = true
	if r.Dir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(r.Dir, windowFile))
	if err != nil {
		return
	}
	var w struct {
		Until time.Time `json:"until"`
	}
	if json.Unmarshal(b, &w) == nil && !w.Until.IsZero() {
		r.until, r.dirty = w.Until, true
	}
}

// save grava (ou apaga) a janela.
func (r *RustDesk) save() {
	if r.Dir == "" {
		return
	}
	path := filepath.Join(r.Dir, windowFile)
	if r.until.IsZero() {
		_ = os.Remove(path)
		return
	}
	b, _ := json.Marshal(struct {
		Until time.Time `json:"until"`
	}{r.until})
	tmp := path + ".novo"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// relayOf: o hbbr pelo relé (a porta seguinte à do encontro: 21116 → 21117).
func relayOf(server string) string {
	host, port, ok := strings.Cut(server, ":")
	n := 21116
	if ok {
		if p, err := strconv.Atoi(port); err == nil {
			n = p
		}
	}
	return host + ":" + strconv.Itoa(n+1)
}

func randomSecret() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// option lê uma opção (--option nome).
func (r *RustDesk) option(ctx context.Context, exe, name string) (string, error) {
	out, err := r.run(ctx, exe, "--option", name)
	return lastLine(out), err
}

// run executa e transforma as recusas do RustDesk em erro.
func (r *RustDesk) run(ctx context.Context, exe string, args ...string) (string, error) {
	out, err := r.Run(ctx, exe, args...)
	if err != nil {
		return "", err
	}
	for _, s := range refusals {
		if strings.Contains(out, s) {
			return "", errors.New("o RustDesk recusou: " + s)
		}
	}
	return out, nil
}

// lastLine: a última linha não vazia da saída, sem espaços nas pontas.
func lastLine(out string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	// O limite do servidor é em bytes (256, protocol.maxStateText): um texto de 200 letras
	// com acentos passaria disso, e o servidor descartaria o estado. Corta em 200 bytes,
	// sem partir um caractere.
	const maxBytes = 200
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
