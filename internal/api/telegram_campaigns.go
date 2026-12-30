package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/wuerr"
)

// As campanhas no robô (docs/telegram.md): a lista, o andamento e os comandos. As regras são as do
// painel (campaigns.go, internal/campaign). Ver é de quem usa o robô; mudar é do administrador, com o código.

const (
	tgCampShow   = "campanha"         // o andamento (ID)
	tgCampPlaces = "campanha-predios" // o andamento por prédio (ID)
	tgCampFails  = "campanha-falhas"  // os computadores que não receberam (ID)

	tgCampList  = 10 // em aberto, na lista
	tgCampEnded = 3  // encerradas há pouco, na lista
	tgCampRows  = 25 // prédios numa mensagem
	tgCampFailN = 8  // computadores que falharam, com botão
)

// tgCampOpen: o botão da campanha, pelo número. Não vence: é o que vai no canal.
func tgCampOpen(text string, id int64) telegram.Button {
	return telegram.Button{Text: telegram.ClipTo(text, 60), Data: "k:" + strconv.FormatInt(id, 10)}
}

func tgCampIcon(c campaign.Campaign) telegram.HTML {
	switch {
	case campaign.IsStored(c.State, c.Detail):
		return "📅"
	case c.State == campaign.StateRunning:
		return "▶️"
	case c.State == campaign.StatePaused:
		return "⏸️"
	case c.State == campaign.StateDone:
		return "✅"
	}
	return "🚫"
}

// tgCampDetail: o motivo do estado, sem a lista dos jobs nem o comando do terminal.
func tgCampDetail(c campaign.Campaign, most int) string {
	d, _, _ := strings.Cut(c.Detail, ". Jobs: ")
	d = strings.ReplaceAll(d, " (campaign resume)", "")
	return texto.Clip(wuerr.Annotate(d), most)
}

// campaignStatus: a campanha com os números de agora, os mesmos da página dela.
func (a *api) campaignStatus(ctx context.Context, c campaign.Campaign) (v campaignView, stageJobs [][]campaign.JobState, err error) {
	v.C = c
	if !c.Located() {
		return v, nil, nil
	}
	stageJobs = make([][]campaign.JobState, c.StageCount())
	for idx := range stageJobs {
		if stageJobs[idx], err = a.store.CampaignJobs(ctx, c.ID, idx); err != nil {
			return v, nil, err
		}
	}
	return v, stageJobs, a.campaignProgress(ctx, c, stageJobs, &v)
}

// tgCampCount: "120 de 350 prontos · 3 falharam · 40 rodando".
func tgCampCount(r campaignProgressRow) string {
	s := fmt.Sprintf("%s de %s %s", thousands(r.Done), thousands(r.Total), plural(r.Done, "pronto", "prontos"))
	add := func(n int, one, many string) {
		if n > 0 {
			s += " · " + thousands(n) + " " + plural(n, one, many)
		}
	}
	add(r.Failed, "falhou", "falharam")
	add(r.Running, "em andamento", "em andamento")
	add(r.WaitWindow, "espera a hora", "esperam a hora")
	add(r.Postponed, "adiado", "adiados")
	add(r.WaitPilot, "espera a etapa anterior", "esperam a etapa anterior")
	add(r.Dismissed, "não precisava", "não precisavam")
	add(r.NoJob, "sem nada a receber", "sem nada a receber")
	return s
}

// tgCampStages: as contas de cada etapa, na ordem delas.
func tgCampStages(v campaignView) []campaignProgressRow {
	out := make([]campaignProgressRow, v.C.StageCount())
	for i := range out {
		out[i].Stage = v.C.StageLabel(i)
	}
	for i := range out {
		var mine []campaignProgressRow
		for _, r := range v.Progress {
			if r.Stage == out[i].Stage {
				mine = append(mine, r)
			}
		}
		t := campaignSum(mine)
		t.Stage = out[i].Stage
		out[i] = t
	}
	return out
}

func campaignSum(rows []campaignProgressRow) (t campaignProgressRow) {
	for _, r := range rows {
		t.Total, t.Done, t.Running, t.WaitWindow, t.WaitPilot = t.Total+r.Total, t.Done+r.Done, t.Running+r.Running, t.WaitWindow+r.WaitWindow, t.WaitPilot+r.WaitPilot
		t.Postponed, t.Failed, t.Dismissed, t.NoJob = t.Postponed+r.Postponed, t.Failed+r.Failed, t.Dismissed+r.Dismissed, t.NoJob+r.NoJob
	}
	return t
}

