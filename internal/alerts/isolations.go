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
				fmt.Fprintf(&b, "\n- %s · %s · %s", name, stamp(*e.EndedAt), IsolationEndText(e.Isolation))
				alarm = alarm || e.EndedHow == store.IsolationLocal || e.EndedHow == store.IsolationFailed
				continue
			}
			fmt.Fprintf(&b, "\n- %s · até %s · pedido por %s", name, stamp(e.Until), cmp.Or(e.RequestedBy, "ninguém deste servidor (a máquina informou)"))
			if e.Reason != "" {
				b.WriteString(" · " + strings.Join(strings.Fields(e.Reason), " "))
			}
			if !e.Proven {
				b.WriteString(" · ATENÇÃO: o bloqueio não foi confirmado, confira na máquina")
			}
		}
		if len(who) == 0 {
			continue
		}
		b.WriteString(more(len(who)))
		head, subject, tail := "Computador isolado da rede:\n", "🚧 %s isolado da rede", "\n\nEle só fala com o patchd e com o DNS. O terminal, o diagnóstico e as perguntas continuam funcionando pelo painel."
		one := who[0]
		if len(who) > 1 {
			one = fmt.Sprintf("%d computadores:", len(who))
		}
		if end {
			head, subject, tail = "Isolamento da rede encerrado:\n", "🚧 %s fim do isolamento da rede", ""
			if len(who) == 1 {
				subject = "🚧 %s: fim do isolamento da rede"
			}
		}
		body := head + b.String() + tail
		if len(who) == 1 {
			body += w.link("/painel/maquinas/" + events[idxOf(keys, mk[0])].MachineID + "?aba=seguranca")
		} else {
			body += w.link("/painel/seguranca")
		}
		out = append(out, message{kind: KindIsolation, subject: fmt.Sprintf(subject, one), body: body, keys: mk, urgent: alarm})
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
