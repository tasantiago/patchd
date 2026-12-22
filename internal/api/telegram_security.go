package api

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// A segurança dos dispositivos pelo robô (docs/telegram.md): /seguranca mostra o parque;
// /seguranca NOME, um computador, com os botões das correções que ele aceita. Ver é só leitura,
// sem código; corrigir pede confirmação e código, como as outras ações.

const (
	tgSecurity       = "seguranca" // o botão "Segurança" do detalhe da máquina
	tgSecurityChecks = 6
	tgSecurityEvents = 8
)

func levelIcon(l posture.Level) string {
	return map[posture.Level]string{posture.Bad: "🔴", posture.Warn: "🟡", posture.OK: "🟢", posture.Unknown: "⚪"}[l]
}

// tgSecurityCommand: /seguranca [NOME].
func (a *api) tgSecurityCommand(ctx context.Context, c *telegram.Client, chat int64, q string) {
	if strings.TrimSpace(q) == "" {
		a.tgFleetSecurity(ctx, c, chat)
		return
	}
	a.tgPickMachine(ctx, c, chat, "/seguranca", q, tgSecurity, func(e equip) { a.tgMachineSecurity(ctx, c, chat, e.ID) })
}

// tgFleetSecurity: o resumo do parque.
func (a *api) tgFleetSecurity(ctx context.Context, c *telegram.Client, chat int64) {
	all, err := a.fleetPosture(ctx)
	var ev []store.PostureEvent
	if err == nil {
		ev, err = a.store.PostureEvents(ctx, store.PostureEventFilter{Since: a.now().Add(-24 * time.Hour), Worse: true, Limit: 200})
	}
	if err != nil {
		a.logger.Error("Telegram: segurança do parque", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler a segurança do parque agora; tente de novo em instantes."), nil)
		return
	}
	names, count, bad := map[string]string{}, map[posture.Level]int{}, map[string]int{}
	known := 0
	for _, m := range all {
		names[m.E.ID] = machineTitle(m.E)
		if !m.Has {
			continue
		}
		known++
		count[m.Worst]++
		for _, r := range m.Results {
			if r.Level == posture.Bad {
				bad[r.Check.ID]++
			}
		}
	}
	if known == 0 {
		a.tgSend(ctx, c, chat, "🛡 Nenhum computador informou a segurança ainda.\n"+tgHint("A coleta vem com o agente novo; os dados chegam no primeiro check-in."), nil)
		return
	}
	h := telegram.Fmt("🛡 <b>Segurança dos dispositivos</b>\n🔴 %d com problema grave\n🟡 %d com ponto de atenção\n🟢 %d em ordem", count[posture.Bad], count[posture.Warn], count[posture.OK])
	if n := len(all) - known; n > 0 {
		h += telegram.Fmt("\n⚪ %d sem informação", n)
	}
	type item struct {
		label string
		n     int
	}
	var top []item
	for _, ck := range posture.Checks {
		if n := bad[ck.ID]; n > 0 {
			top = append(top, item{ck.Label, n})
		}
	}
	slices.SortStableFunc(top, func(x, y item) int { return cmp.Compare(y.n, x.n) })
	if len(top) > 0 {
		h += "\n\n<b>O que mais expõe</b>"
		for i, t := range top {
			if i == tgSecurityChecks {
				break
			}
			h += telegram.Fmt("\n• %s: <b>%d</b>", t.label, t.n)
		}
	}
	if len(ev) > 0 {
		h += telegram.Fmt("\n\n<b>Pioraram nas últimas 24 h</b> (%d)", len(ev))
		for i, e := range ev {
			if i == tgSecurityEvents {
				h += telegram.Fmt("\n<i>… e mais %d</i>", len(ev)-i)
				break
			}
			label := e.Check
			if ck, ok := posture.ByID(e.Check); ok {
				label = ck.Label
			}
			h += telegram.Fmt("\n• <b>%s</b>: %s · %s", cmp.Or(names[e.MachineID], short(e.MachineID)), label, telegram.ClipTo(cmp.Or(e.Detail, e.To.Label()), 120))
		}
	}
	if a.publicURL != "" {
		h += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+"/painel/seguranca", "Ver no painel")
	}
	a.tgSend(ctx, c, chat, h, nil)
}

// tgMachineSecurity: um computador, com o que corrigir.
func (a *api) tgMachineSecurity(ctx context.Context, c *telegram.Client, chat int64, id string) {
	fail := func(err error) {
		a.logger.Error("Telegram: segurança da máquina", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para ler a segurança agora; tente de novo em instantes."), nil)
	}
	e, found, err := a.tgMachine(ctx, id)
	if err != nil {
		fail(err)
		return
	}
	if !found {
		a.tgSend(ctx, c, chat, tgWarn("A máquina não está mais no inventário."), nil)
		return
	}
	v, err := a.postureTabView(ctx, id, true)
	if err != nil {
		fail(err)
		return
	}
	if !v.Has {
		a.tgSend(ctx, c, chat, telegram.Fmt("🛡 <b>%s</b> ainda não informa a segurança: atualize o agente.", machineTitle(e)), nil)
		return
	}
	h := telegram.Fmt("🛡 <b>Segurança de %s</b>\n%s %s\n<i>conferida %s</i>", machineTitle(e), levelIcon(v.Level), v.Summary, v.Seen)
	var kb telegram.Keyboard
	for _, r := range v.Problems {
		h += telegram.Fmt("\n\n%s <b>%s</b>", levelIcon(r.Level), r.Check.Label)
		if r.Detail != "" {
			h += telegram.Fmt(": %s", telegram.ClipTo(r.Detail, 200))
		}
		h += "\n" + telegram.I("→ "+r.Check.How)
		if q, ok := v.FixOf[r.Check.ID]; ok {
			kb = append(kb, a.tgFixButton(e, q))
		}
	}
	if len(v.Unknown) > 0 {
		var l []string
		for _, r := range v.Unknown {
			l = append(l, r.Check.Label)
		}
		h += telegram.Fmt("\n\n⚪ Sem informação: %s", strings.Join(l, ", "))
	}
	if v.Fixes.Waiting != "" {
		h += telegram.Fmt("\n\n⏳ %s", v.Fixes.Waiting)
	}
	if a.publicURL != "" {
		h += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+machinePath(id)+"?aba=seguranca", "Ver no painel")
	}
	a.tgSend(ctx, c, chat, h, kb)
}
