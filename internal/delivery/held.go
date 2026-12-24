package delivery

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

// ReviewStore é o que a revisão das entregas lê e grava.
type ReviewStore interface {
	PatchApprovals(ctx context.Context) ([]store.PatchApproval, error)
	ThirdPartyApprovals(ctx context.Context) ([]store.ThirdPartyApproval, error)
	DeliveryResults(ctx context.Context, types []string, since time.Time, limit int) ([]store.DeliveryJob, error)
	StopPatchDelivery(ctx context.Context, list []store.PatchApproval, stop *store.DeliveryStop) error
	StopThirdPartyDelivery(ctx context.Context, a store.ThirdPartyApproval, stop *store.DeliveryStop) error
	CancelDeliveryJobs(ctx context.Context, types []string, app string, now time.Time) (int, error)
}

// reviewResults: os resultados mais novos que a revisão olha, de cada tipo de job.
const reviewResults = 500

// Review para as entregas que falham em muitos computadores. A parada é da correção inteira (no Windows e no Mac, uma fecha muitas CVEs) e
// fica gravada nas aprovações dela até alguém retomar, ou até os computadores que já a tinham recebido mostrarem que ela funciona. O pedido que
// ainda esperava a janela é cancelado: o próximo contato refaz com o que continua valendo. Devolve as aprovações como ficaram.
func Review(ctx context.Context, st ReviewStore, now time.Time) ([]store.PatchApproval, []store.ThirdPartyApproval, error) {
	patches, err := st.PatchApprovals(ctx)
	if err != nil {
		return nil, nil, err
	}
	apps, err := st.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, nil, err
	}
	results := map[string][]Result{}
	judge := func(typ string, covers func(keys []string) bool, since time.Time, stop *store.DeliveryStop) (*store.DeliveryStop, error) {
		if _, ok := results[typ]; !ok {
			l, err := st.DeliveryResults(ctx, []string{typ}, time.Time{}, reviewResults)
			if err != nil {
				return stop, err
			}
			results[typ] = Results(l)
		}
		return stopped(results[typ], covers, since, stop), nil
	}
	fixes := map[string][]int{} // a correção → as aprovações dela
	for i, a := range patches {
		if a.DeliverSince != nil && a.FixedIn != "" {
			name := FixName(a.Item, a.FixedIn)
			fixes[name] = append(fixes[name], i)
		}
	}
	drop := false
	for _, list := range fixes {
		a := patches[list[0]]
		since, was := oldest(patches, list), a.Stop
		for _, i := range list {
			was = cmp.Or(was, patches[i].Stop)
		}
		stop, err := judge(TypeOf(a.Item, a.FixedIn), covering(a.Item, a.FixedIn), since, was)
		if err != nil {
			return nil, nil, err
		}
		var change []store.PatchApproval
		for _, i := range list {
			if !sameStop(patches[i].Stop, stop) {
				change = append(change, patches[i])
				patches[i].Stop = stop
			}
		}
		if len(change) > 0 {
			if err := st.StopPatchDelivery(ctx, change, stop); err != nil {
				return nil, nil, err
			}
			drop = drop || was == nil
		}
	}
	if drop {
		if _, err := st.CancelDeliveryJobs(ctx, SystemTypes, "", now); err != nil {
			return nil, nil, err
		}
	}
	for i, a := range apps {
		if a.DeliverSince == nil {
			continue
		}
		app, _ := strings.CutSuffix(a.AppID, "/macos")
		stop, err := judge(jobs.TypeThirdParty, func(keys []string) bool { return slices.Contains(keys, app+" "+a.Version) }, *a.DeliverSince, a.Stop)
		if err != nil {
			return nil, nil, err
		}
		if !sameStop(a.Stop, stop) {
			if err := st.StopThirdPartyDelivery(ctx, a, stop); err != nil {
				return nil, nil, err
			}
			if a.Stop == nil {
				if _, err := st.CancelDeliveryJobs(ctx, AppTypes, app, now); err != nil {
					return nil, nil, err
				}
			}
			apps[i].Stop = stop
		}
	}
	return patches, apps, nil
}

