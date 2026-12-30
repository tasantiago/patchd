package alerts

import (
	"context"
	"fmt"
	"time"
)

// Card mantém o conteúdo do aviso independente do HTML do Telegram e do texto do e-mail.
// Path é uma rota do painel. O canal decide se há uma URL pública para ela.
type Card struct {
	Icon, Title, Summary, Hint, Path string
	Lines                            []Line
	More                             int   // ocorrências além do limite do coletor
	Campaign                         int64 // a campanha do aviso: o canal põe o botão que a abre no robô
}

// Line agrupa os dados de uma ocorrência. At é formatado no fuso do canal.
type Line struct {
	Icon, Label, Code, Text string
	At                      time.Time
	TimeLabel, Detail       string
	Continuation            bool // pertence à ocorrência da linha anterior
}

// CardSender permite que o canal apresente os dados sem interpretar o e-mail.
type CardSender interface {
	SendCard(ctx context.Context, card Card, publicURL string, urgent bool) error
}

func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
