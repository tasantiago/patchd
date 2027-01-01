package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// O terminal pelo Telegram, com a permissão de quem está na máquina (docs/terminal.md, "Pelo
// Telegram, com a permissão do usuário"). O plantonista pede pelo /maquina, com o motivo e o
// código do autenticador; o agente mostra a pergunta na tela de quem está logado; com o sim,
// a sessão do terminal abre até o prazo e cada /ps ou /cmd vira o job comando de sempre (a
// auditoria grava antes; o registro do terminal guarda o texto e a saída), com a permissão
// dentro: o agente só roda o comando com a permissão que foi dada nele. A saída volta no
// privado de quem pediu.

const (
	tgTermMenu = "terminal-pedir" // o botão do detalhe: pede o motivo
	tgTermAsk  = "terminal"       // depois do motivo e do código: o job terminal-pergunta
	// tgTermTimeout: o tempo máximo de cada comando pelo robô.
	tgTermTimeout = 120
	// tgTermOutput: o fim da saída que vai na mensagem (o Telegram aceita 4.096 caracteres).
	tgTermOutput = 3500
)

// tgTerminalRefusal: por que o terminal pelo robô não serve a esta máquina ("" = serve).
func (a *api) tgTerminalRefusal(ctx context.Context, id string) (string, error) {
	switch {
	case !a.terminalOn():
		return "o terminal está desligado em Configuração › Parâmetros (Terminal do administrador).", nil
	case a.jobKey == nil:
		return "o servidor está sem a chave de jobs.", nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return "", err
	}
	if !slices.Contains(caps, protocol.CapabilityTerminal) || !slices.Contains(caps, protocol.CapabilityTerminalAsk) {
		return "o agente desta máquina não pergunta ao usuário (é anterior a esta versão, foi instalado com -no-terminal ou, no Linux, falta o zenity).", nil
	}
	return "", nil
}

// tgTermStart: o toque em "Terminal": pede o motivo, que aparece na tela da máquina.
func (a *api) tgTermStart(ctx context.Context, c *telegram.Client, chat, from int64, id string) {
	e, found, err := a.tgMachine(ctx, id)
	why := ""
	if err == nil && found {
		why, err = a.tgTerminalRefusal(ctx, id)
	}
	switch {
	case err != nil:
		a.logger.Error("Telegram: conferir o terminal", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, "Não deu para conferir agora; tente de novo em instantes.", nil)
		return
	case !found:
		a.tgSend(ctx, c, chat, "A máquina não está mais no inventário.", nil)
		return
	case why != "":
		a.tgSend(ctx, c, chat, tgWarn("Terminal indisponível: "+why), nil)
		return
	}
	label := "Terminal em " + machineTitle(e)
	msg, err := c.SendMessage(ctx, strconv.FormatInt(chat, 10), tgCard(label, telegram.Fmt(
		"✍️ Escreva o <b>motivo</b> (de %d a %d caracteres). Ele aparece na tela de quem está na máquina, que precisa permitir.\n",
		minTerminalReason, maxTerminalReason)+tgHint("/cancelar desiste.")), nil)
	if err != nil {
		a.logger.Warn("Telegram: mensagem não mandada", "error", err)
		return
	}
	st, now := a.tgStateNow(), a.now()
	st.mu.Lock()
	st.waits[from] = tgWait{Action: tgAction{Kind: tgTermAsk, A: e.ID, Label: label}, ChatID: chat, MsgID: msg.MessageID,
		Expires: now.Add(tgOTPWait), NeedNote: true}
	st.mu.Unlock()
}

