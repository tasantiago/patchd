package api

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O canal do plantão (docs/telegram.md): a queda em massa de um lugar (rede ou energia), o
// silêncio da noite e o relatório da semana.

// tgParam: o valor do parâmetro (o padrão é o da tela); sem o serviço de parâmetros, desligado.
func (a *api) tgParam(key string) string {
	if a.params == nil {
		return tgOff
	}
	return a.params.Value(key)
}

// tgQuietNow: o canal está no horário de silêncio (as mensagens chegam sem som).
func (a *api) tgQuietNow() bool {
	r, err := ParseTelegramHours(a.tgParam(TelegramQuietKey), false, true)
	return err == nil && r.Has(a.now().In(a.tgLocation()))
}

// tgChannelSend manda ao canal e guarda o resultado para a aba Telegram. loud: toca mesmo no
// horário de silêncio.
func (a *api) tgChannelSend(ctx context.Context, c *telegram.Client, chat string, text telegram.HTML, kb telegram.Keyboard, loud bool) error {
	_, err := a.tgChannelPost(ctx, c, chat, text, kb, loud)
	return err
}

// tgChannelPost: o mesmo, com a mensagem que saiu.
func (a *api) tgChannelPost(ctx context.Context, c *telegram.Client, chat string, text telegram.HTML, kb telegram.Keyboard, loud bool) (telegram.Message, error) {
	m, err := c.SendMessageQuiet(ctx, chat, text, kb, !loud && a.tgQuietNow())
	a.tgNoteChannel(err)
	return m, err
}

// --- O relatório da semana ----------------------------------------------------------------

