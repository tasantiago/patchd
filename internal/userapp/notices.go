package userapp

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os avisos da TI (docs/avisos.md): no topo de todas as abas enquanto valem, e um balão quando
// aparece um novo.

type itNotice struct {
	Text, When, Until, Class string
	System                   bool // a queda de um sistema: a aba Sistemas já conta
}

func (a *App) noticeViews(l []protocol.SelfServiceNotice) []itNotice {
	var out []itNotice
	now := a.now()
	for _, n := range l {
		if !now.Before(n.Until) {
			continue
		}
		v := itNotice{Text: n.Text, When: n.At.In(a.loc()).Format("02/01 15:04"), Until: n.Until.In(a.loc()).Format("02/01 15:04"), Class: "andamento"}
		if n.Level == protocol.NoticeWarn {
			v.Class = "atencao"
		}
		if n.ID >= protocol.SystemNoticeBase { // a queda de um sistema acaba quando ele volta, e não numa hora marcada
			v.Until, v.System = "", true
		}
		out = append(out, v)
	}
	return out
}

// noticesOff: de quanto em quanto tempo tentar de novo quando o agente ou o servidor não tem os
// avisos (versão anterior).
const noticesOff = 4 * time.Hour

// WatchNotices pergunta pelos avisos da TI a cada every e manda cada um ao balão, uma vez. A
// pergunta é leve; a loja inteira só é conferida de tempos em tempos (Watch).
func (a *App) WatchNotices(ctx context.Context, first, every time.Duration, out chan<- Notice) {
	said := map[int64]bool{}
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		resp, err := a.Call(cctx, localapi.Request{Op: localapi.OpNotices})
		cancel()
		if err != nil {
			continue
		}
		if !resp.OK {
			if resp.Code == localapi.CodeOff || resp.Code == localapi.CodeInvalid {
				wait = max(every, noticesOff)
			}
			continue
		}
		for _, n := range resp.Notices {
			if said[n.ID] || !a.now().Before(n.Until) {
				continue
			}
			select {
			case out <- Notice{IT: &n}:
				said[n.ID] = true
			case <-ctx.Done():
				return
			case <-time.After(time.Minute): // o ícone não leu: fica para a próxima
			}
		}
	}
}
