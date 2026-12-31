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

// TypeScreen (docs/tela-remota.md): a Tela remota do patchd. O agente pergunta a quem está
// na máquina se aceita e, com o sim, manda a tela para o servidor e aplica os cliques e as
// teclas do admin (no modo controlar) até o fim da sessão.
const TypeScreen = "tela"

// Os modos da sessão.
const (
	ScreenView    = "ver"
	ScreenControl = "controlar"
)

// ScreenDurations: as durações oferecidas (minutos).
var ScreenDurations = []int{15, 30, 60}

// ScreenWidths: as larguras do quadro oferecidas (0: a da tela, até 1920).
var ScreenWidths = []int{1024, 1280, 1600, 0}

// ScreenTTL: o pedido que a máquina não pega nesse tempo expira (o menor prazo de job; o admin não fica esperando
// uma tela que só vai abrir horas depois).
const ScreenTTL = 10 * time.Minute

// MaxScreenSession: a sessão mais longa.
const MaxScreenSession = 60 * time.Minute

var screenSessionPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ScreenParams: a sessão.
type ScreenParams struct {
	Session string    `json:"session"`
	Mode    string    `json:"mode"`
	Until   time.Time `json:"until"`
	// By e Reason aparecem na pergunta na tela: quem pede e por quê.
	By     string `json:"by"`
	Reason string `json:"reason"`
	// Width: a largura máxima do quadro (0: a da tela, até 1920).
	Width int `json:"width,omitempty"`
	// NoAsk: com esta conta na tela, o computador não pergunta (docs/tela-remota.md, seção 13). Só vai a quem anuncia protocol.CapabilityScreenNoAsk:
	// o agente anterior recusa o campo que não conhece.
	NoAsk string `json:"no_ask,omitempty"`
}

// ParseScreenParams lê e confere (sem o relógio: o prazo é do agente, CheckWindow).
func ParseScreenParams(raw json.RawMessage) (ScreenParams, error) {
	var p ScreenParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros da tela ilegíveis: %w", err)
	}
	return p, p.Validate()
}

func screenText(s string, maxLen int) bool {
	n := utf8.RuneCountInString(s)
	return n > 0 && n <= maxLen && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Validate confere os campos.
func (p ScreenParams) Validate() error {
	switch {
	case !screenSessionPattern.MatchString(p.Session):
		return errors.New("sessão da tela inválida")
	case p.Mode != ScreenView && p.Mode != ScreenControl:
		return fmt.Errorf("modo %q desconhecido (ver ou controlar)", p.Mode)
	case p.Until.IsZero():
		return errors.New("sessão da tela sem prazo")
	case !screenText(p.By, 200):
		return errors.New("quem pede a tela: de 1 a 200 caracteres, sem controle")
	case !screenText(p.Reason, 200):
		return errors.New("motivo da tela: de 1 a 200 caracteres, sem controle")
	case p.NoAsk != "" && !screenText(p.NoAsk, 256):
		return errors.New("conta da exceção: até 256 caracteres, sem controle")
	case p.Width != 0 && !slices.Contains(ScreenWidths, p.Width):
		return fmt.Errorf("largura %d fora das oferecidas", p.Width)
	}
	return nil
}

// CheckWindow confere o prazo contra o relógio de quem executa.
func (p ScreenParams) CheckWindow(now time.Time) error {
	switch {
	case !p.Until.After(now):
		return fmt.Errorf("a sessão já terminou (%s)", p.Until.UTC().Format(time.RFC3339))
	case p.Until.Sub(now) > MaxScreenSession+5*time.Minute:
		return fmt.Errorf("sessão de mais de %s", MaxScreenSession)
	}
	return nil
}
