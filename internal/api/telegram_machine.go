package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// /maquina (docs/telegram.md, "Plantão"): a consulta rápida de uma máquina pelo robô, com o
// que o plantonista precisa (situação, último contato, IP, quem está nela, pendências) e o
// botão "Buscar atualizações agora", o mesmo job do painel (confirmação e código, auditado).

const (
	tgShow           = "ver"    // o botão de uma máquina na lista: mostra o detalhe
	tgRescan         = "buscar" // o job rescan, como o "Buscar agora" do painel
	tgMaxMachineList = 8
)

// complianceWord: a situação da máquina, para o texto.
func complianceWord(state string) string {
	switch state {
	case "em_dia":
		return "em dia"
	case "faltando":
		return "faltando atualizações"
	case "reboot_pendente":
		return "reinício pendente"
	case "sem_dado_recente":
		return "sem contato recente"
	}
	return "desconhecida"
}

// tgFindMachines: as máquinas da busca, como a busca rápida do painel (o começo do ID, o nome
// inteiro, depois qualquer campo).
func (a *api) tgFindMachines(ctx context.Context, q string) ([]equip, error) {
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	all := buildEquip(rows, a.now())
	if assets, err := a.assetMap(ctx); err == nil {
		withAssets(all, assets)
	}
	needle := strings.ToLower(q)
	var byID, exact []equip
	for _, e := range all {
		if len(needle) >= 4 && strings.HasPrefix(strings.ToLower(e.ID), needle) {
			byID = append(byID, e)
		}
		if strings.EqualFold(e.Name, q) {
			exact = append(exact, e)
		}
	}
	switch {
	case len(byID) == 1:
		return byID, nil
	case len(exact) == 1:
		return exact, nil
	}
	found := filterEquip(all, equipQuery{Field: "todos", Q: q})
	sortEquip(found, "nome", false)
	return found, nil
}

// tgMachine: uma máquina pelo ID (o botão da lista).
func (a *api) tgMachine(ctx context.Context, id string) (equip, bool, error) {
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return equip{}, false, err
	}
	all := buildEquip(rows, a.now())
	if assets, err := a.assetMap(ctx); err == nil {
		withAssets(all, assets)
	}
	for _, e := range all {
		if e.ID == id {
			return e, true, nil
		}
	}
	return equip{}, false, nil
}

func machineTitle(e equip) string {
	n := e.Name
	if n == "" {
		n = short(e.ID)
	}
	if e.IP != "" {
		n += " (" + e.IP + ")"
	}
	return n
}

// machineButton: a máquina numa lista de botões, com quem está nela: quem atende procura pela pessoa.
func machineButton(e equip) string {
	mark, who := "⚪ ", ""
	if e.Online {
		mark = "🟢 "
	}
	if u := e.userKey(); u != "" {
		who = " · " + u
	}
	return mark + machineTitle(e) + who
}

