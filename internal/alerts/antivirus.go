package alerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/store"
)

const antivirusPath = "/painel/alertas/antivirus"

func antivirusKey(a store.AntivirusAlert) string { return fmt.Sprintf("antivirus:%d", a.ID) }

// antivirus: os computadores sem os serviços do antivírus cadastrado (docs/antivirus-servicos.md), num aviso só. Os não instalados vêm antes. Sem prazo de
// novidade: quem já estava assim quando o aviso foi ligado também interessa.
func (w *Watcher) antivirus(ctx context.Context) ([]message, error) {
	list, err := w.Store.AntivirusAlerts(ctx, store.AntivirusFilter{Open: true, Limit: 100_000})
	if err != nil {
		return nil, fmt.Errorf("antivírus: %w", err)
	}
	list = slices.DeleteFunc(list, func(a store.AntivirusAlert) bool { return a.AckAt != nil })
	keys := make([]string, len(list))
	for i, a := range list {
		keys[i] = antivirusKey(a)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var absent, stopped int
	var mk []string
	for _, i := range idx {
		mk = append(mk, keys[i])
		if list[i].Kind == store.AntivirusAbsent {
			absent++
		} else {
			stopped++
		}
	}
	host := func(i int) string { return cmp.Or(names[list[i].MachineID], short(list[i].MachineID)) }
	slices.SortStableFunc(idx, func(x, y int) int {
		return cmp.Or(cmp.Compare(list[x].Kind, list[y].Kind), cmp.Compare(host(x), host(y)))
	})
	var parts []string
	if absent > 0 {
		parts = append(parts, fmt.Sprintf("%d sem ele instalado", absent))
	}
	if stopped > 0 {
		parts = append(parts, fmt.Sprintf("%d com ele parado", stopped))
	}
	card := Card{
		Icon: "🦠", Title: counted(len(idx), "computador sem antivírus", "computadores sem antivírus"), Summary: strings.Join(parts, " · "),
		Hint: "A lista completa, em Excel, está no painel. O alerta fecha sozinho quando os serviços voltam a rodar.", More: max(0, len(idx)-maxListed), Path: antivirusPath,
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s.\n", card.Title, strings.Join(parts, ", "))
	for n, i := range idx {
		if n == maxListed {
			break
		}
		a, what := list[i], "parado"
		if a.Kind == store.AntivirusAbsent {
			what = "não instalado"
		}
		card.Lines = append(card.Lines, Line{Icon: "💻", Label: host(i), Text: what, Detail: oneLine(a.Detail, 160)})
		fmt.Fprintf(&b, "\n- %s · %s · %s", host(i), what, oneLine(a.Detail, 160))
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\nA lista completa, em Excel: Alertas › Antivírus, no painel. O alerta fecha sozinho quando os serviços voltam a rodar.")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindDevices, card: card, subject: card.Title, body: b.String(), keys: mk}}, nil
}
