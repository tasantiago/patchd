package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// A correção e o reinício pelo robô (o plantão do suporte). A correção é um pacote de
// scripts liberado para o plantão no painel (Ferramentas avançadas › Pacotes de scripts), sempre com o Run e os
// parâmetros salvos; o reinício é o do painel, com aviso na tela, só com reinício pendente
// (o agente confere de novo na hora). Os dois passam pela confirmação e pelo código.

const (
	tgScriptMenu = "script-lista" // o botão "Executar correção (script)" do detalhe
	tgScript     = "script"       // um pacote: A a máquina, ID o pacote
	tgRebootMenu = "reiniciar-lista"
	tgReboot     = "reiniciar" // A a máquina, B o aviso em minutos
	tgMaxScripts = 10
)

// tgRebootDelays: os avisos oferecidos pelo robô (um subconjunto dos do painel).
var tgRebootDelays = []int{5, 15}

// tgOnCallScripts: os pacotes liberados para o plantão que servem ao sistema da máquina,
// com o Run salvo válido.
func (a *api) tgOnCallScripts(ctx context.Context, e equip) ([]store.ScriptBundle, error) {
	list, err := a.store.ScriptBundles(ctx)
	if err != nil {
		return nil, err
	}
	osOf := machineOS(e.OS)
	var out []store.ScriptBundle
	for _, b := range list {
		if !b.OnCall {
			continue
		}
		if p, err := savedScriptParams(b); err == nil && osOf != "" && p.OS() == osOf {
			out = append(out, b)
		}
	}
	return out, nil
}

// tgScriptMenuSend: a lista dos pacotes do plantão para a máquina.
func (a *api) tgScriptMenuSend(ctx context.Context, c *telegram.Client, chat int64, id string) {
	e, found, err := a.tgMachine(ctx, id)
	var list []store.ScriptBundle
	if err == nil && found {
		list, err = a.tgOnCallScripts(ctx, e)
	}
	switch {
	case err != nil:
		a.logger.Error("Telegram: listar os pacotes do plantão", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, "Não deu para montar a lista agora; tente de novo em instantes.", nil)
		return
	case !found:
		a.tgSend(ctx, c, chat, "A máquina não está mais no inventário.", nil)
		return
	case len(list) == 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("🛠 Nenhum pacote de correção liberado para o plantão serve a <b>%s</b>.\n\n", machineTitle(e))+
			tgHint("Quem cuida do patchd libera um pacote em Ferramentas avançadas › Pacotes de scripts (Plantão), com o Run e os parâmetros salvos."), nil)
		return
	}
	st, now := a.tgStateNow(), a.now()
	var kb telegram.Keyboard
	for i, b := range list {
		if i == tgMaxScripts {
			break
		}
		label := "Executar " + b.Name + " (" + b.Entry + ") em " + machineTitle(e)
		if b.Note != "" {
			label += "\n" + b.Note
		}
		tok := st.put(tgAction{Kind: tgScript, A: e.ID, ID: b.ID, Label: label, Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo(b.Name, 60), Data: "a:" + tok}})
	}
	text := telegram.Fmt("🛠 <b>Correções liberadas para %s</b> (%d)\nRodam como SYSTEM/root, no próximo contato. Toque numa para pedir:", machineTitle(e), len(list))
	if len(list) > tgMaxScripts {
		text += telegram.Fmt("\n<i>(as primeiras %d; as outras pelo painel)</i>", tgMaxScripts)
	}
	a.tgSend(ctx, c, chat, text, kb)
}

// tgScriptExecute: o job script do pacote, conferido de novo (liberado, Run salvo, sistema).
func (a *api) tgScriptExecute(ctx context.Context, l store.TelegramLink, id string, bundleID int64) string {
	if a.jobKey == nil {
		return "Sem a chave de jobs neste servidor: nada foi pedido."
	}
	b, ok, err := a.store.ScriptBundle(ctx, bundleID)
	if err != nil {
		a.logger.Error("Telegram: ler o pacote", "error", err, "bundle", bundleID)
		return "Erro ao ler o pacote; nada foi pedido. Tente no painel."
	}
	if !ok || !b.OnCall {
		return "Nada foi pedido: o pacote não está mais liberado para o plantão."
	}
	p, err := savedScriptParams(b)
	if err != nil {
		return "Nada foi pedido: a configuração salva do pacote não forma um job (veja Ferramentas avançadas › Pacotes de scripts)."
	}
	e, found, err := a.tgMachine(ctx, id)
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler a máquina", "error", err, "machine_id", id)
		return "Erro ao ler a máquina; nada foi pedido. Tente no painel."
	case !found:
		return "A máquina não está mais no inventário: nada foi pedido."
	case machineOS(e.OS) != p.OS():
		return "Nada foi pedido: o pacote não serve ao sistema desta máquina."
	}
	open, err := a.openJob(ctx, id, jobs.TypeScript)
	if err != nil {
		a.logger.Error("Telegram: procurar job em aberto", "error", err, "machine_id", id)
		return "Erro ao conferir os jobs da máquina; nada foi pedido. Tente no painel."
	}
	if open > 0 {
		return fmt.Sprintf("Já existe um script em aberto nesta máquina (job %d): espere ele terminar. Nada novo foi pedido.", open)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		a.logger.Error("Telegram: montar o job", "error", err)
		return "Erro ao montar o job; nada foi pedido."
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeScript, TTL: scriptJobTTL, By: l.Username, Params: raw}, a.now())
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		return "A máquina foi aposentada ou não existe mais: nada foi pedido."
	case err != nil:
		a.logger.Error("Telegram: criar job", "error", err, "machine_id", id)
		return "Erro ao criar o job; nada foi pedido. Tente no painel."
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "bundle", b.Name, "entry", p.Entry, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "script.executar", b.Name+" · "+p.Entry,
		fmt.Sprintf("job %d · máquina %s · %s", rec.ID, id, tgViaTelegram))
	return fmt.Sprintf("Pedido por %s: job %d (%s). A máquina roda no próximo contato. %s", l.Username, rec.ID, b.Name,
		a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui quando terminar."))
}

