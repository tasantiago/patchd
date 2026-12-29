package api

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O que mudou pouco antes do pedido (docs/pedir-ajuda.md): "ontem funcionava" costuma ter resposta na linha
// do tempo do computador. O pedido mostra só o que pode explicar, com o que a pessoa citou na frente.

const (
	beforeWindow = 3 * 24 * time.Hour
	maxBefore    = 6
)

// beforeJobs: as tarefas que mexem no computador. O diagnóstico, as perguntas e os recados só olham.
var beforeJobs = []string{jobs.TypeThirdParty, jobs.TypeWinUpdate, jobs.TypeMacUpdate, jobs.TypeUpdate, jobs.TypeInstall, jobs.TypeUninstall, jobs.TypeScript, jobs.TypeBIOSSettings, jobs.TypeBIOSBoot, jobs.TypeCommand, jobs.TypeIsolate, jobs.TypeServerURL}

type beforeRow struct {
	timelineItem
	Icon, When string
	Cited      bool // a pessoa falou disto
}

// changedBefore: o que mudou no computador nos três dias antes do pedido, o que mais explica primeiro.
func (a *api) changedBefore(ctx context.Context, t helpdesk.Ticket) ([]beforeRow, error) {
	if t.MachineID == "" {
		return nil, nil
	}
	all, err := a.timelineSince(ctx, t.MachineID, true, t.CreatedAt.Add(-beforeWindow))
	if err != nil {
		return nil, err
	}
	rank := func(r beforeRow) int {
		switch {
		case r.Cited:
			return 0
		case r.Kind == "programas":
			return 1
		case r.Kind == "desempenho" || r.Level == "erro":
			return 2
		case r.Kind == "tarefas":
			return 3
		}
		return 4
	}
	loc := a.panelLocation()
	var out []beforeRow
	for _, i := range all {
		switch {
		case i.At.After(t.CreatedAt), i.Kind == "ajuda", i.Kind == "notas", i.Kind == "seguranca" && i.Level != "erro", i.Kind == "tarefas" && !slices.Contains(beforeJobs, i.Job):
			continue
		}
		out = append(out, beforeRow{timelineItem: i, Icon: timelineIcon(i.Kind), When: i.At.In(loc).Format("02/01 15:04"),
			Cited: i.Kind == "programas" && helpdesk.Mentions(t.Text, i.Text)})
	}
	if !slices.ContainsFunc(out, func(r beforeRow) bool { return r.Kind != "reinicios" }) {
		return nil, nil // só ligou e desligou: não é mudança
	}
	slices.SortStableFunc(out, func(x, y beforeRow) int { return cmp.Compare(rank(x), rank(y)) })
	return out[:min(len(out), maxBefore)], nil
}

// tgBefore: as duas primeiras mudanças, para o pedido no robô.
func tgBefore(l []beforeRow) (h telegram.HTML) {
	for i, r := range l[:min(len(l), 2)] {
		if i == 0 {
			h = "\n\n🕒 <b>Mudou pouco antes</b>"
		}
		h += telegram.Fmt("\n• %s, %s", r.When, telegram.ClipTo(strings.TrimSuffix(r.Title+": "+r.Text, ": "), 160))
	}
	return h
}