// oldest: desde quando a correção é entregue. Aprovar depois outra CVE dela não apaga o que já se viu.
func oldest(patches []store.PatchApproval, list []int) time.Time {
	since := *patches[list[0]].DeliverSince
	for _, i := range list {
		if t := *patches[i].DeliverSince; t.Before(since) {
			since = t
		}
	}
	return since
}

func sameStop(a, b *store.DeliveryStop) bool { return a == b || a != nil && b != nil && *a == *b }

// stopped decide a parada de uma correção com os resultados de agora, do mais novo para o mais antigo; was é a de antes. Só desfaz o que
// estava parado vendo tudo o que se viu para parar, e mais: o que ficou de fora da lista, ou foi apagado com os jobs antigos, não conta a favor.
func stopped(results []Result, covers func(keys []string) bool, since time.Time, was *store.DeliveryStop) *store.DeliveryStop {
	b := Check(results, covers, since)
	sees := len(results) < reviewResults || results[len(results)-1].CreatedAt.Before(since) || b.Total == brakeWindow
	switch {
	case was != nil && (!sees || b.Total < was.Total):
		return was
	case b.Held:
		return &b.DeliveryStop
	}
	return nil
}

// Stopped é uma entrega que parou sozinha, porque falhou em muitos computadores.
type Stopped struct {
	Label         string // "KB5127648", "curl 8.5.0-2ubuntu10.6", "google-chrome 142.0"
	Item, FixedIn string // a aprovação de Patch (uma delas, quando a correção tem várias CVEs)
	App, Version  string // ou a do programa
	Since         time.Time
	ApprovedBy    string    // quem aprovou, com vírgulas: a correção de várias CVEs pode ter mais de uma pessoa
	ApprovedAt    time.Time // a primeira vez
	store.DeliveryStop
}

// Names junta listas de contas separadas por vírgula, sem repetir.
func Names(list ...string) string {
	var out []string
	for _, l := range list {
		for by := range strings.SplitSeq(l, ", ") {
			if by != "" && !slices.Contains(out, by) {
				out = append(out, by)
			}
		}
	}
	return strings.Join(out, ", ")
}

// approved junta uma aprovação da mesma correção.
func (s *Stopped) approved(by string, at time.Time) {
	s.ApprovedBy = Names(s.ApprovedBy, by)
	if s.ApprovedAt.IsZero() || at.Before(s.ApprovedAt) {
		s.ApprovedAt = at
	}
}

// Stops: as entregas paradas agora, pelas aprovações.
func Stops(patches []store.PatchApproval, apps []store.ThirdPartyApproval) []Stopped {
	fixes := map[string]*Stopped{}
	for _, a := range patches {
		if a.DeliverSince == nil || a.Stop == nil {
			continue
		}
		name := FixName(a.Item, a.FixedIn)
		if f := fixes[name]; f == nil {
			fixes[name] = &Stopped{Label: name, Item: a.Item, FixedIn: a.FixedIn, Since: *a.DeliverSince, DeliveryStop: *a.Stop}
		} else if a.DeliverSince.Before(f.Since) {
			f.Since = *a.DeliverSince
		}
		fixes[name].approved(a.ApprovedBy, a.ApprovedAt)
	}
	var out []Stopped
	for _, f := range fixes {
		out = append(out, *f)
	}
	for _, a := range apps {
		if a.DeliverSince != nil && a.Stop != nil {
			s := Stopped{Label: AppName(a.AppID, a.Version), App: a.AppID, Version: a.Version, Since: *a.DeliverSince, DeliveryStop: *a.Stop}
			s.approved(a.ApprovedBy, a.ApprovedAt)
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Stopped) int { return cmp.Compare(a.Label, b.Label) })
	return out
}

// Together junta as correções que pararam pelos mesmos resultados: foram nos mesmos pedidos, e quem atende olha um motivo só. Cada programa
// tem o pedido dele, e fica à parte.
func Together(list []Stopped) (out [][]Stopped) {
	at := map[string]int{}
	for _, s := range list {
		k := fmt.Sprintf("%s %d %d %s", TypeOf(s.Item, s.FixedIn), s.Failed, s.Total, s.Reason)
		if s.App != "" {
			k = s.Label
		}
		i, ok := at[k]
		if !ok {
			i, at[k] = len(out), len(out)
			out = append(out, nil)
		}
		out[i] = append(out[i], s)
	}
	return out
}