// tgCampWhen: a hora em que cada computador recebe.
func tgCampWhen(c campaign.Campaign) string {
	switch {
	case c.UseWindow:
		return "na janela de cada prédio"
	case c.Daily != nil:
		return "em horário fixo, " + c.Daily.String()
	}
	return "assim que o computador falar com o servidor, em até " + hoursLabel(int(c.TTL.Hours()))
}

func (a *api) tgCampFail(ctx context.Context, c *telegram.Client, chat int64, err error) {
	a.logger.Error("Telegram: ler as campanhas", "error", err)
	a.tgSend(ctx, c, chat, tgWarn("Não deu para ler as campanhas agora; tente de novo em instantes."), nil)
}

// tgCampCommand: /campanhas, com o número ou uma parte do nome para ir direto a uma.
func (a *api) tgCampCommand(ctx context.Context, c *telegram.Client, chat int64, arg string) {
	arg = strings.TrimPrefix(texto.Clip(strings.Join(strings.Fields(arg), " "), 100), "#")
	list, err := a.store.Campaigns(ctx, campaignsScan)
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	if arg != "" {
		a.tgCampFind(ctx, c, chat, list, arg)
		return
	}
	var open, ended []campaign.Campaign
	for _, x := range list { // a lista do banco já traz as pausadas na frente
		switch {
		case x.ArchivedAt != nil:
		case !x.Finished():
			open = append(open, x)
		case len(ended) < tgCampEnded:
			ended = append(ended, x)
		}
	}
	h := telegram.HTML("🗂 <b>Campanhas</b>\n")
	if len(open) == 0 {
		h += "\nNenhuma em andamento.\n"
	}
	var kb telegram.Keyboard
	for _, x := range open[:min(len(open), tgCampList)] {
		line, err := a.tgCampLine(ctx, x)
		if err != nil {
			a.tgCampFail(ctx, c, chat, err)
			return
		}
		h += "\n" + line + "\n"
		kb = append(kb, []telegram.Button{tgCampOpen(fmt.Sprintf("nº %d · %s", x.ID, x.Name), x.ID)})
	}
	if n := len(open) - tgCampList; n > 0 {
		h += telegram.Fmt("\n<i>… e mais %d: /campanhas e o número ou o nome.</i>\n", n)
	}
	if len(ended) > 0 {
		h += "\n<b>Encerradas há pouco</b>"
		for _, x := range ended {
			h += "\n" + tgCampIcon(x) + telegram.Fmt(" nº %d · %s · %s", x.ID, x.Name, runLabel(x.State, x.Detail))
		}
		h += "\n" + tgHint("Para abrir uma: /campanhas e o número.")
	}
	a.tgSend(ctx, c, chat, h, kb)
}

// tgCampLine: a campanha em duas linhas, na lista.
func (a *api) tgCampLine(ctx context.Context, x campaign.Campaign) (telegram.HTML, error) {
	h := tgCampIcon(x) + telegram.Fmt(" <b>nº %d · %s</b>", x.ID, x.Name)
	if x.Provider == "apple_business" {
		return h + telegram.Fmt("\nmacOS pelo Apple Business · %s", campaignLabel(x.State)), nil
	}
	v, _, err := a.campaignStatus(ctx, x)
	if err != nil {
		return "", err
	}
	if x.Located() {
		h += "\n"
		if n := x.StageCount(); n > 1 {
			h += telegram.Fmt("etapa %d de %d · ", min(x.CurrentIdx+1, n), n)
		}
		h += telegram.Plain(tgCampCount(campaignSum(v.Progress)))
	}
	if x.State == campaign.StatePaused {
		h += telegram.Fmt("\n<i>%s</i>", tgCampDetail(x, 160))
	}
	return h, nil
}

// tgCampFind: /campanhas com o número ou uma parte do nome.
func (a *api) tgCampFind(ctx context.Context, c *telegram.Client, chat int64, list []campaign.Campaign, arg string) {
	id, _ := strconv.ParseInt(arg, 10, 64)
	needle := foldText(arg)
	var hits []campaign.Campaign
	for _, x := range list {
		if x.ID == id {
			hits = []campaign.Campaign{x}
			break
		}
		if strings.Contains(foldText(x.Name), needle) {
			hits = append(hits, x)
		}
	}
	switch len(hits) {
	case 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("Nenhuma campanha com <b>%s</b> no nome ou no número. /campanhas mostra as abertas.", arg), nil)
	case 1:
		a.tgCampSend(ctx, c, chat, 0, hits[0])
	default:
		h := telegram.Fmt("🗂 <b>%d campanhas</b> com “%s”\n", len(hits), arg)
		var kb telegram.Keyboard
		for _, x := range hits[:min(len(hits), tgCampList)] {
			h += "\n" + tgCampIcon(x) + telegram.Fmt(" nº %d · %s · %s", x.ID, x.Name, runLabel(x.State, x.Detail))
			kb = append(kb, []telegram.Button{tgCampOpen(fmt.Sprintf("nº %d · %s", x.ID, x.Name), x.ID)})
		}
		if n := len(hits) - tgCampList; n > 0 {
			h += telegram.Fmt("\n<i>… e mais %d: escreva mais do nome.</i>", n)
		}
		a.tgSend(ctx, c, chat, h, kb)
	}
}

