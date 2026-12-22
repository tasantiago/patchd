package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/outage"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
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
	_, err := c.SendMessageQuiet(ctx, chat, text, kb, !loud && a.tgQuietNow())
	a.tgNoteChannel(err)
	return err
}

// --- Queda em massa ----------------------------------------------------------------------

const (
	towerEvery  = time.Minute      // uma passada do detector
	towerPlaces = 10 * time.Minute // quanto o mapa de lugares vale
	towerShown  = 8                // nomes no aviso
	// towerPlanned: a máquina com reinício ou desligamento entregue nesse tempo não é queda.
	towerPlanned = 30 * time.Minute
	// towerRetry: o aviso que o Telegram não recebeu (a rede que caiu pode ser a do servidor)
	// tenta de novo a cada passada, por este tempo.
	towerRetry = 2 * time.Hour
)

// tower é o detector, só na memória do servidor que atende o robô: ao reiniciar, ele começa sem
// ter visto ninguém (e não avisa nada até ver).
type tower struct {
	track  outage.Tracker
	last   time.Time
	at     time.Time // do mapa de lugares
	places map[string]string
	names  map[string]string
	told   map[string]bool // os lugares com a queda avisada: só desses se avisa a volta
	queue  []towerNote     // os avisos por mandar, em ordem
}

type towerNote struct {
	at   time.Time
	text telegram.HTML
}

// placeOf: o prédio do patrimônio; sem ele, a rede (/24) do IP principal.
func placeOf(e equip) string {
	if e.Asset.Building != "" {
		return texto.PlaceName(e.Asset.Building)
	}
	if e.ip.Is4() {
		b := e.ip.As4()
		return fmt.Sprintf("rede %d.%d.%d.0/24", b[0], b[1], b[2])
	}
	return ""
}

// tgOutages: uma passada do detector (chamada sob a trava da passada, resultsMu).
func (a *api) tgOutages(ctx context.Context, c *telegram.Client, chat string) error {
	hours, err := ParseTelegramHours(a.tgParam(TelegramOutageKey), true, false)
	t, now := &a.tower, a.now()
	if err != nil || hours.Off || chat == "" || !a.channelOn() || now.Sub(t.last) < towerEvery {
		return nil
	}
	if now.Sub(t.last) > outage.Window { // o robô ficou parado: o que se viu antes não vale
		t.track, t.told = outage.Tracker{}, nil
	}
	if t.told == nil {
		t.told = map[string]bool{}
	}
	t.last = now
	if t.places == nil || now.Sub(t.at) > towerPlaces {
		all, err := a.fleetEquip(ctx)
		if err != nil {
			return err
		}
		t.places, t.names, t.at = make(map[string]string, len(all)), make(map[string]string, len(all)), now
		for _, e := range all {
			t.places[e.ID], t.names[e.ID] = placeOf(e), e.Name
		}
	}
	planned := map[string]bool{}
	js, err := a.store.Jobs(ctx, "", 1000)
	if err != nil {
		return err
	}
	for _, j := range js {
		if (j.Type == jobs.TypeReboot || j.Type == jobs.TypeShutdown) && j.DeliveredAt != nil && now.Sub(*j.DeliveredAt) < towerPlanned {
			planned[j.MachineID] = true
		}
	}
	loc := a.tgLocation()
	for _, e := range t.track.Step(now, t.places, a.channel.IsConnected, func(id string) bool { return planned[id] }) {
		local := now.In(loc)
		weekend := local.Weekday() == time.Saturday || local.Weekday() == time.Sunday
		if e.Back && !t.told[e.Place] {
			continue // a queda foi fora do horário, e ninguém soube dela
		}
		if !hours.Always && !e.Back && (weekend || !hours.Has(local)) {
			a.logger.Info("queda em massa fora do horário de aviso", "lugar", e.Place, "maquinas", len(e.Down))
			continue
		}
		var h telegram.HTML
		since := e.Since.In(loc).Format("15:04")
		if e.Back {
			h = telegram.Fmt("🟢 <b>%s voltou</b>\nFicou %s sem contato (desde as %s).", e.Place, span(now.Sub(e.Since)), since)
			if e.Partial > 0 {
				h += telegram.Fmt(" Ainda faltam %d de %d.", e.Partial, len(e.Down))
			}
		} else {
			names := make([]string, 0, towerShown)
			for _, id := range e.Down[:min(len(e.Down), towerShown)] {
				n := t.names[id]
				if n == "" {
					n = short(id)
				}
				names = append(names, n)
			}
			list := strings.Join(names, ", ")
			if n := len(e.Down) - towerShown; n > 0 {
				list += fmt.Sprintf(" e mais %d", n)
			}
			h = telegram.Fmt("🚨 <b>%s: %d de %d computadores perderam o contato</b>\nQuase juntos, às %s: parece rede ou energia, e não gente desligando.\n%s\n\n", e.Place, len(e.Down), e.Total, since, list) +
				tgHint("Aviso aqui quando voltar.")
		}
		a.logger.Warn("queda em massa", "lugar", e.Place, "voltou", e.Back, "maquinas", len(e.Down), "total", e.Total)
		if e.Back {
			delete(t.told, e.Place)
		} else {
			t.told[e.Place] = true
		}
		t.queue = append(t.queue, towerNote{now, h})
	}
	t.queue = slices.DeleteFunc(t.queue, func(n towerNote) bool { return now.Sub(n.at) > towerRetry })
	for len(t.queue) > 0 {
		if err := a.tgChannelSend(ctx, c, chat, t.queue[0].text, nil, true); err != nil {
			return err
		}
		t.queue = t.queue[1:]
	}
	return nil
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
	section("Segurança", n(len(worse), "computador ficou menos protegido", "computadores ficaram menos protegidos"), n(len(better), "computador melhorou", "computadores melhoraram"),
		n(len(forb), "programa não autorizado apareceu", "programas não autorizados apareceram"), n(s.SecBad, "computador com problema grave agora", "computadores com problema grave agora"))

	js, err := a.store.Jobs(ctx, "", 10000)
	if err != nil {
		return "", err
	}
	done, failed := 0, 0
	for _, j := range js {
		if j.FinishedAt == nil || j.FinishedAt.Before(from) || !j.FinishedAt.Before(to) {
			continue
		}
		switch j.State {
		case jobs.StateDone:
			done++
		case jobs.StateFailed, jobs.StateRejected:
			failed++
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
	sent, err := a.store.NotificationsSent(ctx, []string{key})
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
	return a.store.MarkNotificationsSent(ctx, []string{key}, now)
}
