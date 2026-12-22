package protocol

import (
	"errors"
	"fmt"
	"time"
)

// Avisos da TI (docs/avisos.md): um texto curto que a Central mostra a quem usa o computador ("a
// internet do prédio caiu, volta às 14h"), para a pessoa saber que a TI já sabe.
const (
	// SelfServiceNoticesPath: só os avisos de agora desta máquina: a Central pergunta mais vezes
	// do que pela loja inteira.
	SelfServiceNoticesPath = "/api/v1/agent/selfservice/notices"
	MinNoticeText          = 5
	MaxNoticeText          = 300
	MaxNotices             = 5 // de uma vez, por máquina

	NoticeInfo = "info"
	NoticeWarn = "atencao" // algo fora do ar
)

// SelfServiceNotice é um aviso.
type SelfServiceNotice struct {
	ID    int64     `json:"id"`
	Text  string    `json:"text"`
	Level string    `json:"level"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
}

// SelfServiceNotices é a resposta de SelfServiceNoticesPath.
type SelfServiceNotices struct {
	Notices []SelfServiceNotice `json:"notices"`
}

// CheckNotice confere o texto (já arrumado por CleanText) e o nível.
func CheckNotice(text, level string) error {
	if level != NoticeInfo && level != NoticeWarn {
		return errors.New("escolha o tipo do aviso")
	}
	if err := CheckSuggestionText(text, MinNoticeText, MaxNoticeText, true); err != nil {
		return fmt.Errorf("o texto: %w", err)
	}
	return nil
}
