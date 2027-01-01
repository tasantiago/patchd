package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// KindArrivals: um computador sem o agente apareceu ligado na rede (docs/vizinhos.md, "Está ligado?"). Sai na hora: ele pode
// ser desligado antes de alguém chegar com o instalador.
const KindArrivals = "ligou"

// arrivalGap: de manhã, todo mundo liga junto. O primeiro aviso sai na hora; os que aparecem logo depois vão juntos no seguinte.
const arrivalGap = 4 * time.Minute

// Arrival é um computador sem o agente, ligado agora.
type Arrival struct {
	Key      string // um aviso por chave
	Name, IP string // Name vazio: ele não disse
	System   string // "Windows (TTL 128)"
	Near     string // o computador que o viu, na mesma rede, e onde fica
	At       time.Time
	Up       bool // At é quando ligou; sem isso, quando respondeu
}

// ArrivalSource liga o servidor, que sabe quem está ligado, aos canais, que começam antes dele.
type ArrivalSource struct {
	f atomic.Pointer[func(context.Context) ([]Arrival, error)]
}

// Set diz quem responde.
func (s *ArrivalSource) Set(f func(context.Context) ([]Arrival, error)) { s.f.Store(&f) }

// List: os de agora.
func (s *ArrivalSource) List(ctx context.Context) ([]Arrival, error) {
	if f := s.f.Load(); f != nil {
		return (*f)(ctx)
	}
	return nil, nil
}

// arrivals: um aviso com os que ainda não saíram.
func (w *Watcher) arrivals(ctx context.Context, now time.Time) ([]message, error) {
	if w.Arrivals == nil || now.Sub(w.lastArrival) < arrivalGap && !now.Before(w.lastArrival) {
		return nil, nil
	}
	list, err := w.Arrivals(ctx)
	if err != nil {
		return nil, fmt.Errorf("computadores que ligaram sem o agente: %w", err)
	}
	keys := make([]string, len(list))
	for i, x := range list {
		keys[i] = x.Key
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	const path = "/painel/descoberta?situacao=ligado"
	title := "Computador sem o agente está ligado"
	if len(idx) > 1 {
		title = fmt.Sprintf("%d computadores sem o agente estão ligados", len(idx))
	}
	card := Card{Icon: "🟢", Title: title, Path: path, More: max(0, len(idx)-maxListed),
		Hint: "Instale agora, antes que desliguem. Em Ver no painel estão os comandos de instalação. O que não precisa do agente, marque lá o que é, e não avisa mais."}
	var b strings.Builder
	b.WriteString(title + ":\n")
	mk := make([]string, 0, len(idx))
	for n, i := range idx {
		x := list[i]
		mk = append(mk, x.Key)
		if n >= maxListed {
			continue
		}
		name, when := cmp.Or(x.Name, "Sem nome"), "respondeu"
		if x.Up {
			when = "ligou"
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s · %s em %s", name, x.IP, x.System, when, stamp(x.At))
		card.Lines = append(card.Lines, Line{Icon: "💻", Label: name, Code: x.IP, Text: x.System, At: x.At, TimeLabel: when})
		if x.Near != "" {
			fmt.Fprintf(&b, " · perto de %s", x.Near)
			card.Lines = append(card.Lines, Line{Continuation: true, Icon: "📍", Text: "perto de " + x.Near})
		}
	}
	b.WriteString(more(len(idx)))
	b.WriteString("\n\n" + card.Hint + w.link(path))
	subject := title
	if x := list[idx[0]]; len(idx) == 1 {
		subject = "Sem o agente e ligado agora: " + cmp.Or(x.Name, x.IP)
	}
	return []message{{kind: KindArrivals, subject: subject, body: b.String(), keys: mk, card: card}}, nil
}
