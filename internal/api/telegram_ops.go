package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/wakereq"
)

// O dia a dia pelo robô (docs/telegram.md): /resumo (o parque numa mensagem), "avise quando
// ligar" (a máquina desligada que voltou) e o menu de comandos do aplicativo.

// tgCommands: o menu que o Telegram mostra ao digitar "/".
var tgCommands = []telegram.Command{
	{Command: "resumo", Description: "o parque agora, numa mensagem"},
	{Command: "maquina", Description: "uma máquina: situação e ações (nome, IP, usuário)"},
	{Command: "pessoa", Description: "quem está ligando: onde está, a conta, os computadores"},
	{Command: "atendimentos", Description: "pedidos de ajuda abertos"},
	{Command: "meus", Description: "os pedidos que estão com você"},
	{Command: "pedido", Description: "abre um pedido por quem falou com você"},
	{Command: "sistemas", Description: "os sistemas da instituição estão no ar?"},
	{Command: "erro", Description: "o que quer dizer um código de erro, e o que fazer"},
	{Command: "fichas", Description: "computadores para formatar e entregar"},
	{Command: "visita", Description: "vai a um prédio? o que precisa de mão por lá"},
	{Command: "ligados", Description: "sem o agente e ligados agora, para instalar"},
	{Command: "campanhas", Description: "campanhas: acompanhar e comandar"},
	{Command: "avisos", Description: "avisos da TI na Central: publicar e encerrar"},
	{Command: "pendencias", Description: "o que espera aprovação"},
	{Command: "registros", Description: "quem não consegue se registrar, e renovar o token"},
	{Command: "diagnostico", Description: "o que está errado numa máquina"},
	{Command: "seguranca", Description: "computadores expostos; com o nome, um deles"},
	{Command: "cancelar", Description: "desiste do que está em andamento"},
	{Command: "ajuda", Description: "todos os comandos"},
}

const (
	tgReturnOn  = "avise"     // avisar quando a máquina ligar
	tgReturnOff = "nao-avise" // desistir
	tgReturnTTL = 7 * 24 * time.Hour
	tgWake      = "ligar" // pede a quem está ligado na mesma rede que mande o pacote mágico
)

// tgReturnButton: a máquina está sem contato; oferece o aviso (ou a desistência).
func (a *api) tgReturnButton(ctx context.Context, e equip, telegramID int64) []telegram.Button {
	ws, err := a.store.ReturnWatches(ctx)
	if err != nil {
		return nil
	}
	if slices.ContainsFunc(ws, func(w store.TelegramReturnWatch) bool {
		return w.MachineID == e.ID && w.TelegramID == telegramID && a.now().Before(w.ExpiresAt)
	}) {
		return a.tgActionButton(e, "m:", tgReturnOff, "🔕 Não avisar mais quando ligar", "Não avisar de")
	}
	return a.tgActionButton(e, "m:", tgReturnOn, "🔔 Avise quando ligar", "Avisar quando ligar")
}

// tgReturnToggle: sem código: só o próprio Telegram recebe o aviso, e nada muda na máquina.
func (a *api) tgReturnToggle(ctx context.Context, c *telegram.Client, chat int64, act tgAction) {
	e, found, err := a.tgMachine(ctx, act.A)
	ok := found
	if err == nil && found {
		if act.Kind == tgReturnOn {
			now := a.now()
			ok, err = a.store.WatchReturn(ctx, store.TelegramReturnWatch{MachineID: act.A, TelegramID: chat, CreatedAt: now, ExpiresAt: now.Add(tgReturnTTL)})
		} else {
			err = a.store.UnwatchReturn(ctx, act.A, chat)
		}
	}
	switch {
	case err != nil:
		a.logger.Error("Telegram: avise quando ligar", "error", err, "machine_id", act.A)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para gravar agora; tente de novo em instantes."), nil)
	case !ok:
		a.tgSend(ctx, c, chat, tgWarn("A máquina não está mais no inventário."), nil)
	case act.Kind == tgReturnOn:
		a.tgSend(ctx, c, chat, telegram.Fmt("🔔 Aviso aqui quando <b>%s</b> fizer contato (vale 7 dias).", machineTitle(e)), nil)
	default:
		a.tgSend(ctx, c, chat, telegram.Fmt("🔕 Não aviso mais de <b>%s</b>.", machineTitle(e)), nil)
	}
}

