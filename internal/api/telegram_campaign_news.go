package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

const (
	tgCampNewsKey    = "campanha-criador:" // em notifications: o aviso a quem criou
	tgCampNewsRecent = 24 * time.Hour      // o que mudou antes disso não é novidade
)

// tgCampEvery: de quanto em quanto tempo o robô procura campanha que parou ou terminou (troca nos testes).
var tgCampEvery = time.Minute

// tgCampNews avisa, no privado de quem criou a campanha (ou ligou a repetição), que ela parou, terminou ou foi cancelada.
// O que a própria pessoa fez não volta para ela. Uma vez por mudança.
func (a *api) tgCampNews(ctx context.Context, c *telegram.Client) error {
	list, err := a.store.Campaigns(ctx, 200)
	if err != nil {
		return err
	}
	var keys []string
	var news []campaign.Campaign
	for _, x := range list {
		if x.State == campaign.StateRunning || campaign.IsStored(x.State, x.Detail) || campaignOwner(x) == "" || a.now().Sub(x.UpdatedAt) > tgCampNewsRecent || strings.HasSuffix(x.Detail, " por "+campaignOwner(x)) {
			continue
		}
		news = append(news, x)
		key := fmt.Sprintf("%s%d:%s", tgCampNewsKey, x.ID, x.State)
		if x.State == campaign.StatePaused { // retomada, pode parar de novo
			key += fmt.Sprintf(":%d", x.UpdatedAt.Unix())
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	var links []store.TelegramLink
	for i, x := range news {
		if sent[keys[i]] {
			continue
		}
		if links == nil {
			if links, err = a.store.TelegramLinks(ctx); err != nil {
				return err
			}
			links = slices.Clip(append(links, store.TelegramLink{})) // lida, mesmo vazia
		}
		to, err := a.tgPrivateOf(ctx, links, campaignOwner(x))
		if err != nil {
			return err
		}
		if to != 0 {
			h, err := a.tgCampNewsText(ctx, x)
			if err != nil {
				return err
			}
			_, err = c.SendMessage(ctx, fmt.Sprint(to), h, telegram.Keyboard{{TelegramCampaignButton(x.ID)}})
			var ae *telegram.APIError
			if err != nil && (!errors.As(err, &ae) || ae.Code != 400 && ae.Code != 403) { // 400 e 403: a conversa não existe mais
				return err
			}
		}
		if err := a.tgStateNow().sent.Mark(ctx, a.store, keys[i:i+1], a.now()); err != nil {
			return err
		}
	}
	return nil
}

func (a *api) tgCampNewsText(ctx context.Context, x campaign.Campaign) (telegram.HTML, error) {
	head := map[string]telegram.HTML{
		campaign.StatePaused:   "⏸️ <b>A sua campanha parou</b>",
		campaign.StateDone:     "✅ <b>A sua campanha terminou</b>",
		campaign.StateCanceled: "⏹ <b>A sua campanha foi cancelada</b>",
	}[x.State]
	h := head + telegram.Fmt("\nnº %d · %s\n", x.ID, x.Name)
	if x.State != campaign.StateDone {
		h += telegram.Fmt("\n%s", tgCampDetail(x, 400))
	}
	v, _, err := a.campaignStatus(ctx, x)
	if err != nil {
		return "", err
	}
	if x.Located() {
		h += telegram.Fmt("\n%s", tgCampCount(campaignSum(v.Progress)))
	}
	if x.State == campaign.StatePaused {
		h += "\n\n" + tgHint("Nenhuma etapa nova sai até alguém retomar.")
	}
	return h, nil
}