// tgMachineText: o detalhe para o plantonista.
func (a *api) tgMachineText(ctx context.Context, e equip) telegram.HTML {
	var b strings.Builder
	add := func(h telegram.HTML) { b.WriteString(string(h) + "\n") }
	// O que não deu para ler é dito no fim: a linha que some calada parece "está tudo certo".
	var unread []string
	read := func(what string, err error) bool {
		if err != nil {
			a.logger.Warn("Telegram: detalhe do computador incompleto", "op", what, "error", err, "machine_id", e.ID)
			unread = append(unread, what)
		}
		return err == nil
	}
	name := e.Name
	if name == "" {
		name = short(e.ID)
	}
	head := "🖥 " + telegram.B(name)
	if e.IP != "" {
		head += telegram.Fmt(" (%s)", e.IP)
	}
	add(head + " · " + telegram.Code(short(e.ID)))
	if e.OS != "" {
		add(telegram.Fmt("💻 %s", e.OS))
	}
	on, state := a.presence(e)
	switch {
	case on:
		add("🟢 Ligado agora")
	case !e.LastSeen.IsZero():
		add(telegram.Fmt("⚪ %s (%s)", strings.ToUpper(state[:1])+state[1:], a.stamp(e.LastSeen)))
	default:
		add("⚪ Último contato: nunca")
	}
	if s, err := a.stalledNote(ctx, e.ID, e.LastSeen); read("se o agente parou", err) && s != "" {
		add(telegram.Fmt("🔌 %s", s))
	}
	if l, err := a.sameNameAs(ctx, e.ID); read("se outro computador tem este nome", err) && len(l) > 0 {
		add(telegram.Fmt("⚠️ Outro computador também tem este nome: %s, registrado em %s. Confira o serial antes de mandar algo", l[0].Short, l[0].Since))
	}
	if s, err := a.recoveryNote(ctx, e.ID); read("as recuperações do agente", err) && s != "" {
		add(telegram.Fmt("🩺 %s", s))
	}
	if s := centralNote(e.Central, a.now()); s != "" {
		add(telegram.Fmt("🛡 %s", s))
	}
	if len(e.Users) > 0 {
		var us []string
		for _, u := range e.Users {
			n := u.Account
			if u.DisplayName != "" {
				n = u.DisplayName + " (" + u.Account + ")"
			}
			if !u.Active {
				n += ", desconectado"
			}
			us = append(us, n)
		}
		add(telegram.Fmt("👤 %s", strings.Join(us, "; ")))
	}
	if l := e.localText(); l != "" {
		add(telegram.Fmt("📍 %s", l))
	}
	if a.compliance != nil {
		if d, ok, err := a.compliance.Detail(ctx, e.ID); read("a situação das atualizações", err) && ok {
			icon := map[string]string{"em dia": "✅", "faltando atualizações": "⚠️", "reinício pendente": "🔄", "sem contato recente": "⏸"}[complianceWord(d.State)]
			if icon == "" {
				icon = "❔"
			}
			line := telegram.Fmt("%s Situação: <b>%s</b>", icon, complianceWord(d.State))
			if d.Pending > 0 {
				unit := d.PendingUnit
				if unit == "" {
					unit = "pendência(s)"
				}
				line += telegram.Fmt(" · %d %s", d.Pending, unit)
				if d.Exploited > 0 {
					line += telegram.Fmt(", <b>%d com exploração conhecida</b>", d.Exploited)
				}
			}
			add(line)
			for i, r := range d.Reasons {
				if i == 2 {
					break
				}
				add(telegram.Fmt("   • %s", r))
			}
		}
	}
	if h, err := a.tgIsolationLine(ctx, e.ID); read("se está isolado da rede", err) && h != "" {
		add(h)
	}
	if h, err := a.tgMissingLine(ctx, e.ID); read("se está desaparecido", err) && h != "" {
		add(h)
	}
	if h, err := a.tgProvLine(ctx, e.ID); read("a ficha do provisionamento", err) && h != "" {
		add(h)
	}
	if h, err := a.tgPinnedNotes(ctx, e.ID); read("as anotações", err) && h != "" {
		add(h)
	}
	if l, err := a.machineForbidden(ctx, e.ID); read("os programas não autorizados", err) {
		var names []string
		for _, f := range l {
			if !f.Allowed {
				names = append(names, f.Name)
			}
		}
		if len(names) > 0 {
			add(telegram.Fmt("⛔ Não autorizado: %s", telegram.ClipTo(strings.Join(names, ", "), 200)))
		}
	}
	if len(unread) > 0 {
		add(telegram.Fmt("❔ <b>Não deu para ler agora:</b> %s", strings.Join(unread, "; ")))
	}
	if a.publicURL != "" {
		add("🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+machinePath(e.ID), "Abrir no painel"))
	}
	return telegram.HTML(strings.TrimRight(b.String(), "\n"))
}

// tgMachineCommand: /maquina TEXTO.
func (a *api) tgMachineCommand(ctx context.Context, c *telegram.Client, chat int64, q string) {
	a.tgPickMachine(ctx, c, chat, "/maquina", q, tgShow, func(e equip) { a.tgSendMachine(ctx, c, chat, e) })
}

// tgPickMachine procura a máquina do comando: com uma só, one; com várias, a lista de botões
// da ação kind (o "m:" de cada uma).
func (a *api) tgPickMachine(ctx context.Context, c *telegram.Client, chat int64, cmd, q, kind string, one func(equip)) {
	q = strings.TrimSpace(q)
	if q == "" {
		a.tgSend(ctx, c, chat, telegram.Fmt("Use %s <i>nome</i> (ou o IP, o usuário, o começo do ID).", cmd), nil)
		return
	}
	if len([]rune(q)) > maxSearchLen {
		q = string([]rune(q)[:maxSearchLen])
	}
	found, err := a.tgFindMachines(ctx, q)
	if err != nil {
		a.logger.Error("Telegram: procurar máquina", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para procurar agora; tente de novo em instantes."), nil)
		return
	}
	st, now := a.tgStateNow(), a.now()
	switch {
	case len(found) == 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("🔍 Nenhuma máquina com <b>%s</b>.", q), nil)
	case len(found) == 1:
		one(found[0])
	default:
		var kb telegram.Keyboard
		for i, e := range found {
			if i == tgMaxMachineList {
				break
			}
			tok := st.put(tgAction{Kind: kind, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
			kb = append(kb, []telegram.Button{{Text: telegram.ClipTo(machineButton(e), 60), Data: "m:" + tok}})
		}
		text := telegram.Fmt("🔍 %d máquina(s) com <b>%s</b>. Toque numa:", len(found), q)
		if len(found) > tgMaxMachineList {
			text += telegram.Fmt("\n<i>(as primeiras %d; refine a busca para as outras)</i>", tgMaxMachineList)
		}
		a.tgSend(ctx, c, chat, text, kb)
	}
}

// tgSendMachine manda o detalhe com o botão da busca.
func (a *api) tgSendMachine(ctx context.Context, c *telegram.Client, chat int64, e equip) {
	st, now := a.tgStateNow(), a.now()
	on, _ := a.presence(e)
	var kb telegram.Keyboard
	if !on {
		if a.jobKey != nil {
			kb = append(kb, a.tgActionButton(e, "a:", tgWake, "⚡ Ligar pela rede", "Ligar pela rede"))
		}
		if row := a.tgReturnButton(ctx, e, chat); row != nil {
			kb = append(kb, row)
		}
	}
	if a.jobKey != nil {
		tok := st.put(tgAction{Kind: tgRescan, A: e.ID, Label: "Buscar atualizações agora em " + machineTitle(e), Expires: now.Add(tgListTTL)}, now)
		caps, err := a.store.MachineCapabilities(ctx, e.ID)
		if err != nil {
			a.logger.Warn("Telegram: ler o que o agente sabe fazer", "error", err, "machine_id", e.ID)
		}
		if slices.Contains(caps, protocol.CapabilityDiagnose) {
			diag := st.put(tgAction{Kind: tgDiagnose, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
			kb = append(kb, []telegram.Button{{Text: "🩺 Diagnóstico", Data: "m:" + diag}})
		}
		if slices.Contains(caps, protocol.CapabilityQuickFix) {
			fix := st.put(tgAction{Kind: tgFixMenu, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
			kb = append(kb, []telegram.Button{{Text: "🔧 Correções rápidas", Data: "m:" + fix}})
		}
		if on && slices.Contains(caps, protocol.CapabilityMessage) {
			kb = append(kb, a.tgActionButton(e, "a:", tgMessageAct, "💬 Recado na tela", "Recado na tela de"))
		}
		if row := a.tgIsolationButton(ctx, e, caps); row != nil {
			kb = append(kb, row)
		}
		if _, ok, err := a.store.Posture(ctx, e.ID); err == nil && ok {
			sec := st.put(tgAction{Kind: tgSecurity, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
			kb = append(kb, []telegram.Button{{Text: "🛡 Segurança", Data: "m:" + sec}})
		}
		kb = append(kb, []telegram.Button{{Text: "Buscar atualizações agora", Data: "a:" + tok}})
		if a.tpManifest != nil {
			tok := st.put(tgAction{Kind: tgInstallMenu, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
			kb = append(kb, []telegram.Button{{Text: "Instalar ou atualizar programa", Data: "m:" + tok}})
		}
		tok = st.put(tgAction{Kind: tgScriptMenu, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: "Executar correção (script)", Data: "m:" + tok}})
		tok = st.put(tgAction{Kind: tgRebootMenu, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: "Reiniciar com aviso", Data: "m:" + tok}})
		if why, err := a.tgTerminalRefusal(ctx, e.ID); err == nil && why == "" {
			tok = st.put(tgAction{Kind: tgTermMenu, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
			kb = append(kb, []telegram.Button{{Text: "Terminal (pede permissão ao usuário)", Data: "m:" + tok}})
		}
	}

	tok := st.put(tgAction{Kind: tgMachineNote, A: e.ID, Label: "Anotar em " + machineTitle(e), Expires: now.Add(tgListTTL)}, now)
	kb = append(kb, []telegram.Button{{Text: "📝 Anotar", Data: "a:" + tok}})
	if row := a.tgMissingButton(ctx, e); row != nil {
		kb = append(kb, row)
	}
	tok = st.put(tgAction{Kind: tgTicketText, A: e.ID, Label: machineTitle(e), Expires: now.Add(tgListTTL)}, now)
	kb = append(kb, []telegram.Button{{Text: "📋 Resumo para o chamado", Data: "m:" + tok}})
	a.tgSend(ctx, c, chat, a.tgMachineText(ctx, e), kb)
}

// tgRescanExecute: o job rescan, como o painel (sem repetir o que já está em aberto).
func (a *api) tgRescanExecute(ctx context.Context, l store.TelegramLink, id string) string {
	if a.jobKey == nil {
		return "Sem a chave de jobs neste servidor: nada foi pedido."
	}
	open, err := a.openJob(ctx, id, jobs.TypeRescan)
	if err != nil {
		a.logger.Error("Telegram: procurar job em aberto", "error", err, "machine_id", id)
		return "Erro ao conferir os jobs da máquina; nada foi pedido. Tente no painel."
	}
	if open > 0 {
		return fmt.Sprintf("Já existe uma busca em aberto para esta máquina (job %d): nada novo foi pedido.", open)
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeRescan, TTL: panelRescanTTL, By: l.Username}, a.now())
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		return "A máquina foi aposentada ou não existe mais: nada foi pedido."
	case err != nil:
		a.logger.Error("Telegram: criar job", "error", err, "machine_id", id)
		return "Erro ao criar o job; nada foi pedido. Tente no painel."
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "job.criar", id, fmt.Sprintf("job %d · %s · %s", rec.ID, typeLabel(rec.Type), tgViaTelegram))
	return fmt.Sprintf("Busca pedida por %s: job %d. A máquina busca no próximo contato (até 3 h). %s", l.Username, rec.ID,
		a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui quando terminar."))
}