// tgWakeExecute: o "Ligar" do painel (internal/wakereq), e o aviso para quem pediu quando ela responder.
func (a *api) tgWakeExecute(ctx context.Context, l store.TelegramLink, id string) string {
	if a.jobKey == nil {
		return "Sem a chave de jobs neste servidor: nada foi pedido."
	}
	now := a.now()
	res, err := wakereq.Request(ctx, a.store, a.jobKey, id, time.Time{}, now, l.Username)
	switch {
	case errors.Is(err, wakereq.ErrNotFound):
		return "Nada foi pedido: a máquina não está mais no inventário."
	case err != nil:
		a.logger.Error("Telegram: ligar pela rede", "error", err, "machine_id", id)
		return "Erro ao pedir; nada mudou. Tente no painel."
	case res.Problem != "":
		return "Nada foi pedido: " + wakeProblem(res.Problem)
	}
	n := len(res.Request.JobIDs)
	a.logger.Info("ligar pela rede pedido", "machine_id", id, "rede", res.Request.Network, "repetidores", n, "username", l.Username, "via", "telegram")
	a.auditTelegram(ctx, l.Username, l.Source, "maquina.ligar", id, fmt.Sprintf("rede %s · %d repetidor(es): %s · jobs %v · %s", res.Request.Network, n,
		strings.Join(res.RelayNames, ", "), res.Request.JobIDs, tgViaTelegram))
	out := fmt.Sprintf("Pedido por %s: %d %s da mesma rede manda%s o sinal para ligar.", l.Username, n, plural(n, "computador", "computadores"), plural(n, "", "m"))
	if ok, err := a.store.WatchReturn(ctx, store.TelegramReturnWatch{MachineID: id, TelegramID: l.TelegramID, CreatedAt: now, ExpiresAt: now.Add(tgReturnTTL)}); err != nil || !ok {
		if err != nil {
			a.logger.Warn("Telegram: guardar o aviso de máquina que ligou", "error", err, "machine_id", id)
		}
		return out + " Não vou avisar aqui (o aviso não ficou guardado): confira em /maquina daqui a alguns minutos."
	}
	return out + " Aviso aqui quando ela responder; se não ligar em alguns minutos, confira a tomada e o Wake on LAN na BIOS."
}

// tgReturns: uma passada pelas máquinas esperadas; avisa quem pediu, uma vez, e apaga o pedido.
func (a *api) tgReturns(ctx context.Context, c *telegram.Client) error {
	ws, err := a.store.ReturnWatches(ctx)
	if err != nil {
		return err
	}
	now, held := a.now(), &a.tgStateNow().held
	for _, w := range ws {
		// O instante do pedido entra na chave: pedir de novo a mesma máquina é outro aviso.
		key := fmt.Sprintf("volta:%s:%d:%d", w.MachineID, w.TelegramID, w.CreatedAt.UnixMicro())
		if held.Has(key) { // já saiu; faltou apagar o pedido
			if err := a.store.UnwatchReturn(ctx, w.MachineID, w.TelegramID); err != nil {
				return err
			}
			held.Forget(key)
			continue
		}
		back := w.LastSeen.After(w.CreatedAt)
		if !back && now.Before(w.ExpiresAt) {
			continue
		}
		_, refusal, err := a.tgAccount(ctx, w.TelegramID)
		if err != nil {
			return err
		}
		if refusal == "" {
			name, kb := short(w.MachineID), telegram.Keyboard(nil)
			if e, ok, err := a.tgMachine(ctx, w.MachineID); err != nil {
				return err
			} else if ok {
				name, kb = machineTitle(e), telegram.Keyboard{a.tgActionButton(e, "m:", tgShow, "🖥 Abrir", "")}
			}
			text := telegram.Fmt("🟢 <b>%s</b> ligou: fez contato %s.", name, ago(now.Sub(w.LastSeen)))
			if !back {
				text = telegram.Fmt("⌛ <b>%s</b> não ligou em 7 dias: parei de esperar.", name)
			}
			_, err := c.SendMessage(ctx, fmt.Sprint(w.TelegramID), text, kb)
			var ae *telegram.APIError
			if err != nil && !(errors.As(err, &ae) && (ae.Code == 400 || ae.Code == 403)) {
				return err // 400 e 403: a conversa não existe mais; o pedido some
			}
		}
		if err := a.store.UnwatchReturn(ctx, w.MachineID, w.TelegramID); err != nil {
			held.Remember(key, now)
			return err
		}
	}
	return nil
}

