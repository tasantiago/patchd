package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// A campanha pedida, do formulário à criação, para o painel e para o robô do Telegram: os mesmos
// campos, a mesma conferência e o mesmo registro.

// actor: quem pediu, para o log e a trilha.
type actor struct {
	Name  string
	Via   string // "painel", "telegram"
	audit func(action, target, detail string)
}

func (a *api) panelActor(r *http.Request, s panel.Session) actor {
	return actor{Name: s.Username, Via: "painel", audit: func(action, target, detail string) { a.audit(r, s, action, target, detail) }}
}

func (a *api) telegramActor(ctx context.Context, l store.TelegramLink) actor {
	return actor{Name: l.Username, Via: "robô", audit: func(action, target, detail string) {
		if detail != "" {
			detail += " · "
		}
		a.auditTelegram(ctx, l.Username, l.Source, action, target, detail+tgViaTelegram)
	}}
}

// campaignPlan: a campanha pedida, já conferida e com os equipamentos resolvidos.
type campaignPlan struct {
	C         campaign.Campaign
	Targets   []campaign.Target
	Form      campaignForm
	Repeating *campaign.Repeat // a repetição que o conjunto de origem já tem
	Problem   string           // por que não dá para criar, para a tela
	o         *deployOverview
}

// digest: a impressão dos equipamentos e das etapas. Quem confirma manda a que leu.
func (p campaignPlan) digest() string { return scopeDigest(*p.C.Scope, p.Targets) }

// planCampaign confere o formulário e calcula, no servidor, quem recebe.
func (a *api) planCampaign(ctx context.Context, form url.Values) (p campaignPlan, err error) {
	if p.o, err = a.deployOverview(ctx); err != nil {
		return p, fmt.Errorf("listar os prédios: %w", err)
	}
	p.C, p.Targets, p.Form, p.Problem = a.parseCampaignForm(ctx, form, p.o)
	if p.Problem != "" {
		return p, nil
	}
	if p.C.Type == jobs.TypeThirdParty { // a mesma conferência da linha de comando e de cada etapa
		reason, err := a.campaigner().Ready(ctx, p.C.App, p.C.Version)
		if err != nil {
			return p, fmt.Errorf("conferir a versão: %w", err)
		}
		if reason != "" {
			p.Problem = "A versão não está pronta para campanha: " + reason + "."
			return p, nil
		}
	}
	if p.C.OriginID, p.Repeating, err = a.campaignOrigin(ctx, form); err != nil {
		return p, fmt.Errorf("ler a campanha de origem: %w", err)
	}
	return p, nil
}

// createCampaign cria a campanha conferida e liga a repetição, se pedida. repeatErr: a campanha
// nasceu, e a repetição não.
func (a *api) createCampaign(ctx context.Context, who actor, p campaignPlan) (id int64, repeatErr, err error) {
	c, f := p.C, p.Form
	c.CreatedBy = who.Name
	if f.repeat != nil && f.Repeat.Later {
		c.Store()
	}
	if id, err = a.store.CreateLocatedCampaign(ctx, c, p.Targets); err != nil {
		return 0, nil, err
	}
	a.logger.Info("campanha criada pelo "+who.Via, "campaign_id", id, "tipo", c.Type, "etapas", c.StagesText(false), "alvos", len(p.Targets),
		"fontes", len(c.Sources), "programa", c.Target(), "janela", c.UseWindow, "username", who.Name, "request_id", RequestID(ctx))
	who.audit("campanha.criar", fmt.Sprintf("campanha %d", id), texto.Clip(fmt.Sprintf("%s · %s · %d equipamento(s) · %s", c.Name, typeLabel(c.Type), len(p.Targets), scopeAuditText(*c.Scope)), 1900))
	if f.repeat == nil {
		return id, nil, nil
	}
	origin := c.OriginID
	if origin == 0 {
		origin = id
	}
	if repeatErr = a.setRepeat(ctx, who, *f.repeat, origin, id); repeatErr != nil {
		a.logger.Error("a campanha foi criada, e a repetição não", "campaign_id", id, "error", repeatErr, "request_id", RequestID(ctx))
	}
	return id, repeatErr, nil
}

// changeCampaign pausa, retoma ou cancela, pelas regras de campaign.Change. word: a palavra da trilha.
func (a *api) changeCampaign(ctx context.Context, who actor, c campaign.Campaign, op, word string) (canceled int, err error) {
	n, err := campaign.Change(ctx, a.store, c, op, who.Name)
	if err != nil {
		return n, err
	}
	a.logger.Info("campanha alterada pelo "+who.Via, "campaign_id", c.ID, "op", op, "jobs_cancelados", n, "username", who.Name, "request_id", RequestID(ctx))
	who.audit("campanha.alterar", fmt.Sprintf("campanha %d", c.ID), fmt.Sprintf("%s · %d job(s) cancelado(s)", word, n))
	return n, nil
}

// resendCampaign pede ao motor que reenvie, na etapa atual, o que falhou pelos motivos escolhidos.
func (a *api) resendCampaign(ctx context.Context, who actor, c campaign.Campaign, reasons []string) error {
	if err := campaign.RequestResend(ctx, a.store, c, reasons, who.Name); err != nil {
		return err
	}
	who.audit("campanha.reenviar", fmt.Sprintf("campanha %d", c.ID), "motivos: "+strings.Join(reasons, ", "))
	return nil
}

// archiveCampaign tira da lista uma campanha encerrada, ou a devolve. false: não está num estado que permita.
func (a *api) archiveCampaign(ctx context.Context, who actor, c campaign.Campaign, archive bool) (bool, error) {
	n, err := a.store.ArchiveCampaigns(ctx, []int64{c.ID}, archive, a.now())
	if err != nil || n == 0 {
		return false, err
	}
	who.audit(map[bool]string{true: "campanha.arquivar", false: "campanha.desarquivar"}[archive], fmt.Sprintf("campanha %d", c.ID), campaignAuditText(c))
	return true, nil
}

func campaignAuditText(c campaign.Campaign) string {
	return fmt.Sprintf("%s (%s, %s)", c.Name, campaignLabel(c.State), typeLabel(c.Type))
}
