package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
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

	tgCampOp     = "campanha-comando" // B: a palavra do comando; com código
	tgCampAgain  = "campanha-de-novo" // a conferência, com os dados desta (ID); só o administrador
	tgCampRepeat = "campanhas-que-repetem"
	tgCampStop   = "parar de repetir" // a palavra do comando (tgCampOp)

	tgCampList  = 10 // em aberto, na lista
	tgCampEnded = 3  // encerradas há pouco, na lista
	tgCampRows  = 25 // prédios numa mensagem
	tgCampFailN = 8  // computadores que falharam, com botão
)

// tgCampOpen: o botão da campanha, pelo número. Não vence: é o que vai no canal.
func tgCampOpen(text string, id int64) telegram.Button {
	return telegram.Button{Text: telegram.ClipTo(text, 60), Data: "k:" + strconv.FormatInt(id, 10)}
}

// TelegramCampaignButton abre a campanha no robô, na conversa de quem tocar: vai no aviso do canal (cmd/server).
func TelegramCampaignButton(id int64) telegram.Button { return tgCampOpen("📋 Ver a campanha", id) }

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
		end := (c.Daily.Start + c.Daily.Duration) % (24 * time.Hour)
		return fmt.Sprintf("todo dia, das %02d:%02d às %02d:%02d", int(c.Daily.Start/time.Hour), int(c.Daily.Start%time.Hour/time.Minute), int(end/time.Hour), int(end%time.Hour/time.Minute))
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
	now := a.now()
	repeats, err := a.store.CampaignRepeats(ctx)
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	if n := len(repeats); n > 0 { // a lista vem pela data
		h += telegram.Fmt("\n🔁 %s; a próxima vez é em %s.\n", counted(n, "campanha repete", "campanhas repetem"), a.stamp(repeats[0].NextAt))
		kb = append(kb, []telegram.Button{{Text: fmt.Sprintf("🔁 As que repetem (%d)", n), Data: "m:" + a.tgStateNow().put(tgAction{Kind: tgCampRepeat, Label: "As que repetem", Expires: now.Add(tgListTTL)}, now)}})
	}
	kb = append(kb, []telegram.Button{{Text: "➕ Nova campanha", Data: "m:" + a.tgStateNow().put(tgAction{Kind: tgCampStart, Label: "Nova campanha", Expires: now.Add(tgListTTL)}, now)}})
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
	repeats := false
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
		if repeats = on; on {
			h += telegram.Fmt("\n\n🔁 Repete %s; a próxima em %s", rep.String(), a.stamp(rep.NextAt))
			if rep.NoteAt != nil {
				h += telegram.Fmt("\n<i>A última não executou: %s</i>", texto.Clip(rep.Note, 200))
			}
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
	ops, hint, err := a.tgCampOps(ctx, x)
	if hint != "" {
		h += "\n\n" + tgHint(hint)
	}
	kb = append(kb, ops...)
	if x.Finished() && x.Located() && x.Type != jobs.TypeUninstall { // a de remover programa nasce na página dele
		kb = append(kb, []telegram.Button{menu("↻ Executar de novo", tgCampAgain)})
	}
	if repeats {
		kb = append(kb, []telegram.Button{a.tgCampButton(x, "⏹ Parar de repetir", tgCampStop, "A que está em andamento segue; nenhuma outra é criada sozinha.")})
	}
	return h, kb, err
}

// tgCampButton: um comando da campanha, com confirmação e código.
func (a *api) tgCampButton(x campaign.Campaign, text, word, label string, items ...[2]string) telegram.Button {
	now := a.now()
	act := tgAction{Kind: tgCampOp, A: tgCampSeen(x), B: word, ID: x.ID, Items: items, Label: fmt.Sprintf("%s a campanha nº %d · %s\n%s", texto.Capital(word), x.ID, x.Name, label), Expires: now.Add(tgListTTL)}
	return telegram.Button{Text: text, Data: "a:" + a.tgStateNow().put(act, now)}
}