// fleetSummary: o parque em números, para o /resumo e para o relatório da semana do canal.
type fleetSummary struct {
	Total, Online          int
	Compliance             map[string]int
	Compliant              bool // a avaliação existe
	SecBad, SecWarn        int
	SecKnown               bool
	PerfOpen, NoAntivirus  int
	Sources                int
	Refused                int // não conseguem se registrar (refused.go)
	Stalled, Agentless     int // sem contato com sinal posterior, e sem o agente (coverage.go)
	BySignal               map[string]int
	NoCentral              int // o arquivo da Central sumiu
	Recovery               int // o agente parou e precisa de alguém
	Forbidden              int
	Missing                int        // casos de desaparecimento abertos
	Down                   systemsOut // sistemas da instituição fora do ar
	HelpWaiting, HelpDoing int
	JobsFailed             int // em 24 h
	Paused                 int // campanhas paradas, à espera de alguém
	Patches, TPs, Requests int // esperando aprovação
	complianceRefreshing   bool
	Unread                 []string // o que não deu para ler
}

func (a *api) fleetSummary(ctx context.Context) (s fleetSummary, err error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return s, err
	}
	read := func(what string, err error) bool {
		if err != nil {
			a.logger.Warn("Telegram: resumo incompleto", "op", what, "error", err)
			s.Unread = append(s.Unread, what)
		}
		return err == nil
	}
	s.Total = len(all)
	for _, e := range all {
		if e.Online {
			s.Online++
		}
	}
	if a.compliance != nil {
		if f, err := a.compliance.Fleet(ctx); read("a situação das atualizações", err) { // sem catálogo, o resto do resumo vale
			s.Compliant, s.Compliance, s.complianceRefreshing = true, f.Counts, f.Evaluating > 0 || f.Refreshing > 0
		}
	}
	fp, err := a.fleetPosture(ctx)
	if err != nil {
		return s, err
	}
	for _, m := range fp {
		if !m.Has {
			continue
		}
		s.SecKnown = true
		switch m.Worst {
		case posture.Bad:
			s.SecBad++
		case posture.Warn:
			s.SecWarn++
		}
	}
	if s.PerfOpen, _, err = a.store.PerfAlertCounts(ctx); err != nil {
		return s, err
	}
	if s.NoAntivirus, _, err = a.store.AntivirusCounts(ctx); err != nil {
		return s, err
	}
	fails, err := a.store.SourceFailures(ctx, "")
	if err != nil {
		return s, err
	}
	seen := map[string]bool{}
	for _, f := range fails {
		if !auxSource(f.Source) {
			seen[f.MachineID] = true
		}
	}
	s.Sources = len(seen)
	if s.Refused, err = a.refusedNow(ctx); err != nil {
		return s, err
	}
	cov, err := a.coverageLately(ctx)
	if err != nil {
		return s, err
	}
	s.Stalled, s.Agentless, s.NoCentral = len(cov.Stalled), cov.Absent(), len(cov.Central)
	_, s.Recovery, _ = a.recoveryRows(cov.Recovery, a.now())
	s.BySignal = make(map[string]int)
	for _, m := range cov.Stalled {
		g, _ := stalledTriage(m.Signs)
		s.BySignal[g.Key]++
	}
	forb, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{})
	if err != nil {
		return s, err
	}
	clear(seen)
	for _, f := range forb {
		if !f.Allowed {
			seen[f.MachineID] = true
		}
	}
	s.Forbidden = len(seen)
	miss, err := a.store.MissingCases(ctx, store.MissingFilter{Open: true, Limit: 5000})
	if err != nil {
		return s, err
	}
	s.Missing = len(miss)
	help, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 1000})
	if err != nil {
		return s, err
	}
	for _, t := range help {
		if t.State == protocol.HelpNew {
			s.HelpWaiting++
		} else {
			s.HelpDoing++
		}
	}
	if s.Down, err = a.systemsDown(ctx); err != nil {
		return s, err
	}
	js, err := a.store.JobTallies(ctx, a.now().Add(-24*time.Hour), a.now().Add(time.Minute))
	if err != nil {
		return s, err
	}
	for _, j := range js {
		if j.State == jobs.StateFailed || j.State == jobs.StateRejected {
			s.JobsFailed += j.N
		}
	}
	camps, err := a.store.Campaigns(ctx, 200) // as abertas vêm na frente
	if err != nil {
		return s, err
	}
	for _, c := range camps {
		if c.State == campaign.StatePaused {
			s.Paused++
		}
	}
	if p, err := a.tgPatchesWaiting(ctx); read("as correções à espera de aprovação", err) {
		s.Patches = len(p)
	}
	if t, err := a.tgThirdPartyWaiting(ctx); read("os programas à espera de aprovação", err) {
		s.TPs = len(t)
	}
	reqs, err := a.store.SelfServiceRequests(ctx, store.RequestFilter{Waiting: true, Limit: 500})
	if err != nil {
		return s, err
	}
	s.Requests = len(reqs)
	return s, nil
}

