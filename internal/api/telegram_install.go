package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Instalar ou atualizar um programa numa máquina pelo robô (o plantão do suporte). Só o que
// a TI já liberou: a atualização com versão aprovada (a mesma do botão do painel) e a
// instalação nova de um programa que o autoatendimento oferece, com a versão aprovada e o
// instalador guardado. O job é o thirdparty de sempre, com a confirmação e o código.

const (
	tgInstallMenu  = "instalar-lista" // o botão "Instalar ou atualizar programa" do detalhe
	tgInstall      = "instalar"       // um programa da lista: A a máquina, B o programa
	tgMaxInstallUI = 10
)

// tgInstallOption: um programa que o robô oferece instalar ou atualizar na máquina.
type tgInstallOption struct {
	App, Name string
	From, To  string // From vazio: instalação nova; os dois vazios: num Linux, a versão da distribuição
}

// tgNewInstalls: as instalações novas que o robô pode pedir (Windows): programas que o
// autoatendimento oferece instalar (qualquer grupo: quem pede é a TI), fora da máquina, que
// instalam para a máquina (os por usuário ficam na Central de software) e com o instalador
// da versão aprovada para a arquitetura dela.
func (a *api) tgNewInstalls(ctx context.Context, id string) ([]tpinstall.Decision, error) {
	if a.tpManifest == nil {
		return nil, nil
	}
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found || inv.OS.ID != "windows" {
		return nil, err
	}
	arch, known := tpinstall.MachineArch(inv.OS.Arch)
	if !known {
		return nil, nil
	}
	offers, err := a.store.SelfServiceOffers(ctx)
	if err != nil {
		return nil, err
	}
	pkgs, err := a.store.ThirdPartyPackages(ctx)
	if err != nil {
		return nil, err
	}
	approvals, err := a.store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	opts, err := a.planOptions(ctx, id)
	if err != nil {
		return nil, err
	}
	manifest := a.tpManifest.Get()
	everyone := func(string) bool { return true }
	items := selfservice.Catalog(offers, everyone, selfservice.Machine{Software: inv.Software, Arch: arch, Options: opts}, manifest, pkgs, approvals)
	ok := map[string]bool{}
	for _, ap := range approvals {
		ok[store.TPApprovalKey(ap.AppID, ap.Version)] = true
	}
	rules := manifest.For("windows")
	var out []tpinstall.Decision
	for _, it := range items {
		if it.Action != selfservice.ActionInstall || it.PerUser {
			continue
		}
		i := slices.IndexFunc(rules, func(r thirdparty.App) bool { return r.ID == it.AppID })
		if i < 0 {
			continue
		}
		var same []store.ThirdPartyPackage
		for _, p := range pkgs {
			if p.AppID == it.AppID && p.Version == it.Target && ok[store.TPApprovalKey(p.AppID, p.Version)] {
				same = append(same, p)
			}
		}
		if pk := tpinstall.ForNewInstall(rules[i], same, arch); pk != nil {
			out = append(out, tpinstall.Decision{App: rules[i], State: tpinstall.StateUpdate, Package: pk})
		}
	}
	return out, nil
}

