package alerts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/aftereffect"
	"github.com/tasantiago/patchd/internal/delivery"
)

// effects: o que começou depois de uma atualização (docs/lentidao.md): o programa que passou a fechar sozinho, ou a tela azul, em vários
// computadores. Vai com o das campanhas e da entrega parada: é o mesmo assunto para quem atende. Sai uma vez por queda e atualização.
func (w *Watcher) effects(ctx context.Context, now time.Time) ([]message, error) {
	w.effect.Store = w.Store
	found, err := w.effect.Find(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("o que começou depois de uma atualização: %w", err)
	}
	keysOf := func(f aftereffect.Finding) (out []string) {
		for _, s := range f.Suspects {
			out = append(out, fmt.Sprintf("efeito:%s:%s:%s", f.Kind, f.Name, s.Key))
		}
		return out
	}
	var all []string
	for _, f := range found {
		all = append(all, keysOf(f)...)
	}
	idx, err := w.fresh(ctx, all)
	if err != nil {
		return nil, err
	}
	unsent := map[string]bool{}
	for _, i := range idx {
		unsent[all[i]] = true
	}
	// A mais provável de uma lista pode mudar de uma passada para a outra: se uma delas já foi avisada, é o mesmo aviso.
	found = slices.DeleteFunc(slices.Clone(found), func(f aftereffect.Finding) bool {
		return slices.ContainsFunc(keysOf(f), func(k string) bool { return !unsent[k] })
	})
	if len(found) == 0 {
		return nil, nil
	}
	patches, err := w.Store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := w.Store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, f := range found {
		card := Card{
			Icon: "⚠️", Title: "Falhas após uma atualização", Summary: fmt.Sprintf("%s em %d computadores.", f.What(), len(f.Computers)),
			Hint: "A coincidência é um indício. Confirme a causa em um dos computadores afetados.",
			Path: "/painel/lentidao#depois",
		}
		var list strings.Builder
		who, going := "", false
		for _, s := range f.Suspects {
			card.Lines = append(card.Lines, Line{Icon: "📦", Code: s.Label, Text: fmt.Sprintf("%d de %d computadores apresentaram falhas", s.After, s.Installed)})
			fmt.Fprintf(&list, "\n%s (%d dos %d que a receberam)", s.Label, s.After, s.Installed)
			d, on, ok := s.Approval(patches, apps)
			if !ok {
				continue
			}
			going = going || on
			for _, a := range patches {
				if d.App == "" && s.Covers(a.Item, a.FixedIn) {
					who = delivery.Names(who, a.ApprovedBy)
				}
			}
			for _, a := range apps {
				if d.App == a.AppID && d.Version == a.Version {
					who = delivery.Names(who, a.ApprovedBy)
				}
			}
		}
		body := fmt.Sprintf("%s em %d computadores, nos dias depois de receberem:\n%s\n\nNa semana antes, nos mesmos computadores: %d.", f.What(), len(f.Computers), list.String(), f.Before)
		card.Lines = append(card.Lines, Line{Icon: "📊", Label: "Semana anterior", Text: fmt.Sprintf("%d nos mesmos computadores", f.Before)})
		if f.OthersOf > 0 {
			card.Lines = append(card.Lines, Line{Label: "Sem a atualização", Text: fmt.Sprintf("%d de %d", f.Others, f.OthersOf)})
			body += fmt.Sprintf(" Nos %d que não a receberam: %d.", f.OthersOf, f.Others)
		}
		if who != "" {
			card.Lines = append(card.Lines, Line{Icon: "👤", Label: "Aprovação", Text: who})
			body += "\n\nQuem aprovou: " + who + "."
		}
		if going {
			card.Hint += " A entrega continua ativa. Para interromper novos envios, use Parar a entrega."
			body += "\n\nEla ainda está indo para os outros. Para segurar, abra a atualização e use Parar a entrega."
		}
		out = append(out, message{kind: KindCampaigns, card: card, subject: "Uma atualização pode ter feito mal: " + f.Suspects[0].Label, keys: keysOf(f),
			body: body + "\n\nÉ uma coincidência grande demais para o acaso, e não uma prova: confira num dos computadores." + w.link(card.Path)})
	}
	return out, nil
}
