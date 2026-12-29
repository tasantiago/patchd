package alerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/store"
)

// bios: os computadores cuja BIOS perdeu uma proteção sem o patchd pedir: a senha, o Secure Boot ou o bloqueio do pen drive (docs/bios-mudancas.md). Um aviso só, por
// computador. As outras mudanças ficam na página, sem aviso.
func (w *Watcher) bios(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.BIOSChanges(ctx, store.BIOSChangeFilter{Since: now.Add(-deviceRecent), Weaker: true, Limit: 2000})
	if err != nil {
		return nil, fmt.Errorf("mudanças na BIOS: %w", err)
	}
	list = slices.DeleteFunc(list, func(c store.BIOSChange) bool { return c.Cause == bioschange.ByPatchd })
	keys := make([]string, len(list))
	for i, c := range list {
		keys[i] = fmt.Sprintf("bios-mudou:%d", c.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var mk, order []string
	texts, upgraded := map[string][]string{}, map[string]bool{}
	for _, i := range idx {
		c := list[i]
		mk = append(mk, keys[i])
		if texts[c.MachineID] == nil {
			order = append(order, c.MachineID)
		}
		texts[c.MachineID] = append(texts[c.MachineID], c.Text())
		upgraded[c.MachineID] = upgraded[c.MachineID] || c.Cause == bioschange.ByVersion
	}
	card := Card{
		Icon: "🔧", Title: "Proteção da BIOS tirada", Summary: counted(len(order), "computador afetado", "computadores afetados"),
		Hint: "O patchd não pediu esta mudança. Se foi a equipe, tudo bem; se não, confira o computador. A aba BIOS dele mostra como voltar.",
		Path: "/painel/bios/mudancas?ver=menos", More: max(0, len(order)-maxListed),
	}
	var b strings.Builder
	fmt.Fprintf(&b, "A BIOS de %d computador(es) perdeu uma proteção, sem o patchd pedir:\n", len(order))
	for n, id := range order {
		if n == maxListed {
			b.WriteString(more(len(order)))
			break
		}
		host, text := cmp.Or(names[id], short(id)), oneLine(strings.Join(texts[id], "; "), 300)
		line := Line{Icon: "💻", Label: host, Text: text}
		if upgraded[id] {
			line.Detail = "junto com uma versão nova da BIOS"
			text += " (junto com uma versão nova da BIOS)"
		}
		card.Lines = append(card.Lines, line)
		fmt.Fprintf(&b, "\n- %s · %s", host, text)
	}
	b.WriteString("\n\nSe foi a equipe, tudo bem; se não, confira o computador.")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindDevices, card: card, subject: fmt.Sprintf("Proteção da BIOS tirada em %d computador(es)", len(order)), body: b.String(), keys: mk}}, nil
}