// tgInstallOptions: as atualizações aprovadas do plano e as instalações novas, por nome.
func (a *api) tgInstallOptions(ctx context.Context, id string) ([]tgInstallOption, error) {
	if out, linux, err := a.tgLinuxOptions(ctx, id); linux || err != nil {
		return out, err
	}
	ds, approved, ok, err := a.tpPlan(ctx, id)
	if err != nil || !ok {
		return nil, err
	}
	var out []tgInstallOption
	for _, d := range ds {
		if d.State == tpinstall.StateUpdate && approved[store.TPApprovalKey(d.App.ID, d.TargetVersion())] {
			from := d.Installed
			if from == "" && len(d.Entries) > 0 {
				from = d.Entries[0].Software.Version
			}
			out = append(out, tgInstallOption{App: d.App.ID, Name: d.App.Name, From: cmp.Or(from, "?"), To: d.TargetVersion()})
		}
	}
	news, err := a.tgNewInstalls(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, d := range news {
		out = append(out, tgInstallOption{App: d.App.ID, Name: d.App.Name, To: d.TargetVersion()})
	}
	slices.SortFunc(out, func(x, y tgInstallOption) int {
		return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out, nil
}

// tgLinuxOptions: num Linux, os programas da lista que o autoatendimento oferece instalar e o computador não tem. linux: é um.
func (a *api) tgLinuxOptions(ctx context.Context, id string) (out []tgInstallOption, linux bool, err error) {
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found || inv.OS.Family != "linux" {
		return nil, false, err
	}
	if why, err := a.linuxInstallReady(ctx, id, inv); err != nil || why != "" {
		return nil, true, err
	}
	offers, err := a.store.SelfServiceOffers(ctx)
	if err != nil {
		return nil, true, err
	}
	everyone := func(string) bool { return true }
	for _, it := range selfservice.LinuxCatalog(offers, everyone, inv.Software, a.tpManifest.Get()) {
		if it.Action == selfservice.ActionInstall {
			out = append(out, tgInstallOption{App: it.AppID, Name: it.Name})
		}
	}
	return out, true, nil
}

// tgInstallMenuSend: a lista de programas da máquina, um botão por programa.
func (a *api) tgInstallMenuSend(ctx context.Context, c *telegram.Client, chat int64, id string) {
	e, found, err := a.tgMachine(ctx, id)
	if err == nil && found {
		var opts []tgInstallOption
		if opts, err = a.tgInstallOptions(ctx, id); err == nil {
			a.tgSendInstallMenu(ctx, c, chat, e, opts)
			return
		}
	}
	if err != nil {
		a.logger.Error("Telegram: montar a lista de programas", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, "Não deu para montar a lista agora; tente de novo em instantes.", nil)
		return
	}
	a.tgSend(ctx, c, chat, "A máquina não está mais no inventário.", nil)
}

func (a *api) tgSendInstallMenu(ctx context.Context, c *telegram.Client, chat int64, e equip, opts []tgInstallOption) {
	title := machineTitle(e)
	if len(opts) == 0 {
		a.tgSend(ctx, c, chat, telegram.Fmt("📦 Nada liberado para instalar ou atualizar em <b>%s</b>.\n\n", title)+
			tgHint("O robô só pede o que a TI já liberou: a atualização com versão aprovada e a instalação nova de um programa "+
				"oferecido no autoatendimento, com o instalador guardado no servidor. No Linux, basta estar no autoatendimento."), nil)
		return
	}
	st, now := a.tgStateNow(), a.now()
	var kb telegram.Keyboard
	for i, o := range opts {
		if i == tgMaxInstallUI {
			break
		}
		what := strings.TrimSpace("Instalar " + o.Name + " " + o.To)
		if o.From != "" {
			what = "Atualizar " + o.Name + " " + o.From + " → " + o.To
		}
		tok := st.put(tgAction{Kind: tgInstall, A: e.ID, B: o.App, Label: what + " em " + title, Expires: now.Add(tgListTTL)}, now)
		kb = append(kb, []telegram.Button{{Text: telegram.ClipTo(what, 60), Data: "a:" + tok}})
	}
	text := telegram.Fmt("📦 <b>Programas liberados para %s</b> (%d)\nToque num para pedir:", title, len(opts))
	if len(opts) > tgMaxInstallUI {
		text += telegram.Fmt("\n<i>(os primeiros %d; os outros pelo painel)</i>", tgMaxInstallUI)
	}
	a.tgSend(ctx, c, chat, text, kb)
}

// tgInstallExecute: o job thirdparty, pelo mesmo caminho do painel (issueThirdParty).
func (a *api) tgInstallExecute(ctx context.Context, l store.TelegramLink, id, app string) string {
	if a.jobKey == nil {
		return "Sem a chave de jobs neste servidor: nada foi pedido."
	}
	if text, linux := a.tgLinuxInstall(ctx, l, id, app); linux {
		return text
	}
	res, err := a.issueThirdParty(ctx, id, app, l.Username, true)
	if err != nil {
		a.logger.Error("Telegram: criar o job de terceiros", "error", err, "machine_id", id, "app", app)
		return "Erro ao criar o job; nada foi pedido. Tente no painel."
	}
	switch {
	case res.Code != "":
		a.logger.Warn("instalação de terceiros pelo Telegram recusada: "+res.Why,
			append([]any{"machine_id", id, "app", app, "username", l.Username}, res.Log...)...)
		return "Nada foi pedido: " + tgInstallRefusal(res.Code)
	case res.Open > 0:
		return fmt.Sprintf("Já existe uma instalação em aberto nesta máquina (job %d): uma por vez. Nada novo foi pedido.", res.Open)
	case res.Gone:
		return "A máquina foi aposentada ou não existe mais: nada foi pedido."
	}
	rec, p := res.Rec, res.P
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "app", p.App, "version", p.Version, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "job.criar", id,
		fmt.Sprintf("job %d · %s · %s %s · %s", rec.ID, typeLabel(rec.Type), p.App, p.Version, tgViaTelegram))
	return fmt.Sprintf("Pedido por %s: job %d (%s %s). A máquina instala no próximo contato; se o programa estiver aberto, a instalação espera ele fechar. %s",
		l.Username, rec.ID, p.App, p.Version, a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui quando terminar."))
}

// tgLinuxInstall: o job instalar de um Linux, pelo mesmo caminho do painel. linux: a máquina é um, e o texto é a resposta.
func (a *api) tgLinuxInstall(ctx context.Context, l store.TelegramLink, id, app string) (text string, linux bool) {
	opts, linux, err := a.tgLinuxOptions(ctx, id)
	switch {
	case err != nil:
		a.logger.Error("Telegram: montar a lista de programas do Linux", "error", err, "machine_id", id)
		return "Erro ao conferir o computador; nada foi pedido. Tente no painel.", true
	case !linux:
		return "", false
	}
	rule, ok := a.linuxAppByID(app)
	if !ok || !slices.ContainsFunc(opts, func(o tgInstallOption) bool { return o.App == app }) {
		return "Nada foi pedido: o programa não está mais liberado para este computador (a lista mudou, ou ele já foi instalado).", true
	}
	rec, refusal, err := a.requestLinuxInstall(ctx, id, linuxAppParams(rule), l.Username)
	if err != nil {
		a.logger.Error("Telegram: criar o job de instalar", "error", err, "machine_id", id, "app", app)
		return "Erro ao criar o job; nada foi pedido. Tente no painel.", true
	}
	if refusal != "" {
		return "Nada foi pedido: " + refusal + ".", true
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "app", app, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "programa.instalar", id, fmt.Sprintf("job %d · %s · %s", rec.ID, rule.Name, tgViaTelegram))
	return fmt.Sprintf("Pedido por %s: job %d (instalar %s). A máquina instala no próximo contato. %s", l.Username, rec.ID, rule.Name, a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui quando terminar.")), true
}

// tgInstallRefusal: o motivo da recusa, nas palavras do plantão.
func tgInstallRefusal(code string) string {
	switch code {
	case "terceiros-nao-aprovado":
		return "a versão não está mais aprovada."
	case "terceiros-sem-arquivo":
		return "o instalador não está guardado no servidor (ou mudou). Avise quem cuida do patchd."
	case "terceiros-mac":
		return "o Mac ainda não está pronto para o Installomator (veja a máquina no painel)."
	case "terceiros-job":
		return "o instalador guardado não forma um job válido. Avise quem cuida do patchd."
	}
	return "o programa não está mais liberado para esta máquina (a lista mudou)."
}