// tgCampOps: os comandos que valem no estado de agora. O aviso explica a escolha, quando há uma a fazer.
func (a *api) tgCampOps(ctx context.Context, x campaign.Campaign) (kb telegram.Keyboard, hint string, err error) {
	button := func(text, word, label string, items ...[2]string) telegram.Button {
		return a.tgCampButton(x, text, word, label, items...)
	}
	cancel := button("🚫 Cancelar", "cancelar", "Os jobs que ninguém pegou ainda são cancelados; o que já foi entregue segue. Não tem volta.")
	switch {
	case x.State == campaign.StateRunning:
		kb = telegram.Keyboard{{button("⏸️ Pausar", "pausar", "Nenhuma etapa nova sai; os jobs já criados seguem."), cancel}}
	case x.State == campaign.StatePaused:
		kb = telegram.Keyboard{{button("▶️ Retomar", "retomar", "As falhas da etapa atual ficam aceitas, e a campanha segue."), cancel}}
	case x.ArchivedAt == nil:
		return telegram.Keyboard{{button("🗄 Arquivar", "arquivar", "Sai da lista, sem perder nada.")}}, "", nil
	default:
		return telegram.Keyboard{{button("🗂 Desarquivar", "desarquivar", "Volta para a lista.")}}, "", nil
	}
	list, err := a.resendOptions(ctx, x)
	if err != nil {
		return nil, "", err
	}
	// Os recusados pelo agente tendem a recusar de novo: ficam num botão à parte.
	var again, refused [][2]string
	n, r := 0, 0
	for _, o := range list {
		if o.Value == campaign.ReasonRejected {
			refused, r = append(refused, [2]string{o.Value}), o.N
			continue
		}
		again, n = append(again, [2]string{o.Value}), n+o.N
	}
	const how = "No próximo minuto, o servidor refaz a conta de cada um e manda de novo. O que falhar de novo pausa a campanha."
	if n > 0 {
		kb = append(kb, []telegram.Button{button("🔁 Reenviar para "+counted(n, "que falhou", "que falharam"), "reenviar", counted(n, "computador", "computadores")+". "+how, again...)})
	}
	if r > 0 {
		kb = append(kb, []telegram.Button{button("🔁 Reenviar para "+counted(r, "que recusou", "que recusaram"), "reenviar", counted(r, "computador recusou", "computadores recusaram")+" (assinatura, sistema, versão do agente) e a tendência é recusar de novo. "+how, refused...)})
	}
	if n+r > 0 && x.State == campaign.StatePaused {
		hint = "Retomar aceita as falhas e segue. Reenviar tenta de novo antes de seguir."
	}
	return kb, hint, nil
}

// tgCampSeen: a campanha como a pessoa a viu. Retomar aceita falhas e reenviar manda de novo: valem para o
// que estava na tela, e não para a parada seguinte.
func tgCampSeen(x campaign.Campaign) string {
	if x.State != campaign.StatePaused {
		return x.State
	}
	return x.State + strconv.FormatInt(x.UpdatedAt.UnixMicro(), 10)
}

