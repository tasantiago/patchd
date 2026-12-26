package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/telegram"
)

// formatAlert reserva o rodapé antes de incluir ocorrências. Mesmo em uma pane
// grande, a orientação e o atalho do painel continuam no fim do aviso.
func formatAlert(card alerts.Card, publicURL string, loc *time.Location) telegram.HTML {
	if loc == nil {
		loc = time.Local
	}
	header := telegram.Fmt("%s <b>%s</b>", card.Icon, alertText(card.Title, 120))
	if card.Summary != "" {
		header += "\n" + telegram.Plain(alertText(card.Summary, 300))
	}
	var footer telegram.HTML
	if card.Hint != "" {
		footer = "\n\n💡 " + telegram.I(alertText(card.Hint, 360))
	}
	if base, err := jobs.NormalizeServerURL(publicURL); err == nil && strings.HasPrefix(card.Path, "/painel/") {
		footer += "\n\n🔗 " + telegram.Link(base+card.Path, "Ver no painel")
	}

	visible := func(h telegram.HTML) int { return utf8.RuneCountInString(telegram.StripHTML(h)) }
	// Espaço para a contagem das ocorrências omitidas e as quebras de linha.
	left := telegram.MaxText - visible(header) - visible(footer) - 48
	parts := []telegram.HTML{header}
	more := card.More
	for i := 0; i < len(card.Lines); {
		group := formatAlertLine(card.Lines[i], loc)
		i++
		for i < len(card.Lines) && card.Lines[i].Continuation {
			group += "\n" + formatAlertLine(card.Lines[i], loc)
			i++
		}
		size := visible(group) + 2
		if size > left {
			left = 0
			more++
			continue
		}
		left -= size
		parts = append(parts, group)
	}
	if more > 0 {
		parts = append(parts, telegram.Fmt("<i>… e mais %d</i>", more))
	}
	return telegram.Join(parts, "\n\n") + footer
}

func alertText(s string, limit int) string {
	return telegram.ClipTo(strings.Join(strings.Fields(s), " "), limit)
}

func formatAlertLine(l alerts.Line, loc *time.Location) telegram.HTML {
	var fields []telegram.HTML
	if l.Label != "" {
		fields = append(fields, telegram.B(alertText(l.Label, 160)))
	}
	if l.Code != "" {
		fields = append(fields, telegram.Code(alertText(l.Code, 160)))
	}
	if l.Text != "" {
		fields = append(fields, telegram.Plain(alertText(l.Text, 300)))
	}
	if !l.At.IsZero() {
		when := l.At.In(loc).Format("02/01 15:04")
		if l.TimeLabel != "" {
			when = l.TimeLabel + " " + when
		}
		fields = append(fields, telegram.Plain(when))
	}
	line := telegram.Join(fields, " · ")
	if l.Icon != "" {
		line = telegram.Plain(l.Icon) + " " + line
	}
	if l.Detail != "" {
		line += "\n" + telegram.Plain(alertText(l.Detail, 420))
	}
	return line
}
