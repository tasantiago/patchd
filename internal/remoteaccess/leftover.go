// Package remoteaccess guarda o único resto do RustDesk no agente: o patchd não configura mais
// o RustDesk (o acesso remoto agora é a Tela remota, docs/tela-remota.md), mas um agente
// anterior pode ter deixado aberta a janela da senha temporária (o RustDesk aceitando conexão
// pela senha, sem o aceite na tela). Quem a fechava no prazo era esse agente; o novo fecha na
// hora em que sobe: troca a senha por uma aleatória, que ninguém conhece, volta ao aceite na
// tela e apaga o registro. O resto da configuração do RustDesk fica como está, e o programa,
// instalado (desinstalar é como qualquer programa: Central, campanha ou padronização).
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
	"strings"
	"time"
)

// windowFile: o registro da janela da senha temporária que o agente anterior gravava na pasta
// de dados.
const windowFile = "rustdesk-janela.json"

const (
	optApprove   = "approve-mode"
	approveClick = "click" // só aceitando na tela; a senha não abre conexão nenhuma
	budget       = 2 * time.Minute
)

// As respostas do RustDesk que são recusa, não valor.
var refusals = []string{"Installation and administrative privileges required!", "Settings are disabled!",
	"Changing permanent password is disabled!"}

// Leftover fecha a janela da senha temporária deixada por um agente anterior.
type Leftover struct {
	// Find devolve o caminho do executável do RustDesk instalado ("" se não está instalado).
	Find func() (string, error)
	// Run executa o RustDesk com os argumentos e devolve a saída padrão.
	Run func(ctx context.Context, exe string, args ...string) (string, error)
	// Dir: a pasta de dados do agente, onde fica o registro da janela.
	Dir string
	// NewSecret: a senha aleatória que fecha a janela. nil: crypto/rand.
	NewSecret func() (string, error)
}

// Pending: há uma janela registrada (aberta, ou vencida sem ter sido fechada).
func (l *Leftover) Pending() bool {
	if l == nil || l.Dir == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(l.Dir, windowFile))
	if err != nil {
		return false
	}
	var w struct {
		Until time.Time `json:"until"`
	}
	return json.Unmarshal(b, &w) == nil && !w.Until.IsZero()
}

// Close fecha a janela registrada, mesmo antes do prazo (sem o servidor, ninguém mais a
// acompanha): troca a senha, volta ao aceite na tela e apaga o registro. true: fechou agora.
// Sem registro, nada; RustDesk desinstalado, só apaga o registro. Com erro, o registro fica e
// quem chamou tenta de novo.
func (l *Leftover) Close(ctx context.Context) (bool, error) {
	if !l.Pending() {
		return false, nil
	}
	exe, err := l.Find()
	if err != nil {
		return false, err
	}
	if exe == "" {
		return false, l.forget()
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	gen := l.NewSecret
	if gen == nil {
		gen = randomSecret
	}
	secret, err := gen()
	if err != nil {
		return false, err
	}
	out, err := l.run(ctx, exe, "--password", secret)
	if err != nil {
		return false, errors.New("trocar a senha: " + strings.ReplaceAll(err.Error(), secret, "***"))
	}
	if lastLine(out) != "Done!" {
		return false, errors.New("o RustDesk não confirmou a troca da senha")
	}
	if err := l.ensure(ctx, exe, optApprove, approveClick); err != nil {
		return false, err
	}
	return true, l.forget()
}

func (l *Leftover) forget() error {
	err := os.Remove(filepath.Join(l.Dir, windowFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ensure grava a opção e confere que ficou.
func (l *Leftover) ensure(ctx context.Context, exe, name, value string) error {
	cur, err := l.option(ctx, exe, name)
	if err != nil || cur == value {
		return err
	}
	if _, err := l.run(ctx, exe, "--option", name, value); err != nil {
		return err
	}
	if cur, err = l.option(ctx, exe, name); err == nil && cur != value {
		err = fmt.Errorf("o RustDesk não aplicou a opção %s (o serviço do RustDesk está rodando?)", name)
	}
	return err
}

func (l *Leftover) option(ctx context.Context, exe, name string) (string, error) {
	out, err := l.run(ctx, exe, "--option", name)
	return lastLine(out), err
}

// run executa e transforma as recusas do RustDesk em erro.
func (l *Leftover) run(ctx context.Context, exe string, args ...string) (string, error) {
	out, err := l.Run(ctx, exe, args...)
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
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

func randomSecret() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
