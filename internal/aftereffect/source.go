package aftereffect

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Store é o que a conta lê do banco.
type Store interface {
	Experiences(ctx context.Context, since time.Time) ([]store.MachineExperience, error)
	CrashOnsets(ctx context.Context, since time.Time) ([]store.CrashOnset, error)
	InstalledUpdates(ctx context.Context, since time.Time) ([]store.InstalledUpdate, error)
}

const (
	// fresh: o computador que não manda leitura há mais tempo que isso não entra na conta.
	fresh = 14 * 24 * time.Hour
	// keep: a conta lê o parque inteiro e o que começa leva horas para aparecer: refazer a toda hora não diz nada de novo.
	keep = 20 * time.Minute
)

// Service faz a conta e a guarda por alguns minutos.
type Service struct {
	Store Store

	mu   sync.Mutex
	at   time.Time
	list []Finding
}

// Find: o que começou depois de uma atualização, no parque de agora.
func (s *Service) Find(ctx context.Context, now time.Time) ([]Finding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && now.Sub(s.at).Abs() < keep {
		return s.list, nil
	}
	in, err := Read(ctx, s.Store, now)
	if err != nil {
		return nil, err
	}
	s.list, s.at = Find(in), now
	return s.list, nil
}

// Read junta o que a conta precisa.
func Read(ctx context.Context, st Store, now time.Time) (Input, error) {
	in := Input{Now: now}
	onsets, err := st.CrashOnsets(ctx, now.Add(-Look))
	if err != nil {
		return in, err
	}
	for _, o := range onsets {
		if !o.First.IsZero() && now.Sub(o.First) <= Look {
			in.Onsets = append(in.Onsets, Onset{Machine: o.MachineID, Kind: o.Kind, Name: o.Name, Label: o.Label, Version: o.Version, At: o.First})
		}
	}
	if len(in.Onsets) < minComputers { // sem quedas novas não há o que comparar, e o resto é a parte cara
		return in, nil
	}
	readings, err := st.Experiences(ctx, now.Add(-fresh))
	if err != nil {
		return in, err
	}
	for _, r := range readings {
		in.Machines = append(in.Machines, r.MachineID)
	}
	updates, err := st.InstalledUpdates(ctx, now.Add(-Look))
	if err != nil {
		return in, err
	}
	for _, u := range updates {
		in.Updates = append(in.Updates, installed(u)...)
	}
	return in, nil
}

// noise: o que se atualiza sozinho o tempo todo e não muda o que a pessoa usa: definições do antivírus, dados do XProtect e os programas da
// loja da Microsoft, que chegam sem versão.
var noise = regexp.MustCompile(`(?i)KB2267602|KB915597|KB4052623|security intelligence|informações de segurança|XProtect|Gatekeeper|MRTConfig|ConfigData|^9[A-Z0-9]{11}-`)

func installed(u store.InstalledUpdate) (out []Installed) {
	add := func(key, label, typ string) {
		if key != "" && !noise.MatchString(key) && !noise.MatchString(label) {
			out = append(out, Installed{Machine: u.MachineID, Key: key, Label: cmp.Or(label, key), Type: typ, At: u.At})
		}
	}
	if h := u.Entry; h != nil {
		title := strings.TrimSpace(h.Title)
		for _, kb := range h.KBs {
			add("KB"+strings.TrimPrefix(kb, "KB"), title, "")
		}
		if len(h.KBs) == 0 {
			add(strings.ToLower(title), title, "")
		}
		return out
	}
	var j jobs.Job
	if json.Unmarshal([]byte(u.Payload), &j) != nil {
		return nil
	}
	for _, k := range delivery.Keys(u.Type, j.Params) {
		label := k
		if u.Type == jobs.TypeThirdParty {
			if app, version, ok := strings.Cut(k, " "); ok {
				label = delivery.AppName(app, version)
			}
		}
		add(k, label, u.Type)
	}
	return out
}

// Covers: esta suspeita é a correção aprovada de um item de Patch?
func (s Suspect) Covers(item, fixedIn string) bool {
	return delivery.Covers(item, fixedIn, []string{s.Key})
}

// What: o que passou a acontecer, numa frase sem sujeito: "Editor.exe passou a fechar sozinho".
func (f Finding) What() string {
	switch f.Kind {
	case protocol.DiagCrashSystem:
		return "O computador passou a cair (tela azul ou parada do sistema)"
	case protocol.DiagCrashDriver:
		return "O vídeo passou a parar e voltar"
	}
	return cmp.Or(f.Label, f.Name) + " passou a fechar sozinho ou a parar de responder"
}

// Names: as suspeitas por extenso, a mais provável primeiro.
func (f Finding) Names() string {
	out := make([]string, len(f.Suspects))
	for i, s := range f.Suspects {
		out[i] = s.Label
	}
	return strings.Join(slices.Compact(out), "; ")
}

// Approval: a aprovação que manda esta suspeita aos computadores. going: ela ainda está indo para os que faltam.
func (s Suspect) Approval(patches []store.PatchApproval, apps []store.ThirdPartyApproval) (d delivery.Stopped, going, ok bool) {
	for _, a := range apps {
		if s.Type == jobs.TypeThirdParty && s.Key == a.AppID+" "+a.Version {
			return delivery.Stopped{Label: s.Label, App: a.AppID, Version: a.Version}, a.DeliverSince != nil && a.Stop == nil, true
		}
	}
	for _, a := range patches {
		if s.Type == jobs.TypeThirdParty || !s.Covers(a.Item, a.FixedIn) {
			continue
		}
		if !ok {
			d, ok = delivery.Stopped{Label: s.Label, Item: a.Item, FixedIn: a.FixedIn}, true
		}
		going = going || a.DeliverSince != nil && a.Stop == nil
	}
	return d, going, ok
}
