package api

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/store"
)

// A evolução da segurança dos dispositivos (docs/seguranca-dispositivos.md): refeita do histórico de
// mudanças, sem guardar uma foto por dia.

const (
	postureTrendDays   = 30
	postureTrendEvents = 50000 // mudanças lidas; mais que isto no período, a evolução não aparece
)

type postureTrend struct {
	Chart liveLine
	Since string         // "22/11"
	First map[string]int // com problema em cada conferência, no começo
	Text  string         // o que mudou, em palavras
}

// postureMoments refaz a contagem do parque em cada dia. ok falso: sem nenhuma mudança no período, ou
// com mudanças demais para ler.
func (a *api) postureMoments(ctx context.Context, all []postureRow, days []time.Time) (m []posture.Moment, first map[string]int, from time.Time, ok bool, err error) {
	ev, err := a.store.PostureEvents(ctx, store.PostureEventFilter{Since: days[0], Limit: postureTrendEvents})
	if err != nil || len(ev) == 0 || len(ev) == postureTrendEvents {
		return nil, nil, from, false, err
	}
	now := make(map[string][]posture.Result, len(all))
	for _, r := range all {
		if r.Has {
			now[r.E.ID] = r.Results
		}
	}
	past := make([]posture.Past, len(ev))
	from = ev[0].At
	for i, e := range ev {
		past[i] = posture.Past{Machine: e.MachineID, Check: e.Check, At: e.At, From: e.From}
		if e.At.Before(from) {
			from = e.At
		}
	}
	m, first = posture.Trend(now, past, days)
	return m, first, from, true, nil
}

// postureTrend: o gráfico dos últimos 30 dias. nil: ainda não há o que mostrar.
func (a *api) postureTrend(ctx context.Context, all []postureRow) (*postureTrend, error) {
	now, loc := a.now(), a.panelLocation()
	y, mo, d := now.In(loc).Date()
	var days []time.Time
	for i := postureTrendDays; i >= 1; i-- { // o fim de cada dia
		days = append(days, time.Date(y, mo, d-i+1, 0, 0, 0, 0, loc))
	}
	days = append(days, now)
	m, first, start, ok, err := a.postureMoments(ctx, all, days)
	if err != nil || !ok {
		return nil, err
	}
	// Antes da primeira mudança a linha é reta: pode ser que ninguém ainda coletasse. Começa na véspera.
	skip := 0
	for skip < len(m)-2 && m[skip+1].At.Before(start) {
		skip++
	}
	if skip > 0 { // a contagem de cada conferência é a mesma de antes: nada mudou até aqui
		m = m[skip:]
	}
	from, to := m[0].At, m[len(m)-1].At
	top := 0
	for _, x := range m {
		top = max(top, x.Bad, x.Warn)
	}
	ftop := lcCountTop(float64(top))
	path := func(v func(posture.Moment) int) string {
		parts := make([]string, len(m))
		for i, x := range m {
			parts[i] = fmt.Sprintf("%d %d", lcX(x.At, from, to), lcY(float64(v(x)), ftop))
		}
		return "M" + strings.Join(parts, "L")
	}
	last := m[len(m)-1]
	t := &postureTrend{Since: from.In(loc).Format("02/01"), First: first}
	t.Chart = liveLine{Title: "Computadores com problema, por dia", Series: []lcSeries{
		{Name: "com problema grave", Class: "sg", Path: path(func(x posture.Moment) int { return x.Bad }), Last: strconv.Itoa(last.Bad)},
		{Name: "só com ponto de atenção", Class: "s2", Path: path(func(x posture.Moment) int { return x.Warn }), Last: strconv.Itoa(last.Warn)}}}
	t.Chart.YLabels, t.Chart.Grid = lcValueLabels(ftop, func(v float64) string { return strconv.Itoa(int(math.Round(v))) })
	for i := 0; i < len(m)-1; i += max(1, len(m)/6) {
		t.Chart.XLabels = append(t.Chart.XLabels, lcLabel{X: lcX(m[i].At, from, to), Y: lcAxisY, Text: m[i].At.In(loc).Format("02/01")})
	}
	t.Text = trendText(m[0].Bad, last.Bad, t.Since)
	t.Chart.Aria = t.Chart.Title + ". " + t.Text
	return t, nil
}

// trendText: "84 com problema grave, 36 a menos que em 22/11".
func trendText(before, now int, since string) string {
	s := fmt.Sprintf("%d com problema grave", now)
	switch d := now - before; {
	case d < 0:
		return s + fmt.Sprintf(", %d a menos que em %s", -d, since)
	case d > 0:
		return s + fmt.Sprintf(", %d a mais que em %s", d, since)
	}
	return s + ", o mesmo que em " + since
}

// deltaText: a diferença na coluna da tabela, e a cor.
func deltaText(before, now int) (text, class string) {
	switch d := now - before; {
	case d < 0:
		return fmt.Sprintf("−%d", -d), "v-verde"
	case d > 0:
		return fmt.Sprintf("+%d", d), "v-vermelho"
	}
	return "igual", "v-zero"
}

// postureBadBefore: quantos computadores tinham problema grave em at. ok falso: não dá para saber.
func (a *api) postureBadBefore(ctx context.Context, at time.Time) (n int, ok bool, err error) {
	all, err := a.fleetPosture(ctx)
	if err != nil || !slices.ContainsFunc(all, func(r postureRow) bool { return r.Has }) {
		return 0, false, err
	}
	m, _, _, ok, err := a.postureMoments(ctx, all, []time.Time{at})
	if err != nil || !ok {
		return 0, false, err
	}
	return m[0].Bad, true, nil
}
