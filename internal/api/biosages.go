package api

import (
	"bytes"
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// As senhas que a guarda tem hoje, da BIOS e do administrador local, com a idade de cada uma (docs/bios-rotacao.md). Nunca a senha, nem o envelope.

// guardedPassword: uma senha que vale hoje, ou que ficou incerta.
type guardedPassword struct {
	BIOS                      bool
	ID, Name, Building, Model string
	Account, State            string
	Since                     time.Time
	SeenAt                    *time.Time
	SeenBy, Turn              string
}

func (g guardedPassword) days(now time.Time) int {
	return int(max(now.Sub(g.Since), 0) / (24 * time.Hour))
}

// guardedPasswords junta as duas guardas, na ordem da mais velha.
func (a *api) guardedPasswords(ctx context.Context, rot biosRotation) ([]guardedPassword, error) {
	model, err := a.biosModels(ctx)
	if err != nil {
		return nil, err
	}
	turn := make(map[string]string, len(rot.Due))
	for _, d := range rot.Due {
		turn[d.plan.row.MachineID] = d.Why
	}
	out, by := []guardedPassword{}, make(map[string]lotePlan, len(rot.Plans))
	of := func(p lotePlan) guardedPassword {
		return guardedPassword{ID: p.row.MachineID, Name: cmp.Or(p.row.Hostname, short(p.row.MachineID)), Building: p.building, Model: model(p)}
	}
	for _, p := range rot.Plans {
		by[p.row.MachineID] = p
		for _, b := range p.row.Passwords {
			if b.State != store.BIOSActive && b.State != store.BIOSUncertain {
				continue
			}
			g := of(p)
			g.BIOS, g.State, g.Since, g.SeenAt, g.SeenBy, g.Turn = true, b.State, b.UpdatedAt, b.LastRevealedAt, b.LastRevealedBy, turn[p.row.MachineID]
			if p.Situation == loteLost && b.State == store.BIOSActive {
				g.State = "a BIOS está sem senha"
			}
			out = append(out, g)
		}
	}
	local, err := a.store.LocalAdminLatest(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range local {
		p, ok := by[l.MachineID]
		if !ok || l.State != store.BIOSActive && l.State != store.BIOSUncertain {
			continue // aposentado, ou sem senha valendo
		}
		g := of(p)
		g.Account, g.State, g.Since, g.SeenAt, g.SeenBy = l.Account, l.State, l.UpdatedAt, l.LastRevealedAt, l.LastRevealedBy
		out = append(out, g)
	}
	slices.SortStableFunc(out, func(x, y guardedPassword) int { return cmp.Or(x.Since.Compare(y.Since), cmp.Compare(x.ID, y.ID)) })
	return out, nil
}

// biosAges conta as idades. A incerta fica fora das faixas: não se sabe se ela vale.
func biosAges(list []guardedPassword, plans []lotePlan, now time.Time) []biosAgeRow {
	const up90, up180, up365, older, seen, unsure, none = 0, 1, 2, 3, 4, 5, 6
	rows := []biosAgeRow{{Label: "menos de 90 dias"}, {Label: "de 90 a 179 dias"}, {Label: "de 180 dias a um ano"}, {Label: "um ano ou mais", Class: "nivel-atencao"},
		{Label: "vista por alguém, e ainda vale", Class: "nivel-atencao"}, {Label: "incerta: conferir no computador", Class: "nivel-erro"}, {Label: "a BIOS está sem senha", Class: "nivel-erro", Local: -1}}
	add := func(i int, bios bool) {
		if bios {
			rows[i].BIOS++
		} else {
			rows[i].Local++
		}
	}
	for _, g := range list {
		switch {
		case g.State == store.BIOSUncertain:
			add(unsure, g.BIOS)
			continue
		case g.State != store.BIOSActive:
			continue // sumiu da BIOS: entra na conta de baixo
		}
		switch d := g.days(now); {
		case d < 90:
			add(up90, g.BIOS)
		case d < 180:
			add(up180, g.BIOS)
		case d < 365:
			add(up365, g.BIOS)
		default:
			add(older, g.BIOS)
		}
		if g.SeenAt != nil {
			add(seen, g.BIOS)
		}
	}
	for _, p := range plans {
		if p.Situation != loteExempt && p.facts.Firmware != nil && p.facts.Firmware.AdminPassword != nil && !*p.facts.Firmware.AdminPassword {
			rows[none].BIOS++
		}
	}
	return rows
}

// biosAgesCSV: GET /painel/bios/rotacao.csv.
func (a *api) biosAgesCSV(w http.ResponseWriter, r *http.Request, _ panel.Session) {
	rot, err := a.biosRotationNow(r.Context())
	var list []guardedPassword
	if err == nil {
		list, err = a.guardedPasswords(r.Context(), rot)
	}
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler as idades das senhas", err)
		return
	}
	now, data := a.now(), make([][]string, 0, len(list))
	for _, g := range list {
		kind, seen := "administrador local", ""
		if g.BIOS {
			kind = "BIOS"
		}
		if g.SeenAt != nil {
			seen = export.When(*g.SeenAt)
		}
		data = append(data, []string{kind, g.ID, g.Name, g.Building, g.Model, g.Account, g.State, export.When(g.Since), strconv.Itoa(g.days(now)), seen, g.SeenBy, g.Turn})
	}
	header := []string{"senha", "id", "computador", "predio", "modelo", "conta", "situacao", "desde_utc", "dias", "vista_em_utc", "vista_por", "na_hora_de_trocar"}
	a.sendCSV(w, r, "patchd-senhas-idade-"+now.UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}
