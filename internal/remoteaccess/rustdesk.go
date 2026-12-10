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
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// As opções do RustDesk que o agente mantém (os nomes são os do próprio RustDesk).
const (
	optServer  = "custom-rendezvous-server"
	optKey     = "key"
	optApprove = "approve-mode"
	// approveClick: só aceitando na tela; a senha não abre conexão nenhuma.
	approveClick = "click"
)

// DefaultRecheck: com a mesma configuração e tudo certo, a próxima conferência.
const DefaultRecheck = 6 * time.Hour

// applyBudget: o tempo máximo de uma conferência inteira (o check-in espera por ela).
const applyBudget = 2 * time.Minute

// As respostas do RustDesk que são recusa, não valor.
var refusals = []string{"Installation and administrative privileges required!", "Settings are disabled!"}

// RustDesk mantém a configuração do cliente e o estado que vai para o servidor.
type RustDesk struct {
	// Find devolve o caminho do executável do RustDesk instalado ("" se não está instalado).
	Find func() (string, error)
	// Run executa o RustDesk com os argumentos e devolve a saída padrão.
	Run     func(ctx context.Context, exe string, args ...string) (string, error)
	Now     func() time.Time
	Recheck time.Duration

	mu    sync.Mutex
	cfg   protocol.RemoteAccess
	state *protocol.RemoteAccessState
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
	return &s
}

// Apply confere e ajusta o RustDesk para a configuração do check-in. nil: o servidor não
// tem o RustDesk configurado; o agente não mexe no RustDesk e para de informar o estado.
func (r *RustDesk) Apply(ctx context.Context, cfg *protocol.RemoteAccess) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cfg == nil {
		r.state, r.cfg = nil, protocol.RemoteAccess{}
		return
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	recheck := r.Recheck
	if recheck <= 0 {
		recheck = DefaultRecheck
	}
	if s := r.state; s != nil && r.cfg == *cfg && s.Configured && s.ID != "" && now().Sub(s.CheckedAt) < recheck {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, applyBudget)
	defer cancel()
	st := r.check(ctx, *cfg)
	st.CheckedAt = now().UTC()
	r.cfg, r.state = *cfg, &st
}

func (r *RustDesk) check(ctx context.Context, cfg protocol.RemoteAccess) protocol.RemoteAccessState {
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
		return st // não instalado
	}
	st.Installed = true
	want := []struct{ name, value string }{{optServer, cfg.Server}, {optKey, cfg.Key}, {optApprove, approveClick}}
	for _, w := range want {
		cur, err := r.option(ctx, exe, w.name)
		if err == nil && cur != w.value {
			if _, err = r.run(ctx, exe, "--option", w.name, w.value); err == nil {
				if cur, err = r.option(ctx, exe, w.name); err == nil && cur != w.value {
					err = fmt.Errorf("o RustDesk não aplicou a opção %s (o serviço do RustDesk está rodando?)", w.name)
				}
			}
		}
		if w.name == optServer {
			if protocol.ValidRustDeskServer(cur) == nil {
				st.Server = cur
			}
		}
		if err != nil {
			st.Error = clip(err.Error())
			break
		}
	}
	st.Configured = st.Error == ""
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
	if r := []rune(s); len(r) > 200 {
		return string(r[:199]) + "…"
	}
	return s
}
