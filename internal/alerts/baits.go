package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/srvhealth"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// KindBait: uma isca contra sequestro de arquivos foi mexida (docs/isca.md). Sai sempre que a isca
// está ligada, com som: são minutos.
const KindBait = "isca"

// BaitWritersText: quem mais gravava, numa linha.
func BaitWritersText(h store.BaitHit) string {
	var out []string
	for _, w := range h.Writers {
		out = append(out, fmt.Sprintf("%s (PID %d, %s no último minuto)", w.Name, w.PID, srvhealth.Bytes(w.Bytes)))
	}
	return strings.Join(out, ", ")
}

// BaitIsolationText: o que o agente fez.
func BaitIsolationText(h store.BaitHit) string {
	switch {
	case h.Isolated:
		return "O agente já isolou o computador da rede."
	case h.Error != "":
		return "O agente NÃO conseguiu isolar o computador: " + h.Error + "."
	}
	return "O computador continua na rede: isole agora se não souber explicar."
}

func (w *Watcher) baits(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.BaitHits(ctx, store.BaitFilter{Since: now.Add(-deviceRecent)})
	if err != nil {
		return nil, fmt.Errorf("iscas: %w", err)
	}
	keys := make([]string, len(list))
	for i, h := range list {
		keys[i] = fmt.Sprintf("isca:%d", h.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	var mk []string
	who := map[string]bool{}
	for n, i := range idx {
		h := list[i]
		mk, who[h.MachineID] = append(mk, keys[i]), true
		if n >= maxListed {
			continue
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s\n  %s\n  %s", cmp.Or(names[h.MachineID], short(h.MachineID)), stamp(h.At), h.Folder, texto.Clip(strings.Join(h.What, "; "), 400), BaitIsolationText(h))
		if t := BaitWritersText(h); t != "" {
			b.WriteString("\n  Quem mais gravava: " + t)
		}
	}
	b.WriteString(more(len(idx)))
	one, path := cmp.Or(names[list[idx[0]].MachineID], short(list[idx[0]].MachineID)), "/painel/maquinas/"+list[idx[0]].MachineID+"?aba=seguranca"
	head := "Um programa mexeu nas iscas deste computador, como faz quem sequestra arquivos:\n"
	tail := "\n\nAgora: isole o computador, não o desligue, e veja se as pastas compartilhadas que ele alcança estão mudando."
	if len(who) > 1 {
		one, path = fmt.Sprintf("%d computadores", len(who)), "/painel/seguranca"
		head = "Um programa mexeu nas iscas de vários computadores. Parece um ataque em andamento:\n"
		tail = "\n\nAgora: isole os computadores e tire as pastas compartilhadas do ar até entender."
	}
	return []message{{kind: KindBait, subject: "🚨 Possível sequestro de arquivos: " + one, body: head + b.String() + tail + w.link(path), keys: mk, urgent: true}}, nil
}
