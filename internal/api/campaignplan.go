package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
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
