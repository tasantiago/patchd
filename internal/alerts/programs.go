package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// programs: os programas da lista de não autorizados que apareceram num computador, num aviso só,
// por programa. O que já estava lá quando a regra foi criada e o que tem exceção não avisam.
func (w *Watcher) programs(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.SoftwareFindings(ctx, store.SoftwareFindingFilter{Since: now.Add(-deviceRecent)})
	if err != nil {
		return nil, fmt.Errorf("programas não autorizados: %w", err)
	}
	var keys []string
	var open []store.SoftwareFinding
	for _, f := range list {
		if !f.Allowed {
			keys, open = append(keys, fmt.Sprintf("programa:%d", f.ID)), append(open, f)
		}
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	rules, err := w.Store.SoftwareRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("programas não autorizados: %w", err)
	}
	var mk []string
	byRule, machines := map[int64][]store.SoftwareFinding{}, map[string]bool{}
	for _, i := range idx {
		mk = append(mk, keys[i])
		machines[open[i].MachineID] = true
		byRule[open[i].RuleID] = append(byRule[open[i].RuleID], open[i])
	}
	card := Card{
		Icon: "🚫", Title: "Software não autorizado", Summary: counted(len(machines), "computador afetado", "computadores afetados"),
		Hint: "Nenhum programa foi removido. Revise a instalação no painel para remover o programa ou autorizar uma exceção.",
		Path: "/painel/inventario/nao-autorizados",
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Programa não autorizado em %d computador(es):\n", len(machines))
	for _, r := range rules {
		l := byRule[r.ID]
		if len(l) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s (%d)", oneLine(r.Name, 120), len(l))
		card.More += max(0, len(l)-maxDeviceLines)
		for n, f := range l {
			if n == maxDeviceLines {
				fmt.Fprintf(&b, "\n- … e mais %d", len(l)-n)
				break
			}
			host := cmp.Or(f.Hostname, short(f.MachineID))
			name := oneLine(strings.TrimSpace(f.Software.Name+" "+f.Software.Version), 160)
			if f.Software.Scope == "user" {
				name += " (só para um usuário)"
			}
			fmt.Fprintf(&b, "\n- %s · %s", host, name)
			line := Line{Icon: "💻", Label: host, Code: name}
			if n == 0 {
				line.Detail = "Regra " + r.Name
				if r.Reason != "" {
					line.Detail += " · " + r.Reason
				}
			}
			card.Lines = append(card.Lines, line)
		}
		if r.Reason != "" {
			fmt.Fprintf(&b, "\nMotivo: %s", oneLine(r.Reason, 200))
		}
		b.WriteString("\n")
	}
	b.WriteString("\nNada foi removido. Para remover, ou autorizar num computador: Inventário › Não autorizados.")
	b.WriteString(w.link(card.Path))
	return []message{{kind: KindPrograms, card: card, subject: fmt.Sprintf("Programa não autorizado em %d computador(es)", len(machines)), body: b.String(), keys: mk}}, nil
}
