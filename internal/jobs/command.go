package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// TypeCommand (docs/terminal.md): o terminal do administrador. Um comando, digitado no
// painel por um admin com a sessão aberta (motivo obrigatório), roda na máquina com a conta
// do agente (SYSTEM ou root), sem entrada pelo teclado, com tempo máximo e saída limitada.
// Tudo fica registrado: quem, quando, o texto exato, o código de saída e a saída.
const TypeCommand = "comando"

// Os interpretadores do terminal.
const (
	ShellPowerShell = "powershell"
	ShellCmd        = "cmd"
	ShellBash       = "bash"
)

// CommandShells: os interpretadores, na ordem da tela.
var CommandShells = []string{ShellPowerShell, ShellCmd, ShellBash}

// Limites do comando.
const (
	MaxCommandLen         = 4000
	MinCommandTimeout     = 5
	MaxCommandTimeout     = 600
	DefaultCommandTimeout = 60
	// MaxCommandOutput: o fim da saída que o agente manda e o servidor guarda (64 KiB).
	MaxCommandOutput = 64 << 10
	// CommandTTL: o comando que a máquina não pega nesse tempo expira (ela está desligada
	// ou fora do canal): um comando velho não roda de surpresa horas depois.
	CommandTTL = 10 * time.Minute
)

// CommandParams: o comando.
type CommandParams struct {
	Shell      string `json:"shell"`
	Command    string `json:"command"`
	TimeoutSec int    `json:"timeout_sec"`
	// Consent (terminal pelo Telegram): a permissão (TerminalAskParams.Session) que o usuário
	// da máquina deu na tela. Com ela, o agente só roda se a permissão foi dada nele e ainda
	// vale; vazio: o terminal do painel, sem pergunta.
	Consent string `json:"consent,omitempty"`
}

// Timeout: o tempo máximo como duração.
func (p CommandParams) Timeout() time.Duration { return time.Duration(p.TimeoutSec) * time.Second }

// ParseCommandParams lê e confere o comando.
func ParseCommandParams(raw json.RawMessage) (CommandParams, error) {
	var p CommandParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do comando ilegíveis: %w", err)
	}
	return p, p.Validate()
}

// Validate confere o comando: uma linha, sem caracteres de controle.
func (p CommandParams) Validate() error {
	switch {
	case !slices.Contains(CommandShells, p.Shell):
		return fmt.Errorf("interpretador desconhecido %q (powershell, cmd ou bash)", p.Shell)
	case strings.TrimSpace(p.Command) == "":
		return errors.New("o comando está vazio")
	case len(p.Command) > MaxCommandLen:
		return fmt.Errorf("o comando tem até %d bytes", MaxCommandLen)
	case !utf8.ValidString(p.Command) || strings.ContainsFunc(p.Command, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }):
		return errors.New("o comando é uma linha só, sem caracteres de controle")
	case p.TimeoutSec < MinCommandTimeout || p.TimeoutSec > MaxCommandTimeout:
		return fmt.Errorf("o tempo máximo fica entre %d e %d segundos", MinCommandTimeout, MaxCommandTimeout)
	case p.Consent != "" && !askSessionPattern.MatchString(p.Consent):
		return errors.New("permissão do usuário inválida")
	}
	return nil
}

// TypeTerminalAsk (docs/terminal.md, "Pelo Telegram, com a permissão do usuário"): o
// agente pergunta, na tela de quem está logado, se o suporte pode rodar comandos na máquina
// até Until. Com o sim, guarda a permissão (Session) e o resultado diz quem permitiu; os
// comandos que trazem essa permissão (CommandParams.Consent) rodam até Until. Com o não, sem
// resposta ou sem ninguém logado, o job falha e nada roda.
const TypeTerminalAsk = "terminal-pergunta"

// Limites da permissão.
const (
	// TerminalAskFor: quanto a permissão vale (o robô pede de novo depois disso).
	TerminalAskFor = 15 * time.Minute
	// TerminalAskTTL: o pedido que a máquina não pega nesse tempo expira (o menor prazo de job).
	TerminalAskTTL = MinTTL
	// MaxTerminalAsk: a janela mais longa que o agente aceita.
	MaxTerminalAsk = 30 * time.Minute
)

var askSessionPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// TerminalAskParams: o pedido.
type TerminalAskParams struct {
	Session string    `json:"session"`
	Until   time.Time `json:"until"`
	// By e Reason aparecem na pergunta na tela: quem pede e por quê.
	By     string `json:"by"`
	Reason string `json:"reason"`
}

// ParseTerminalAskParams lê e confere (sem o relógio: o prazo é do agente, CheckWindow).
func ParseTerminalAskParams(raw json.RawMessage) (TerminalAskParams, error) {
	var p TerminalAskParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do pedido do terminal ilegíveis: %w", err)
	}
	return p, p.Validate()
}

// Validate confere os campos.
func (p TerminalAskParams) Validate() error {
	switch {
	case !askSessionPattern.MatchString(p.Session):
		return errors.New("permissão do terminal inválida")
	case p.Until.IsZero():
		return errors.New("permissão do terminal sem prazo")
	case !screenText(p.By, 200):
		return errors.New("quem pede o terminal: de 1 a 200 caracteres, sem controle")
	case !screenText(p.Reason, 200):
		return errors.New("motivo do terminal: de 1 a 200 caracteres, sem controle")
	}
	return nil
}

// CheckWindow confere o prazo contra o relógio de quem executa.
func (p TerminalAskParams) CheckWindow(now time.Time) error {
	switch {
	case !p.Until.After(now):
		return fmt.Errorf("o prazo pedido já passou (%s)", p.Until.UTC().Format(time.RFC3339))
	case p.Until.Sub(now) > MaxTerminalAsk+5*time.Minute:
		return fmt.Errorf("permissão de mais de %s", MaxTerminalAsk)
	}
	return nil
}