// tgCampByID: o botão da campanha, na lista ou no canal. msg: a mensagem a atualizar no lugar (0: outra).
func (a *api) tgCampByID(ctx context.Context, c *telegram.Client, chat, msg, id int64) {
	x, ok, err := a.store.Campaign(ctx, id)
	switch {
	case err != nil:
		a.tgCampFail(ctx, c, chat, err)
	case !ok:
		a.tgSend(ctx, c, chat, "A campanha não existe mais.", nil)
	default:
		a.tgCampSend(ctx, c, chat, msg, x)
	}
}

// tgCampSend: o andamento de uma campanha, com o que dá para fazer nela agora.
func (a *api) tgCampSend(ctx context.Context, c *telegram.Client, chat, msg int64, x campaign.Campaign) {
	h, kb, err := a.tgCampText(ctx, x)
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	if msg != 0 {
		a.tgEdit(ctx, c, chat, msg, h, a.tgOnlyMine(ctx, chat, kb))
		return
	}
	a.tgSend(ctx, c, chat, h, kb)
}

func (a *api) tgCampText(ctx context.Context, x campaign.Campaign) (h telegram.HTML, kb telegram.Keyboard, err error) {
	h = tgCampIcon(x) + telegram.Fmt(" <b>nº %d · %s</b>\n", x.ID, x.Name) + telegram.B(runLabel(x.State, x.Detail))
	if x.ArchivedAt != nil {
		h += ", arquivada"
	}
	if x.Provider == "apple_business" {
		h += "\n\nCampanha do macOS pelo Apple Business: o andamento e os comandos ficam no painel."
		return h + a.tgCampLink(x), nil, nil
	}
	v, stageJobs, err := a.campaignStatus(ctx, x)
	if err != nil {
		return "", nil, err
	}
	switch {
	case campaign.IsStored(x.State, x.Detail):
	case x.State == campaign.StateRunning && x.RingDoneAt != nil && x.CurrentIdx+1 < x.StageCount():
		h += telegram.Fmt(": %s terminou, em observação até %s. Depois sai: %s", x.StageLabel(x.CurrentIdx), a.stamp(x.RingDoneAt.Add(x.Observe)), x.StageLabel(x.CurrentIdx+1))
	case x.State != campaign.StateRunning && x.Detail != "":
		h += telegram.Fmt("\n<i>%s</i>", tgCampDetail(x, 500))
	}
	h += telegram.Fmt("\n\n<b>Leva:</b> %s\n<b>Quando:</b> %s", texto.Clip(cmp.Or(x.Target(), typeLabel(x.Type)), 300), tgCampWhen(x))
	if x.Located() {
		h += "\n\n<b>Andamento</b>"
		for i, r := range tgCampStages(v) {
			mark := "○"
			switch {
			case x.State == campaign.StateDone || i < x.CurrentIdx:
				mark = "●"
			case i == x.CurrentIdx && !x.Finished():
				mark = "◉"
			}
			h += telegram.Fmt("\n%s %s: %s", mark, texto.Clip(r.Stage, 120), tgCampCount(r))
		}
		rep, on, err := a.store.CampaignRepeat(ctx, x.Origin())
		if err != nil {
			return "", nil, err
		}
		if on {
			h += telegram.Fmt("\n\n🔁 Repete %s; a próxima em %s", rep.String(), a.stamp(rep.NextAt))
		}
	}
	h += telegram.Fmt("\n\n<i>Criada por %s em %s</i>", cmp.Or(x.CreatedBy, "alguém da TI"), a.stamp(x.CreatedAt)) + a.tgCampLink(x)

	menu := func(text, kind string) telegram.Button {
		now := a.now()
		return telegram.Button{Text: text, Data: "m:" + a.tgStateNow().put(tgAction{Kind: kind, ID: x.ID, Label: text, Expires: now.Add(tgListTTL)}, now)}
	}
	var see []telegram.Button
	if !x.Finished() {
		see = append(see, telegram.Button{Text: "🔄 Atualizar", Data: "u:" + strconv.FormatInt(x.ID, 10)})
	}
	if len(v.Progress) > 1 {
		see = append(see, menu("🏢 Por prédio", tgCampPlaces))
	}
	if n := len(campaignFailed(stageJobs)); n > 0 {
		see = append(see, menu(fmt.Sprintf("⚠️ %s", counted(n, "falhou", "falharam")), tgCampFails))
	}
	if len(see) > 0 {
		kb = append(kb, see)
	}
	return h, kb, nil
}

