package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// supportSettle: o conserto costuma levar um ou dois contatos do computador. O aviso espera por ele, para já dizer se deu certo.
const supportSettle = 10 * time.Minute

// support: os computadores com Linux em que mexeram na conta de suporte por fora do patchd (docs/admin-local.md). Um aviso só, por computador, já
// com o desfecho; outro se depois o conserto não der, ou se o patchd parar porque se repetiu.
func (w *Watcher) support(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.SupportIncidents(ctx, store.SupportIncidentFilter{Since: now.Add(-deviceRecent), Limit: 2000})
	if err != nil {
		return nil, fmt.Errorf("conta de suporte mexida: %w", err)
	}
	var keys []string
	var rows []store.SupportIncident
	for _, i := range list {
		stage := ""
		switch {
		case i.ClosedAt != nil:
		case i.Held:
			stage = ":parou"
		case i.Failure != "":
			stage = ":falhou"
		case now.Sub(i.At) < supportSettle:
			continue
		}
		keys, rows = append(keys, fmt.Sprintf("suporte:%d%s", i.ID, stage)), append(rows, i)
	}
	// O que já foi avisado aberto não volta só para dizer que fechou.
	told := make([]string, 0, 2*len(rows))
	for _, i := range rows {
		told = append(told, fmt.Sprintf("suporte:%d", i.ID), fmt.Sprintf("suporte:%d:falhou", i.ID), fmt.Sprintf("suporte:%d:parou", i.ID))
	}
	sent, err := w.Store.NotificationsSent(ctx, told)
	if err != nil {
		return nil, err
	}
	var mk []string
	card := Card{Icon: "🔑", Title: "Mexeram na conta de suporte", Path: "/painel/linux#conta-de-suporte",
		Hint: "Foi feito no próprio computador, por fora do patchd, por quem administra. Se foi a equipe, tudo bem; se não, vale uma conversa."}
	var b strings.Builder
	n := 0
	var names map[string]string
	for x, i := range rows {
		base := fmt.Sprintf("suporte:%d", i.ID)
		if sent[keys[x]] || keys[x] == base && (sent[base+":falhou"] || sent[base+":parou"]) {
			continue
		}
		if names == nil {
			if names, err = w.machineNames(ctx); err != nil {
				return nil, err
			}
		}
		mk = append(mk, keys[x])
		if keys[x] != base && !sent[base] {
			mk = append(mk, base)
		}
		if n++; n > maxListed {
			continue
		}
		host, end := cmp.Or(names[i.MachineID], short(i.MachineID)), supportEnd(i)
		what := store.SupportText(i.Problems)
		card.Lines = append(card.Lines, Line{Icon: "🐧", Label: host, Text: what, Detail: end})
		fmt.Fprintf(&b, "\n- %s · %s · %s", host, what, end)
	}
	if n == 0 {
		return nil, nil
	}
	card.Summary, card.More = counted(n, "computador com Linux", "computadores com Linux"), max(0, n-maxListed)
	if n > maxListed {
		b.WriteString(more(n))
	}
	body := fmt.Sprintf("Mexeram na conta de suporte da TI em %d computador(es) com Linux, por fora do patchd:\n%s\n\n%s%s", n, b.String(), card.Hint, w.link(card.Path))
	return []message{{kind: KindDevices, card: card, subject: fmt.Sprintf("Mexeram na conta de suporte em %d computador(es)", n), body: body, keys: mk}}, nil
}

// supportEnd: em que pé está.
func supportEnd(i store.SupportIncident) string {
	switch {
	case i.ClosedAt != nil && i.Fixed:
		return "já consertado: senha nova na guarda"
	case i.ClosedAt != nil:
		return "voltou ao normal sem o patchd"
	case i.Held:
		return "repetiu demais: o patchd parou de consertar, e a TI está sem esse acesso"
	case i.Failure != "":
		return "o conserto não deu: " + oneLine(i.Failure, 200)
	}
	return "ainda sem conserto"
}