// tgTermAskExecute: depois do código, a auditoria e o job terminal-pergunta.
func (a *api) tgTermAskExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	id, reason := act.A, act.Note
	why, err := a.tgTerminalRefusal(ctx, id)
	switch {
	case err != nil:
		a.logger.Error("Telegram: conferir o terminal", "error", err, "machine_id", id)
		return "Erro ao conferir a máquina; nada foi pedido. Tente de novo."
	case why != "":
		return "Nada foi pedido: " + why
	case utf8.RuneCountInString(reason) < minTerminalReason || utf8.RuneCountInString(reason) > maxTerminalReason:
		return "Nada foi pedido: o motivo tem de " + strconv.Itoa(minTerminalReason) + " a " + strconv.Itoa(maxTerminalReason) + " caracteres."
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "Erro ao montar o pedido; nada foi pedido."
	}
	now := a.now()
	p := jobs.TerminalAskParams{Session: hex.EncodeToString(b[:]), Until: now.Add(jobs.TerminalAskFor).UTC(), By: l.Username, Reason: reason}
	if err := p.Validate(); err != nil {
		return "Nada foi pedido: " + err.Error()
	}
	// A auditoria antes de qualquer coisa sair (como o terminal do painel).
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(actx, store.AuditEvent{At: now, Username: l.Username, Source: l.Source, Action: "terminal.pedir", Target: id,
		Detail: "motivo: " + reason + " · " + tgViaTelegram, Remote: "telegram"}); err != nil {
		a.logger.Error("Telegram: terminal não pedido, a auditoria não gravou", "machine_id", id, "error", err)
		return "A auditoria não gravou: nada foi pedido. Tente de novo."
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "Erro ao montar o pedido; nada foi pedido."
	}
	rec, err := jobs.Issue(actx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeTerminalAsk, TTL: jobs.TerminalAskTTL, By: l.Username, Params: raw}, now)
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		return "A máquina foi aposentada ou não existe mais: nada foi pedido."
	case err != nil:
		a.logger.Error("Telegram: criar o pedido do terminal", "error", err, "machine_id", id)
		return "Erro ao criar o pedido; nada foi pedido. Tente de novo."
	}
	if err := a.store.CreateTelegramTerminal(actx, store.TelegramTerminal{JobID: rec.ID, Consent: p.Session, MachineID: id, Username: l.Username,
		Source: l.Source, TelegramID: l.TelegramID, Reason: reason, Until: p.Until, CreatedAt: now}); err != nil {
		_, _ = a.store.CancelJob(actx, rec.ID, "terminal pelo Telegram: o pedido não gravou")
		a.logger.Error("Telegram: gravar o pedido do terminal", "error", err, "job_id", rec.ID)
		return "Erro ao gravar o pedido; nada foi pedido. Tente de novo."
	}
	promise := a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui.")
	a.logger.Warn("terminal pelo Telegram: pedido", "job_id", rec.ID, "machine_id", id, "username", l.Username, "motivo", reason)
	return fmt.Sprintf("Pedido enviado (job %d). A pergunta aparece na tela de quem está na máquina, que tem 1 minuto para responder. %s", rec.ID, promise)
}