// tgCampExecute faz o comando, com o código já conferido.
func (a *api) tgCampExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	x, ok, err := a.store.Campaign(ctx, act.ID)
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler a campanha", "error", err, "campaign_id", act.ID)
		return "Erro ao ler a campanha; nada mudou. Tente no painel."
	case !ok:
		return "Nada mudou: a campanha não existe mais."
	case (act.B == "retomar" || act.B == "reenviar") && act.A != tgCampSeen(x):
		return "Nada mudou: a campanha mudou desde que você a abriu. Abra de novo e confira."
	}
	who, n := a.telegramActor(ctx, l), 0
	done := ""
	switch act.B {
	case "pausar":
		_, err = a.changeCampaign(ctx, who, x, campaign.OpPause, act.B)
		done = "Pausada por " + l.Username + ". Os jobs já criados seguem."
	case "retomar":
		_, err = a.changeCampaign(ctx, who, x, campaign.OpResume, act.B)
		done = "Retomada por " + l.Username + ": segue no próximo minuto."
	case "cancelar":
		n, err = a.changeCampaign(ctx, who, x, campaign.OpCancel, act.B)
		done = fmt.Sprintf("Cancelada por %s: %s. O que já foi entregue segue.", l.Username, counted(n, "job cancelado", "jobs cancelados"))
	case "reenviar":
		var reasons []string
		for _, i := range act.Items {
			reasons = append(reasons, i[0])
		}
		err = a.resendCampaign(ctx, who, x, reasons)
		done = "Reenvio pedido por " + l.Username + ": sai no próximo minuto."
	case tgCampStop:
		ok, err = a.stopRepeat(ctx, who, x)
		done = "A campanha não repete mais, por " + l.Username + "."
	case "arquivar", "desarquivar":
		if ok, err = a.archiveCampaign(ctx, who, x, act.B == "arquivar"); err == nil && !ok {
			err = campaign.ErrState
		}
		done = map[string]string{"arquivar": "Arquivada", "desarquivar": "De volta à lista"}[act.B] + ", por " + l.Username + "."
	}
	switch {
	case act.B == tgCampStop && err == nil && !ok:
		return "Nada mudou: a campanha já não repetia."
	case errors.Is(err, campaign.ErrState):
		return "Nada mudou: a campanha está " + runLabel(x.State, x.Detail) + ", e isso não vale nesse estado."
	case errors.Is(err, campaign.ErrChanged):
		return "Nada mudou: a campanha mudou de estado agora há pouco. Abra de novo e confira."
	case err != nil:
		a.logger.Error("Telegram: comandar a campanha", "error", err, "campaign_id", x.ID, "op", act.B)
		return "Erro ao gravar; confira a campanha antes de tentar de novo."
	}
	a.chromeStale()
	return done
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

// tgCampAgainStart: a conferência de uma campanha nova, com os dados de uma que já terminou.
func (a *api) tgCampAgainStart(ctx context.Context, c *telegram.Client, chat, id int64) {
	x, ok, err := a.store.Campaign(ctx, id)
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	if !ok || !x.Finished() || !x.Located() || x.Type == jobs.TypeUninstall {
		a.tgSend(ctx, c, chat, tgWarn("Só dá para executar de novo a campanha que já terminou. A de remover programa, só pelo painel."), nil)
		return
	}
	o, err := a.deployOverview(ctx)
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	v, gone, _, err := a.campaignValues(ctx, o, x) // o problema que ela devolve é só o da de remover programa
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	a.tgDraftStart(ctx, c, chat, v, gone)
}

// tgCampRepeats: as campanhas que repetem, a que sai antes na frente.
func (a *api) tgCampRepeats(ctx context.Context, c *telegram.Client, chat int64) {
	rows, err := a.repeatRows(ctx)
	if err != nil {
		a.tgCampFail(ctx, c, chat, err)
		return
	}
	h := telegram.HTML("🔁 <b>Campanhas que repetem</b>\n")
	if len(rows) == 0 {
		h += "\nNenhuma."
	}
	var kb telegram.Keyboard
	for _, r := range rows[:min(len(rows), tgCampRows)] {
		next := "a próxima em " + r.Next
		if r.Waiting {
			next = "esperando a anterior terminar"
		}
		h += telegram.Fmt("\n<b>nº %d · %s</b>\n%s; %s\n", r.ID, r.Name, r.What, next)
		if r.Note != "" {
			h += telegram.Fmt("<i>A última não executou: %s</i>\n", texto.Clip(r.Note, 200))
		}
		kb = append(kb, []telegram.Button{tgCampOpen(fmt.Sprintf("nº %d · %s", r.ID, r.Name), r.ID)})
	}
	if n := len(rows) - tgCampRows; n > 0 {
		h += telegram.Fmt("\n<i>… e mais %d, no painel.</i>", n)
	}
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
