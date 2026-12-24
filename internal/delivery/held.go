package delivery

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

// HeldStore é o que a conta das entregas paradas lê.
type HeldStore interface {
	PatchApprovals(ctx context.Context) ([]store.PatchApproval, error)
	ThirdPartyApprovals(ctx context.Context) ([]store.ThirdPartyApproval, error)
	DeliveryResults(ctx context.Context, types []string, since time.Time, limit int) ([]store.DeliveryJob, error)
}

// Stopped é uma entrega que parou sozinha, porque falhou em muitos computadores.
type Stopped struct {
	Label         string // "KB5127648", "curl 8.5.0-2ubuntu10.6", "google-chrome 142.0"
	Item, FixedIn string // a aprovação de Patch (a primeira, quando a correção tem várias CVEs)
	App, Version  string // ou a do programa
	Since         time.Time
	Brake
}

// fix: a correção de um item, e o nome dela. No Windows e no Mac, uma só fecha muitas CVEs, e conta uma vez; no Linux, ela é do pacote.
func fix(item, fixedIn string) (key, label string) {
	switch TypeOf(item, fixedIn) {
	case jobs.TypeWinUpdate:
		return fixedIn, strings.Join(kbName.FindAllString(fixedIn, -1), ", ")
	case jobs.TypeUpdate:
		return store.ApprovalKey(item, fixedIn), item + " " + fixedIn
	}
	return fixedIn, "macOS " + fixedIn
}

// Held lista as entregas paradas agora, para o canal e o painel.
func Held(ctx context.Context, st HeldStore, now time.Time) ([]Stopped, error) {
	patches, err := st.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := st.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	fixes := map[string]*Stopped{}
	for _, a := range patches {
		if a.DeliverSince == nil || a.FixedIn == "" {
			continue
		}
		key, label := fix(a.Item, a.FixedIn)
		if f := fixes[key]; f == nil {
			fixes[key] = &Stopped{Label: label, Item: a.Item, FixedIn: a.FixedIn, Since: *a.DeliverSince}
		} else if a.DeliverSince.After(f.Since) {
			f.Since = *a.DeliverSince
		}
	}
	results := map[string][]Result{}
	read := func(typ string) ([]Result, error) {
		if r, ok := results[typ]; ok {
			return r, nil
		}
		l, err := st.DeliveryResults(ctx, []string{typ}, now.Add(-brakePeriod), 500)
		results[typ] = Results(l)
		return results[typ], err
	}
	var out []Stopped
	for _, f := range fixes {
		r, err := read(TypeOf(f.Item, f.FixedIn))
		if err != nil {
			return nil, err
		}
		if f.Brake = Check(r, func(keys []string) bool { return Covers(f.Item, f.FixedIn, keys) }, f.Since); f.Held {
			out = append(out, *f)
		}
	}
	for _, a := range apps {
		if a.DeliverSince == nil {
			continue
		}
		r, err := read(jobs.TypeThirdParty)
		if err != nil {
			return nil, err
		}
		app, _ := strings.CutSuffix(a.AppID, "/macos")
		s := Stopped{Label: app + " " + a.Version, App: a.AppID, Version: a.Version, Since: *a.DeliverSince}
		if s.Brake = Check(r, func(keys []string) bool { return slices.Contains(keys, s.Label) }, s.Since); s.Held {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Stopped) int { return cmp.Compare(a.Label, b.Label) })
	return out, nil
}