// weekReport: o que aconteceu em 7 dias, para o canal.
func (a *api) weekReport(ctx context.Context, from, to time.Time) (telegram.HTML, error) {
	s, err := a.fleetSummary(ctx)
	if err != nil {
		return "", err
	}
	loc := a.tgLocation()
	h := telegram.Fmt("🗓 <b>Relatório da semana</b> · %s a %s\n\n", from.In(loc).Format("02/01"), to.In(loc).Format("02/01"))
	section := func(title string, lines ...telegram.HTML) {
		lines = slices.DeleteFunc(lines, func(l telegram.HTML) bool { return l == "" })
		if len(lines) == 0 {
			return
		}
		h += telegram.Fmt("<b>%s</b>\n", title)
		for _, l := range lines {
			h += "• " + l + "\n"
		}
		h += "\n"
	}
	n := func(v int, one, many string) telegram.HTML {
		switch v {
		case 0:
			return ""
		case 1:
			return telegram.Fmt("<b>1</b> %s", one)
		}
		return telegram.Fmt("<b>%d</b> %s", v, many)
	}

	help, err := a.store.HelpTickets(ctx, store.HelpFilter{Limit: 5000})
	if err != nil {
		return "", err
	}
	var asked []helpdesk.Ticket
	solved := 0
	cats := map[string]int{}
	for _, t := range help {
		if !t.CreatedAt.Before(from) && t.CreatedAt.Before(to) {
			asked = append(asked, t)
			cats[t.Category]++
		}
		if t.State == protocol.HelpDone && t.ClosedAt != nil && !t.ClosedAt.Before(from) && t.ClosedAt.Before(to) {
			solved++
		}
	}
	var wait, most telegram.HTML
	if d, ok := helpMedian(asked); ok {
		wait = telegram.Fmt("até alguém assumir: <b>%s</b> (o tempo do meio)", span(d))
	}
	top, topN := "", 0
	for _, c := range protocol.HelpCategories {
		if cats[c.ID] > topN {
			top, topN = c.Label, cats[c.ID]
		}
	}
	if topN > 1 {
		most = telegram.Fmt("o que mais pediram: %s (%d)", top, topN)
	}
	section("Atendimento", n(len(asked), "pedido de ajuda", "pedidos de ajuda"), n(solved, "resolvido", "resolvidos"), wait, most, n(s.HelpWaiting, "ainda sem ninguém", "ainda sem ninguém"))

	fell, err := a.store.SystemOutages(ctx, from, 2000)
	if err != nil {
		return "", err
	}
	section("Sistemas", systemWeek(fell, from, to)...)

	pe, err := a.store.PostureEvents(ctx, store.PostureEventFilter{Since: from, Limit: 10000})
	if err != nil {
		return "", err
	}
	worse, better := map[string]bool{}, map[string]bool{}
	for _, e := range pe {
		if e.At.Before(to) {
			if e.Worse {
				worse[e.MachineID] = true
			} else {
				better[e.MachineID] = true
			}
		}
	}
	forb, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{Since: from})
	if err != nil {
		return "", err
	}
	forb = slices.DeleteFunc(forb, func(f store.SoftwareFinding) bool { return f.Allowed || !f.FirstSeen.Before(to) })
	var trend telegram.HTML
	if was, ok, err := a.postureBadBefore(ctx, from); err != nil {
		return "", err
	} else if ok && was != s.SecBad {
		trend = telegram.Fmt("há uma semana, com problema grave: <b>%d</b>", was)
	}
	section("Segurança", n(len(worse), "computador ficou menos protegido", "computadores ficaram menos protegidos"), n(len(better), "computador melhorou", "computadores melhoraram"),
		n(len(forb), "programa não autorizado apareceu", "programas não autorizados apareceram"), n(s.SecBad, "computador com problema grave agora", "computadores com problema grave agora"), trend)

	back, delivered, toDeliver, err := a.provisionWeek(ctx, from, to)
	if err != nil {
		return "", err
	}
	section("Provisionamento", n(back, "computador voltou formatado", "computadores voltaram formatados"), n(delivered, "entregue", "entregues"), n(toDeliver, "esperando a entrega agora", "esperando a entrega agora"))

	js, err := a.store.JobTallies(ctx, from, to)
	if err != nil {
		return "", err
	}
	done, failed := 0, 0
	for _, j := range js {
		switch j.State {
		case jobs.StateDone:
			done += j.N
		case jobs.StateFailed, jobs.StateRejected:
			failed += j.N
		}
	}
	al, err := a.store.PerfAlerts(ctx, store.PerfAlertFilter{Limit: 5000})
	if err != nil {
		return "", err
	}
	opened, byMachine := 0, map[string]int{}
	for _, p := range al {
		if !p.OpenedAt.Before(from) && p.OpenedAt.Before(to) {
			opened++
			byMachine[p.MachineID]++
		}
	}
	var noisy telegram.HTML
	worst, worstN := "", 2 // só vale citar quem repetiu
	for id, k := range byMachine {
		if k > worstN || k == worstN && worst != "" && id < worst {
			worst, worstN = id, k
		}
	}
	if worst != "" {
		names, err := a.machineNames(ctx)
		if err != nil {
			return "", err
		}
		name := names[worst]
		if name == "" {
			name = short(worst)
		}
		noisy = telegram.Fmt("o que mais alertou: <b>%s</b> (%d vezes)", name, worstN)
	}
	section("Operação", n(done, "tarefa concluída", "tarefas concluídas"), n(failed, "tarefa com falha", "tarefas com falha"), n(opened, "alerta de desempenho", "alertas de desempenho"), noisy)
	h += "<b>Agora</b>\n" + s.text()
	if a.publicURL != "" {
		h += "\n\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+"/painel/", "Abrir o painel")
	}
	return h, nil
}

// tgWeekly manda o relatório, uma vez por semana (a chave fica em notifications). O servidor
// fora do ar no horário manda até um dia depois.
func (a *api) tgWeekly(ctx context.Context, c *telegram.Client, chat string) error {
	w, err := ParseTelegramWeekly(a.tgParam(TelegramWeeklyKey))
	if err != nil || w.Off {
		return nil
	}
	now := a.now()
	slot := w.Last(now.In(a.tgLocation()))
	if now.Sub(slot) > 24*time.Hour {
		return nil
	}
	key := "telegram:semana:" + slot.Format("2006-01-02")
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, []string{key})
	if err != nil || sent[key] {
		return err
	}
	text, err := a.weekReport(ctx, slot.AddDate(0, 0, -7), slot)
	if err != nil {
		return err
	}
	if err := a.tgChannelSend(ctx, c, chat, text, nil, false); err != nil {
		return err
	}
	return a.tgStateNow().sent.Mark(ctx, a.store, []string{key}, now)
}
