package protocol

import (
	"errors"
	"fmt"
	"slices"
)

// "Como fazer" (docs/como-fazer.md): guias curtos que a TI escreve e quem usa o computador pesquisa
// na Central, antes de pedir ajuda. O texto é simples (sem HTML); os endereços https viram links.
const (
	SelfServiceGuidesPath    = "/api/v1/agent/selfservice/guides"
	SelfServiceGuideVotePath = "/api/v1/agent/selfservice/guides/vote"
	MinGuideTitle            = 4
	MaxGuideTitle            = 80
	MinGuideText             = 20
	MaxGuideText             = 2000
	MaxGuides                = 200 // todos cabem numa resposta
	SelfServiceGuideVoted    = "guia-avaliado"
)

// SelfServiceGuide é um guia. Voted: a pessoa já disse se ajudou ("sim", "nao" ou vazio).
type SelfServiceGuide struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Category string `json:"category"`
	Voted    string `json:"voted,omitempty"`
}

// SelfServiceGuides é a resposta de SelfServiceGuidesPath.
type SelfServiceGuides struct {
	Guides []SelfServiceGuide `json:"guides"`
}

// SelfServiceGuideVote: a pessoa diz se o guia ajudou.
type SelfServiceGuideVote struct {
	SelfServiceUser
	ID     int64 `json:"id"`
	Helped bool  `json:"helped"`
}

// Check confere o usuário e o guia.
func (v SelfServiceGuideVote) Check() error {
	if err := v.SelfServiceUser.Check(); err != nil {
		return err
	}
	if v.ID <= 0 {
		return errors.New("guia inválido")
	}
	return nil
}

// CheckGuide confere o guia (já arrumado por CleanSuggestion).
func CheckGuide(title, text, category string) error {
	if err := CheckSuggestionText(title, MinGuideTitle, MaxGuideTitle, false); err != nil {
		return fmt.Errorf("o título: %w", err)
	}
	if err := CheckSuggestionText(text, MinGuideText, MaxGuideText, true); err != nil {
		return fmt.Errorf("o texto: %w", err)
	}
	if !slices.ContainsFunc(HelpCategories, func(c struct{ ID, Label string }) bool { return c.ID == category }) {
		return errors.New("escolha o assunto")
	}
	return nil
}