// tgRebootMenuSend: o reinício da máquina, com quem está usando e os avisos.
func (a *api) tgRebootMenuSend(ctx context.Context, c *telegram.Client, chat int64, id string) {
	e, found, err := a.tgMachine(ctx, id)
	pending, asked := false, false
	if err == nil && found {
		pending, asked, err = a.canRestart(ctx, id)
	}
	active := 0
	if err == nil && found && pending {
		var h store.HostState
		var ok bool
		if h, ok, err = a.store.HostState(ctx, id); err == nil && ok && h.State != nil {
			active = activeSessions(h.State.Users)
		}
	}
	switch {
	case err != nil:
		a.logger.Error("Telegram: conferir o reinício", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, "Não deu para conferir agora; tente de novo em instantes.", nil)
		return
	case !found:
		a.tgSend(ctx, c, chat, "A máquina não está mais no inventário.", nil)
		return
	case !pending:
		a.tgSend(ctx, c, chat, telegram.Fmt("ℹ️ A última busca de <b>%s</b> não mostra reinício pendente: o patchd só reinicia quando a máquina precisa ", machineTitle(e))+
			"(no painel também). Se acabou de instalar algo, use <i>Buscar atualizações agora</i> e tente depois.", nil)
		return
	}
	who := "Ninguém conectado na última coleta."
	if active > 0 {
		who = fmt.Sprintf("Atenção: %d sessão(ões) ativa(s) na última coleta. Quem está usando vê o aviso na tela e perde o que não salvar.", active)
	}
	title := "Reinício pendente em"
	if asked { // docs/macos.md
		title = "Reiniciar o Mac"
		if active > 0 {
			who = fmt.Sprintf("%d sessão(ões) ativa(s) na última coleta. Quem está usando vê o aviso; se algo ficar por salvar, o Mac não reinicia, e o resultado diz qual programa segurou.", active)
		}
	}
	st, now := a.tgStateNow(), a.now()
	var kb telegram.Keyboard
	for _, d := range tgRebootDelays {
		label := fmt.Sprintf("Reiniciar %s com aviso de %d min\n%s", machineTitle(e), d, who)
		tok := st.put(tgAction{Kind: tgReboot, A: e.ID, B: strconv.Itoa(d), Label: label, Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: fmt.Sprintf("Reiniciar com aviso de %d min", d), Data: "a:" + tok}})
	}
	a.tgSend(ctx, c, chat, telegram.Fmt("🔄 <b>%s %s</b>\n%s\n\nO aviso aparece na tela e o reinício sai no fim dele:", title, machineTitle(e), who), kb)
}

// tgRebootExecute: o job reboot do painel ("agora", com o aviso escolhido), conferido de novo.
func (a *api) tgRebootExecute(ctx context.Context, l store.TelegramLink, id, delayText string) string {
	if a.jobKey == nil {
		return "Sem a chave de jobs neste servidor: nada foi pedido."
	}
	delay, err := strconv.Atoi(delayText)
	if err != nil || !slices.Contains(tgRebootDelays, delay) {
		return "Aviso inválido: nada foi pedido."
	}
	pending, asked, err := a.canRestart(ctx, id)
	if err != nil {
		a.logger.Error("Telegram: conferir reinício pendente", "error", err, "machine_id", id)
		return "Erro ao conferir a máquina; nada foi pedido. Tente no painel."
	}
	if !pending {
		return "Nada foi pedido: a máquina não tem mais reinício pendente."
	}
	open, err := a.openJob(ctx, id, jobs.TypeReboot)
	if err != nil {
		a.logger.Error("Telegram: procurar job em aberto", "error", err, "machine_id", id)
		return "Erro ao conferir os jobs da máquina; nada foi pedido. Tente no painel."
	}
	if open > 0 {
		return fmt.Sprintf("Já existe um reinício em aberto para esta máquina (job %d): nada novo foi pedido.", open)
	}
	active := 0
	if h, ok, err := a.store.HostState(ctx, id); err == nil && ok && h.State != nil {
		active = activeSessions(h.State.Users)
	}
	params, err := restartParams(delay, asked, false)
	if err != nil {
		a.logger.Error("Telegram: montar o reinício", "error", err)
		return "Erro ao montar o reinício; nada foi pedido."
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeReboot, TTL: panelRebootTTL, By: l.Username, Params: params}, a.now())
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		return "A máquina foi aposentada ou não existe mais: nada foi pedido."
	case err != nil:
		a.logger.Error("Telegram: criar job", "error", err, "machine_id", id)
		return "Erro ao criar o job; nada foi pedido. Tente no painel."
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "delay_min", delay, "sessoes_ativas", active, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "job.criar", id,
		fmt.Sprintf("job %d · %s · aviso %d min · sessões ativas %d · %s", rec.ID, typeLabel(rec.Type), delay, active, tgViaTelegram))
	return fmt.Sprintf("Reinício pedido por %s: job %d. No próximo contato a máquina mostra o aviso de %d min e reinicia. %s", l.Username, rec.ID, delay,
		a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui quando terminar."))
}
