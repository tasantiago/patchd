package alerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// KindMissing: um computador marcado como roubado, perdido ou não localizado falou com o servidor
// (docs/desaparecidos.md). Não está em Kinds: sai sempre, em todo canal configurado, porque
// alguém marcou aquele computador justamente para saber disto.
const KindMissing = "desaparecidos"

// UrgentSender é o canal que sabe tocar mesmo no horário de silêncio.
type UrgentSender interface {
	SendUrgent(ctx context.Context, subject, body string) error
}

// MissingKindLabel: o caso, como se lê.
func MissingKindLabel(kind string) string {
	switch kind {
	case store.MissingStolen:
		return "roubado ou furtado"
	case store.MissingLost:
		return "perdido"
	case store.MissingUnfound:
		return "não localizado"
	}
	return kind
}

// RelayHint: pelo relé o servidor não vê a origem; quem vê é o HAProxy.
const RelayHint = "Pelo relé, o endereço de internet de onde ele falou fica no log do HAProxy do relé, neste horário (journalctl -u haproxy)."

// SightingText: de onde o computador falou, numa linha.
func SightingText(s store.MissingSighting) string {
	where := "dentro da rede"
	if s.Relay {
		where = "fora da rede, pelo relé"
	}
	if s.Addr != "" {
		where += ", " + s.Addr
	}
	if s.Net != "" && s.Net != s.Addr {
		where += " (placas: " + s.Net + ")"
	}
	if s.People != "" {
		where += " · usando: " + s.People
	}
	return where
}

// missing: os desaparecidos que falaram de um lugar novo, uma mensagem por passada.
func (w *Watcher) missing(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.MissingSightings(ctx, store.SightingFilter{Open: true, Since: now.Add(-deviceRecent)})
	if err != nil {
		return nil, fmt.Errorf("desaparecidos: %w", err)
	}
	keys := make([]string, len(list))
	for i, s := range list {
		keys[i] = fmt.Sprintf("desaparecido:%d", s.ID)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var mk, who []string
	card := Card{
		Icon: "🚨", Title: "Computador desaparecido deu sinal",
		Hint: "O PatchD avisa uma vez por local. Consulte os registros em Segurança dos dispositivos › Desaparecidos.",
		More: max(0, len(idx)-maxListed),
	}
	relay := false
	var b strings.Builder
	b.WriteString("Computador desaparecido deu sinal:\n")
	for n, i := range idx {
		s := list[i]
		mk = append(mk, keys[i])
		name := cmp.Or(names[s.MachineID], short(s.MachineID))
		if !slices.Contains(who, name) {
			who = append(who, name)
		}
		if n < maxListed {
			relay = relay || s.Relay
			kind, where := MissingKindLabel(s.Kind), SightingText(s)
			fmt.Fprintf(&b, "\n- %s (%s) · %s · %s", name, kind, stamp(s.First), where)
			card.Lines = append(card.Lines,
				Line{Icon: "💻", Label: name, Text: kind, At: s.First},
				Line{Continuation: true, Icon: "📍", Text: where},
			)
		}
	}
	b.WriteString(more(len(idx)))
	if relay {
		b.WriteString("\n\n" + RelayHint)
		card.Hint = RelayHint + " " + card.Hint
	}
	b.WriteString("\n\nCada lugar novo avisa uma vez. O caso, com o que foi guardado: Segurança dos dispositivos › Desaparecidos.")
	path := "/painel/desaparecidos"
	if len(who) == 1 {
		path += fmt.Sprintf("/%d", list[idx[0]].CaseID)
	}
	b.WriteString(w.link(path))
	subject := fmt.Sprintf("🚨 %d desaparecidos deram sinal", len(who))
	if len(who) == 1 {
		subject = "🚨 " + who[0] + " deu sinal"
	} else {
		card.Title = fmt.Sprintf("%d computadores desaparecidos deram sinal", len(who))
	}
	card.Path = path
	return []message{{kind: KindMissing, subject: subject, body: b.String(), keys: mk, urgent: true, card: card}}, nil
}