// terminalAskSettle grava a resposta do pedido quando o job termina (pelo resultado do
// agente, ou expirado sem a máquina pegar). Com o sim, abre a sessão do terminal até o
// prazo. Idempotente: só o pedido que ainda aguarda muda.
func (a *api) terminalAskSettle(ctx context.Context, job store.JobRow, state, detail string) {
	if job.Type != jobs.TypeTerminalAsk || !jobs.Final(state) {
		return
	}
	t, ok, err := a.store.TelegramTerminalByJob(ctx, job.ID)
	if err != nil || !ok || t.State != store.TGTerminalWaiting {
		if err != nil {
			a.logger.Error("terminal pelo Telegram: ler o pedido", "job_id", job.ID, "error", err)
		}
		return
	}
	now := a.now()
	answer := strings.TrimPrefix(detail, "o agente informou falha: ")
	// "permitido por X até 2026-...Z": o prazo vai na mensagem, no fuso do painel.
	if i := strings.LastIndex(answer, " até "); i > 0 {
		if _, err := time.Parse(time.RFC3339, answer[i+len(" até "):]); err == nil {
			answer = answer[:i]
		}
	}
	if state != jobs.StateDone || !t.Until.After(now) {
		if state == jobs.StateDone {
			answer = "a resposta chegou depois do prazo"
		}
		if state == jobs.StateExpired {
			answer = "a máquina não pegou o pedido a tempo (desligada ou fora da rede)"
		}
		if err := a.store.DecideTelegramTerminal(ctx, job.ID, store.TGTerminalDenied, answer, 0, now); err != nil && !errors.Is(err, store.ErrTGTerminalDecided) {
			a.logger.Error("terminal pelo Telegram: gravar a recusa", "job_id", job.ID, "error", err)
		}
		a.auditTelegram(ctx, t.Username, t.Source, "terminal.negado", t.MachineID, texto.Clip(answer, 300)+" · "+tgViaTelegram)
		return
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	sid, err := a.store.OpenTerminalSession(actx, store.TerminalSession{MachineID: t.MachineID, Username: t.Username,
		Reason: texto.Clip("Telegram, com a permissão da máquina: "+t.Reason, maxTerminalReason+60), Remote: "telegram", OpenedAt: now, ExpiresAt: t.Until})
	if err != nil {
		a.logger.Error("terminal pelo Telegram: a sessão não abriu", "job_id", job.ID, "error", err)
		_ = a.store.DecideTelegramTerminal(actx, job.ID, store.TGTerminalDenied, "o servidor não abriu a sessão: tente de novo", 0, now)
		return
	}
	if err := a.store.DecideTelegramTerminal(actx, job.ID, store.TGTerminalAllowed, answer, sid, now); err != nil {
		a.logger.Error("terminal pelo Telegram: gravar a permissão", "job_id", job.ID, "error", err)
		_ = a.store.SetTerminalSessionExpiry(actx, sid, now)
		return
	}
	a.auditTelegram(actx, t.Username, t.Source, "terminal.abrir", t.MachineID,
		texto.Clip(fmt.Sprintf("sessão #%d · motivo: %s · %s · %s", sid, t.Reason, answer, tgViaTelegram), 1000))
	a.logger.Warn("terminal pelo Telegram: permitido", "job_id", job.ID, "machine_id", t.MachineID, "username", t.Username, "resposta", answer)
	a.mailTerminal(ctx, panel.Session{Username: t.Username, Source: t.Source}, t.MachineID, t.Reason+" (pelo Telegram; "+answer+")", now)
}

// tgTermCommand: /ps COMANDO ou /cmd COMANDO, no terminal aberto deste Telegram.
func (a *api) tgTermCommand(ctx context.Context, c *telegram.Client, m telegram.Message, shell, text string) {
	reply := func(s string) { a.tgSend(ctx, c, m.Chat.ID, tgOutcome(s), nil) }
	l, refusal, err := a.tgAdminAccount(ctx, m.From.ID)
	if err != nil || refusal != "" {
		a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
		return
	}
	now := a.now()
	if why := tgStale(m, now); why != "" {
		reply(why)
		return
	}
	t, ok, err := a.store.ActiveTelegramTerminal(ctx, m.From.ID, now)
	switch {
	case err != nil:
		a.logger.Error("Telegram: ler o terminal aberto", "error", err)
		reply("Não deu para conferir o terminal agora; tente de novo.")
		return
	case !ok || t.Username != l.Username:
		a.tgSend(ctx, c, m.Chat.ID, "ℹ️ Nenhum terminal aberto. Peça em /maquina <i>nome</i> › Terminal: quem está na máquina precisa permitir.", nil)
		return
	}
	if why, err := a.tgTerminalRefusal(ctx, t.MachineID); err != nil || why != "" {
		if err != nil {
			a.logger.Error("Telegram: conferir o terminal", "error", err)
			why = "não deu para conferir a máquina."
		}
		reply("Nada foi enviado: " + why)
		return
	}
	shells := a.terminalShells(ctx, t.MachineID)
	if !slices.Contains(shells, shell) {
		a.tgSend(ctx, c, m.Chat.ID, tgWarn("Esta máquina não tem esse interpretador. "+tgTermUsage(shells)), nil)
		return
	}
	p := jobs.CommandParams{Shell: shell, Command: strings.TrimSpace(text), TimeoutSec: tgTermTimeout, Consent: t.Consent}
	if err := p.Validate(); err != nil {
		a.tgSend(ctx, c, m.Chat.ID, tgWarn(fmt.Sprintf("Comando inválido: uma linha, até %d caracteres. ", jobs.MaxCommandLen)+tgTermUsage(shells)), nil)
		return
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	// A mesma mensagem não roda duas vezes: o Telegram entrega de novo o que o servidor não chegou a confirmar.
	if first, err := a.tgFirstTime(actx, m, now); err != nil {
		a.logger.Error("Telegram: comando não enviado, não deu para saber se é repetido", "error", err)
		reply("Não deu para conferir o comando agora: nada foi enviado. Tente de novo.")
		return
	} else if !first {
		a.logger.Warn("Telegram: comando repetido ignorado", "username", l.Username, "message_id", m.MessageID)
		return
	}
	// 1. A auditoria, com o texto: sem ela, nada sai.
	if err := a.store.RecordAudit(actx, store.AuditEvent{At: now, Username: l.Username, Source: l.Source, Action: "terminal.comando", Target: t.MachineID,
		Detail: texto.Clip(fmt.Sprintf("sessão #%d · %s · %d s · %s · %s", t.SessionID, shellLabel(shell), p.TimeoutSec, tgViaTelegram, p.Command), 2000),
		Remote: "telegram"}); err != nil {
		a.logger.Error("Telegram: comando não enviado, a auditoria não gravou", "machine_id", t.MachineID, "error", err)
		reply("A auditoria não gravou: nada foi enviado. Tente de novo.")
		return
	}
	// 2. O job assinado, com a permissão dentro.
	raw, err := json.Marshal(p)
	if err != nil {
		reply("Erro ao montar o comando; nada foi enviado.")
		return
	}
	rec, err := jobs.Issue(actx, a.store, a.jobKey, jobs.Request{MachineID: t.MachineID, Type: jobs.TypeCommand, TTL: jobs.CommandTTL, By: l.Username, Params: raw}, now)
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		reply("A máquina foi aposentada; nada foi enviado.")
		return
	case err != nil:
		a.logger.Error("Telegram: criar o job do comando", "error", err)
		reply("Erro ao criar o comando; nada foi enviado. Tente de novo.")
		return
	}
	// 3. O registro do terminal (sem ele, o job é cancelado).
	if _, err := a.store.CreateTerminalCommand(actx, store.TerminalCommand{SessionID: t.SessionID, MachineID: t.MachineID, Username: l.Username,
		Remote: "telegram", Shell: shell, Command: p.Command, TimeoutSec: p.TimeoutSec, JobID: rec.ID, CreatedAt: now}); err != nil {
		_, _ = a.store.CancelJob(actx, rec.ID, "terminal pelo Telegram: o registro do comando não gravou")
		a.logger.Error("Telegram: registrar o comando", "error", err)
		reply("Erro ao registrar o comando; nada foi enviado. Tente de novo.")
		return
	}
	promise := a.tgWatchJob(ctx, l, t.MachineID, rec.ID, "A saída vem aqui.")
	a.logger.Warn("terminal pelo Telegram: comando enviado", "machine_id", t.MachineID, "username", l.Username, "shell", shell,
		"job_id", rec.ID, "comando", p.Command)
	a.tgSend(ctx, c, m.Chat.ID, telegram.Fmt("▶️ <b>Job %d</b> enviado (%s, até %d s). %s", rec.ID, shellLabel(shell), p.TimeoutSec, promise), nil)
}

// tgTermEnd: /fim encerra o terminal aberto deste Telegram.
func (a *api) tgTermEnd(ctx context.Context, c *telegram.Client, m telegram.Message) {
	l, refusal, err := a.tgAdminAccount(ctx, m.From.ID)
	if err != nil || refusal != "" {
		a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
		return
	}
	now := a.now()
	t, ok, err := a.store.ActiveTelegramTerminal(ctx, m.From.ID, now)
	if err == nil && ok {
		_, err = a.store.EndTelegramTerminal(ctx, t.JobID, now)
		if err == nil && t.SessionID != 0 {
			err = a.store.SetTerminalSessionExpiry(ctx, t.SessionID, now)
		}
	}
	switch {
	case err != nil:
		a.logger.Error("Telegram: encerrar o terminal", "error", err)
		a.tgSend(ctx, c, m.Chat.ID, "Não deu para encerrar agora; tente de novo.", nil)
	case !ok:
		a.tgSend(ctx, c, m.Chat.ID, "Nenhum terminal aberto.", nil)
	default:
		a.auditTelegram(ctx, l.Username, l.Source, "terminal.fechar", t.MachineID, fmt.Sprintf("sessão #%d · %s", t.SessionID, tgViaTelegram))
		a.tgSend(ctx, c, m.Chat.ID, "🔒 <b>Terminal encerrado.</b>\n"+tgHint("Para outro, peça de novo pelo /maquina (a pessoa da máquina precisa permitir)."), nil)
	}
}

// tgTermResultText: o resultado do pedido e dos comandos, para a mensagem no privado. ready
// falso: o resultado ainda não está gravado (a próxima passada manda).
func (a *api) tgTermResultText(ctx context.Context, j store.JobRow, title string) (text telegram.HTML, ready bool, err error) {
	switch j.Type {
	case jobs.TypeTerminalAsk:
		a.terminalAskSettle(ctx, j, j.State, j.Detail) // expirado sem resultado do agente
		t, ok, err := a.store.TelegramTerminalByJob(ctx, j.ID)
		switch {
		case err != nil:
			return "", false, err
		case !ok:
			return "", true, nil // sem o pedido gravado: nada a dizer
		case t.State == store.TGTerminalWaiting:
			return "", false, nil
		}
		if t.State == store.TGTerminalDenied {
			return telegram.Fmt("🔒 <b>Terminal em %s não permitido</b>: %s.", title, t.Answer), true, nil
		}
		return telegram.Fmt("🔓 <b>Terminal em %s aberto</b> até %s (%s).\n\n%s\n<i>Cada comando roda como administrador (SYSTEM ou root), até %d s, fica registrado, e a saída vem aqui.</i> /fim encerra.",
			title, a.stamp(t.Until), t.Answer, tgTermUsage(a.terminalShells(ctx, j.MachineID)), tgTermTimeout), true, nil
	case jobs.TypeCommand:
		list, err := a.store.TerminalCommands(ctx, store.TerminalFilter{JobID: j.ID, Limit: 1})
		if err != nil {
			return "", false, err
		}
		if len(list) == 0 {
			return "", false, nil
		}
		cmd := list[0]
		if cmd.FinishedAt == nil && j.State != jobs.StateExpired && j.State != jobs.StateCanceled {
			return "", false, nil // o job fechou, a saída ainda não foi gravada
		}
		mark, how := "✅", stateLabel(j.State)
		switch {
		case cmd.ExitCode != nil:
			how = fmt.Sprintf("código de saída %d", *cmd.ExitCode)
			if *cmd.ExitCode != 0 {
				mark = "⚠️"
			}
		case j.State != jobs.StateDone:
			mark = "❌"
		}
		h := telegram.Fmt("%s <b>Job %d</b> em <b>%s</b> · %s\n<code>%s&gt; %s</code>", mark, j.ID, title, how, shellLabel(cmd.Shell), texto.Clip(cmd.Command, 300))
		if cmd.Note != "" && cmd.ExitCode == nil {
			h += "\n" + tgHint(texto.Clip(cmd.Note, 300))
		}
		out := strings.TrimRight(cmd.Output, "\n ")
		switch {
		case out == "" && cmd.FinishedAt != nil:
			h += "\n" + tgHint("(sem saída)")
		case out != "":
			if n := utf8.RuneCountInString(out); n > tgTermOutput {
				r := []rune(out)
				out = string(r[n-tgTermOutput:])
				h += "\n" + tgHint("… o começo foi cortado; a saída inteira fica em Configuração › Histórico de alterações › Comandos do terminal")
			} else if cmd.Truncated {
				h += "\n" + tgHint("… o agente cortou o começo")
			}
			h += "\n" + telegram.Pre(out)
		}
		return h, true, nil
	}
	return "", false, nil
}

// tgTermUsage: os comandos do robô para os interpretadores da máquina.
func tgTermUsage(shells []string) string {
	var parts []string
	for _, sh := range shells {
		switch sh {
		case jobs.ShellPowerShell:
			parts = append(parts, "/ps COMANDO roda no PowerShell")
		case jobs.ShellCmd:
			parts = append(parts, "/cmd COMANDO, no cmd")
		case jobs.ShellBash:
			parts = append(parts, "/sh COMANDO roda no bash")
		}
	}
	return strings.Join(parts, "; ") + "."
}
