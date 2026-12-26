package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// KindIsolation: um computador foi isolado da rede, ou voltou (docs/isolar.md). Como os
// desaparecidos, sai sempre: é um incidente em andamento, e a TI inteira precisa saber.
const KindIsolation = "isolamento"

// IsolationEndText: como o isolamento terminou, numa frase.
func IsolationEndText(i store.Isolation) string {
	switch i.EndedHow {
	case store.IsolationReleased:
		return "devolvido à rede por " + cmp.Or(i.ReleaseBy, "alguém da TI")
	case store.IsolationExpired:
		return "o prazo acabou, e ele voltou à rede sozinho"
	case store.IsolationLocal:
		return "desfeito no próprio computador, sem a TI pedir"
	case store.IsolationCanceled:
		return "o pedido foi cancelado"
	case store.IsolationFailed:
		return "não ficou isolado: " + cmp.Or(i.Detail, "sem detalhe")
	}
	return ""
}

// isolations: quem foi isolado e quem voltou, uma mensagem por passada para cada coisa.
func (w *Watcher) isolations(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.Isolations(ctx, store.IsolationFilter{Since: now.Add(-deviceRecent)})
	if err != nil {
		return nil, fmt.Errorf("isolamentos da rede: %w", err)
	}
	type event struct {
		store.Isolation
		end bool
	}
	var events []event
	var keys []string
	for _, i := range list {
		if i.SeenAt != nil && i.EndedAt == nil { // o que já terminou conta só o fim
			events, keys = append(events, event{i, false}), append(keys, fmt.Sprintf("isolamento:%d:inicio", i.ID))
		}
		if i.EndedAt != nil && i.EndedHow != store.IsolationCanceled {
			events, keys = append(events, event{i, true}), append(keys, fmt.Sprintf("isolamento:%d:fim", i.ID))
		}
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, end := range []bool{false, true} {
		var mk, who []string
		var b strings.Builder
		card := Card{Icon: "🚧", Title: "Isolamento de rede", Path: "/painel/seguranca"}
		alarm := !end
		for _, k := range idx {
			e := events[k]
			if e.end != end {
				continue
			}
			name := cmp.Or(names[e.MachineID], short(e.MachineID))
			mk, who = append(mk, keys[k]), append(who, name)
			if len(who) > maxListed {
				continue
			}
			if end {
				outcome := IsolationEndText(e.Isolation)
				fmt.Fprintf(&b, "\n- %s · %s · %s", name, stamp(*e.EndedAt), outcome)
				icon := "💻"
				if e.EndedHow == store.IsolationLocal || e.EndedHow == store.IsolationFailed {
					alarm, icon = true, "⚠️"
				}
				card.Lines = append(card.Lines, Line{Icon: icon, Label: name, Text: outcome, At: *e.EndedAt})
				continue
			}
			fmt.Fprintf(&b, "\n- %s · até %s · pedido por %s", name, stamp(e.Until), cmp.Or(e.RequestedBy, "ninguém deste servidor (a máquina informou)"))
			request := "Pedido por " + e.RequestedBy
			if e.RequestedBy == "" {
				request = "Informado pelo computador, sem pedido deste servidor"
			}
			card.Lines = append(card.Lines, Line{Icon: "💻", Label: name, Text: request})
			if e.Proven {
				card.Lines = append(card.Lines, Line{Continuation: true, Icon: "🔒", Label: "Bloqueio confirmado"})
			} else {
				card.Lines = append(card.Lines, Line{Continuation: true, Icon: "⚠️", Label: "Bloqueio não confirmado", Text: "Confira no computador."})
			}
			if e.Reason != "" {
				reason := strings.Join(strings.Fields(e.Reason), " ")
				b.WriteString(" · " + reason)
				card.Lines = append(card.Lines, Line{Continuation: true, Label: "Motivo", Text: reason})
			}
			card.Lines = append(card.Lines, Line{Continuation: true, Icon: "🕒", Label: "Prazo do isolamento", At: e.Until})
			if !e.Proven {
				b.WriteString(" · ATENÇÃO: o bloqueio não foi confirmado, confira na máquina")
			}
		}
		if len(who) == 0 {
			continue
		}
		b.WriteString(more(len(who)))
		card.More = max(0, len(who)-maxListed)
		head, subject, tail := "Computador isolado da rede:\n", "🚧 %s isolado da rede", "\n\nEle só fala com o patchd e com o DNS. O terminal, o diagnóstico e as perguntas continuam funcionando pelo painel."
		one := who[0]
		if len(who) > 1 {
			one = fmt.Sprintf("%d computadores:", len(who))
			card.Summary = fmt.Sprintf("%d computadores", len(who))
		}
		if end {
			card.Title = "Fim do isolamento de rede"
			if alarm {
				card.Icon = "🚨"
			}
			head, subject, tail = "Isolamento da rede encerrado:\n", "🚧 %s fim do isolamento da rede", ""
			if len(who) == 1 {
				subject = "🚧 %s: fim do isolamento da rede"
			}
		} else {
			card.Hint = "Durante o isolamento, só há comunicação com o PatchD e o DNS. O terminal, o diagnóstico e as perguntas continuam disponíveis no painel."
		}
		if len(who) == 1 {
			e := events[idxOf(keys, mk[0])]
			card.Path = "/painel/maquinas/" + e.MachineID + "?aba=seguranca"
			if e.EndedHow == store.IsolationFailed {
				card.Title = "Falha no isolamento de rede"
			}
		}
		body := head + b.String() + tail + w.link(card.Path)
		out = append(out, message{kind: KindIsolation, subject: fmt.Sprintf(subject, one), body: body, keys: mk, urgent: alarm, card: card})
	}
	return out, nil
}

func idxOf(l []string, s string) int {
	for i, x := range l {
		if x == s {
			return i
		}
	}
	return 0
}