// text é comum ao /resumo e ao bloco "Agora" do relatório semanal.
// Os links abrem filtros de leitura. Só o admin no privado recebe comandos de administração.
func (s fleetSummary) text(publicURL string, admin bool) telegram.HTML {
	base := strings.TrimRight(publicURL, "/")
	link := func(path, label string) telegram.HTML {
		if base == "" {
			return telegram.Plain(label)
		}
		return telegram.Link(base+path, label)
	}
	h := telegram.Fmt("🖥 <b>%s</b> %s", thousands(s.Total), plural(s.Total, "computador", "computadores"))
	line := func(icon string, n int, label telegram.HTML) {
		h += telegram.Fmt("\n%s <b>%s</b> %s", icon, thousands(n), label)
	}
	line("🟢", s.Online, telegram.Fmt("com contato há até %d h", int(onlineWithin.Hours())))

	if s.Compliant {
		h += "\n\n📦 <b>Atualizações</b>"
		line("✅", s.Compliance["em_dia"], "em dia")
		line("⚠️", s.Compliance["faltando"], "com pendências")
		line("🔄", s.Compliance["reboot_pendente"], "aguardando reinício")
		line("⏸", s.Compliance["sem_dado_recente"], "sem dados recentes")
		if n := s.Compliance["desconhecido"]; n > 0 {
			line("❔", n, "sem avaliação")
		}
		if s.complianceRefreshing {
			h += "\n" + tgHint("Avaliação em andamento")
		}
	}

	if s.Stalled > 0 {
		path := coveragePath + "?ver=" + covStalled
		h += "\n\n🔌 <b>Agente sem contato</b> · " + link(path+"#filtros", thousands(s.Stalled))
		h += "\n" + tgHint("Sem resposta há 24 h ou mais. Outra fonte viu o computador depois.")
		for _, g := range stalledGroups {
			if n := s.BySignal[g.Key]; n > 0 {
				h += telegram.Fmt("\n• %s · <b>%s</b>", link(path+"&sinal="+g.Key+"#filtros", g.Label), thousands(n))
			}
		}
		if base == "" {
			h += "\n" + tgHint("Inventário › Sem o agente")
		}
	}

	alerts := false
	alert := func(icon string, n int, label telegram.HTML) {
		if n == 0 {
			return
		}
		if !alerts {
			h += "\n\n🚨 <b>Alertas</b>"
			alerts = true
		}
		line(icon, n, label)
	}
	if len(s.Down) > 0 {
		icon, title := "🔧", "Em manutenção"
		if s.Down.Surprise() > 0 {
			icon, title = "🔴", "Fora do ar"
		}
		h += telegram.Fmt("\n\n%s <b>%s</b>\n%s", icon, title, systemNames(s.Down))
	}
	alert("🛡", s.SecBad, link("/painel/seguranca", "com risco grave"))
	alert("🦠", s.NoAntivirus, link(antivirusURL, "sem antivírus"))
	alert("🚨", s.Missing, telegram.Plain(plural(s.Missing, "computador desaparecido", "computadores desaparecidos")))
	alert("⛔", s.Forbidden, "com programa não autorizado")
	alert("📈", s.PerfOpen, telegram.Plain(plural(s.PerfOpen, "alerta de desempenho", "alertas de desempenho")))
	alert("🔎", s.Sources, link("/painel/patch?aba=geral", "com erro na busca de patches"))
	alert("🩺", s.Recovery, link(coveragePath+"?ver="+covRecovery+"#recuperacao", "com o agente que para e precisa de alguém"))
	alert("🛡", s.NoCentral, link(coveragePath+"?ver="+covCentral+"#sem-central", "sem a Central de software"))
	registration := telegram.HTML("com registro recusado")
	if admin {
		registration += " · /registros"
	}
	alert("🔑", s.Refused, registration)
	alert("🧩", s.Agentless, link(coveragePath+"?ver="+covMissing+"#faltam", "sem o agente"))
	paused := link("/painel/campanhas", plural(s.Paused, "campanha pausada", "campanhas pausadas"))
	if admin {
		paused += " · /campanhas"
	}
	alert("⏸️", s.Paused, paused)
	alert("❌", s.JobsFailed, telegram.Plain(plural(s.JobsFailed, "tarefa com falha em 24 h", "tarefas com falha em 24 h")))

	if s.HelpWaiting+s.HelpDoing > 0 {
		h += "\n\n💬 <b>Atendimento</b>"
		if s.HelpWaiting > 0 {
			line("•", s.HelpWaiting, "aguardando atendimento")
		}
		if s.HelpDoing > 0 {
			line("•", s.HelpDoing, "em atendimento")
		}
	}
	if n := s.Patches + s.TPs + s.Requests; n > 0 {
		h += telegram.Fmt("\n\n📋 <b>%s</b> aguardando aprovação", thousands(n))
		if admin {
			h += " · /pendencias"
		}
		if s.Patches > 0 {
			line("•", s.Patches, telegram.Plain(plural(s.Patches, "correção", "correções")))
		}
		if s.TPs > 0 {
			line("•", s.TPs, telegram.Plain(plural(s.TPs, "programa", "programas")))
		}
		if s.Requests > 0 {
			line("•", s.Requests, telegram.Plain(plural(s.Requests, "pedido", "pedidos")))
		}
	}
	if len(s.Unread) > 0 {
		h += telegram.Fmt("\n\n❔ <b>Não deu para ler agora:</b> %s", strings.Join(s.Unread, "; "))
	}
	if base != "" {
		h += "\n\n📄 " + link(summaryURL, "Baixar em Excel ou CSV") + "\n🔗 " + link("/painel/", "Abrir o painel")
	}
	return h
}

// tgSummary: /resumo.
func (a *api) tgSummary(ctx context.Context, c *telegram.Client, chat int64, admin bool) {
	s, err := a.fleetSummary(ctx)
	if err != nil {
		a.logger.Error("Telegram: resumo do parque", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para montar o resumo agora; tente de novo em instantes."), nil)
		return
	}
	h := "📊 <b>" + telegram.Plain(cmp.Or(a.brandName(), "patchd")) + "</b> · " + telegram.Plain(a.now().In(a.tgLocation()).Format("02/01 15:04")) + "\n" + s.text(a.publicURL, admin)
	a.tgSend(ctx, c, chat, h, nil)
}
