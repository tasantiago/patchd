package api

import (
	"strings"

	"github.com/tasantiago/patchd/internal/telegram"
)

// A apresentação das mensagens do robô (o HTML do Telegram; o que vem de fora passa sempre
// pelo escape do pacote telegram).

// tgCard: a ação (a primeira linha do rótulo em negrito; as outras, como vieram) e o que
// aconteceu com ela.
func tgCard(label string, status telegram.HTML) telegram.HTML {
	head, rest, _ := strings.Cut(label, "\n")
	card := telegram.B(head)
	if rest != "" {
		card += "\n" + telegram.Plain(rest)
	}
	if status == "" {
		return card
	}
	return card + "\n\n" + status
}

// tgOutcome: o resultado de uma ação com o sinal na frente: ✅ feito, ⚠️ não feito, ℹ️ nada a
// fazer (já estava).
func tgOutcome(s string) telegram.HTML {
	low := strings.ToLower(s)
	switch {
	case strings.HasPrefix(low, "já estava"):
		return "ℹ️ " + telegram.Plain(s)
	case strings.Contains(low, "nada foi") || strings.Contains(low, "nada mudou") || strings.Contains(low, "nada novo") ||
		strings.HasPrefix(low, "não ") || strings.HasPrefix(low, "erro") || strings.HasPrefix(low, "sem a ") ||
		strings.HasPrefix(low, "ação desconhecida") || strings.HasPrefix(low, "a máquina foi aposentada") ||
		strings.HasPrefix(low, "aviso inválido") || strings.HasPrefix(low, "a auditoria não gravou"):
		return "⚠️ " + telegram.Plain(s)
	}
	return "✅ " + telegram.Plain(s)
}

// tgWarn e tgHint: o aviso de que algo não andou e a instrução do próximo passo (em itálico).
func tgWarn(s string) telegram.HTML { return "⚠️ " + telegram.Plain(s) }
func tgHint(s string) telegram.HTML { return telegram.I(s) }