func (a *api) tgCampLink(x campaign.Campaign) telegram.HTML {
	if a.publicURL == "" {
		return ""
	}
	return "\n\n🔗 " + telegram.Link(fmt.Sprintf("%s/painel/campanhas/%d", strings.TrimRight(a.publicURL, "/"), x.ID), "Abrir no painel")
}

// campaignFailed: o job de cada computador que não recebeu: falhou, foi recusado ou expirou.
func campaignFailed(stageJobs [][]campaign.JobState) (out []campaign.JobState) {
	for _, j := range latestJobs(stageJobs) {
		if slices.Contains([]string{jobs.StateFailed, jobs.StateRejected, jobs.StateExpired, jobs.StateCanceled}, j.State) {
			out = append(out, j)
		}
	}
	slices.SortFunc(out, func(x, y campaign.JobState) int { return cmp.Compare(x.ID, y.ID) })
	return out
}

// tgCampMenu: o que se vê a partir de uma campanha, sem código.
func (a *api) tgCampMenu(ctx context.Context, c *telegram.Client, chat int64, act tgAction) {
	x, ok, err := a.store.Campaign(ctx, act.ID)
	if err == nil && !ok {
		a.tgSend(ctx, c, chat, "A campanha não existe mais.", nil)
		return
	}
	var v campaignView
	var stageJobs [][]campaign.JobState
	if err == nil {
		v, stageJobs, err = a.campaignStatus(ctx, x)
	}
	var h telegram.HTML
	kb := telegram.Keyboard{}
	if err == nil && act.Kind == tgCampFails {
		h, kb, err = a.tgCampFailText(ctx, x, campaignFailed(stageJobs))
	}
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	if act.Kind == tgCampPlaces {
		h = telegram.Fmt("🏢 <b>nº %d por prédio</b>\n", x.ID)
		rows := slices.Clone(v.Progress)
		slices.SortStableFunc(rows, func(p, q campaignProgressRow) int { return cmp.Compare(q.Failed, p.Failed) }) // quem falhou, na frente
		for _, r := range rows[:min(len(rows), tgCampRows)] {
			h += telegram.Fmt("\n<b>%s</b>: %s", texto.Clip(r.Name, 80), tgCampCount(r))
			if r.Next != "—" && r.WaitWindow > 0 {
				h += telegram.Fmt(" · janela %s", r.Next)
			}
		}
		if n := len(rows) - tgCampRows; n > 0 {
			h += telegram.Fmt("\n<i>… e mais %d, no painel.</i>", n)
		}
	}
	kb = append(kb, []telegram.Button{tgCampOpen("‹ Voltar à campanha", x.ID)})
	a.tgSend(ctx, c, chat, h, kb)
}

// tgCampFailText: quem não recebeu e por quê, com o botão que abre cada computador.
func (a *api) tgCampFailText(ctx context.Context, x campaign.Campaign, list []campaign.JobState) (h telegram.HTML, kb telegram.Keyboard, err error) {
	names, err := a.machineNames(ctx)
	if err != nil {
		return "", nil, err
	}
	h = telegram.Fmt("⚠️ <b>nº %d: %s</b>\n", x.ID, counted(len(list), "computador não recebeu", "computadores não receberam"))
	now := a.now()
	for _, j := range list[:min(len(list), tgCampFailN)] {
		name := cmp.Or(names[j.MachineID], short(j.MachineID))
		h += telegram.Fmt("\n<b>%s</b> · %s", name, stateLabel(j.State))
		if j.Slot != "" {
			h += telegram.Fmt(" · %s", j.Slot)
		}
		if d := strings.Join(strings.Fields(wuerr.Annotate(j.Detail)), " "); d != "" {
			h += telegram.Fmt("\n   %s", telegram.ClipTo(d, 200))
		}
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo("💻 "+name, 60),
			Data: "m:" + a.tgStateNow().put(tgAction{Kind: tgShow, A: j.MachineID, Label: name, Expires: now.Add(tgListTTL)}, now)}})
	}
	if n := len(list) - tgCampFailN; n > 0 {
		h += telegram.Fmt("\n\n<i>… e mais %d, no painel.</i>", n)
	}
	return h, kb, nil
}
