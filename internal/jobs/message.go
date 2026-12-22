package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TypeMessage (docs/mensagem.md): um recado da TI na tela de quem está no computador. Só texto:
// sem link que se clica, sem botão que faz algo, sem resposta. O título é fixo no agente.
const TypeMessage = "mensagem"

const (
	MinMessage = 3
	MaxMessage = 500
)

// MessageParams: o recado.
type MessageParams struct {
	Text string `json:"text"`
	By   string `json:"by"` // quem mandou, mostrado junto
}

// Validate confere os textos.
func (p MessageParams) Validate() error {
	n := utf8.RuneCountInString(p.Text)
	switch {
	case !utf8.ValidString(p.Text) || !utf8.ValidString(p.By):
		return errors.New("mensagem: texto inválido")
	case n < MinMessage || n > MaxMessage || strings.TrimSpace(p.Text) != p.Text:
		return fmt.Errorf("mensagem: use de %d a %d caracteres", MinMessage, MaxMessage)
	case p.By == "" || utf8.RuneCountInString(p.By) > 100:
		return errors.New("mensagem: falta quem mandou")
	}
	for i, s := range []string{p.Text, p.By} {
		if strings.ContainsFunc(s, func(r rune) bool {
			return (r != '\n' || i == 1) && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar)
		}) {
			return errors.New("mensagem: o texto tem caractere de controle ou inválido")
		}
	}
	return nil
}

// ParseMessageParams lê e confere.
func ParseMessageParams(raw json.RawMessage) (MessageParams, error) {
	var p MessageParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros da mensagem ilegíveis: %w", err)
	}
	return p, p.Validate()
}
