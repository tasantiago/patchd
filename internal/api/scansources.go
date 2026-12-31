package api

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/wuerr"
)

// Fontes de busca falhando (Aula 16.2). No lab, o WSUS recusou toda busca de uma VM por
// uma semana (0x80244007) e nada no painel mostrou: a busca chegava, com o erro guardado
// dentro dela, e a conformidade do Windows (que vem do MSRC pelo build) seguia normal. Agora
// a máquina mostra o aviso em todas as abas, e a visão geral lista quem está assim.

// maxOverviewSources limita os avisos na visão geral. A aba de falhas mostra todos.
const maxOverviewSources = 5
const patchSourcesHref = "/painel/patch?aba=fontes"
const auxSourcesHref = patchSourcesHref + "&auxiliares=1"

type sourceAlert struct {
	MachineID, Name               string
	Source, Level, Text           string
	Label, Error, Scanned, LastOK string
	since                         time.Time // a última resposta (zero: nenhuma guardada), para ordenar
}

// sourceLabel: a fonte para pessoas.
func sourceLabel(src string) string {
	switch src {
	case "wua-default":
		return "Windows Update da política (WSUS ou Microsoft)"
	case "wua-offline":
		return "catálogo offline (wsusscn2)"
	case "wua-microsoft":
		return "Microsoft Update direto (fonte reserva)"
	case "softwareupdate":
		return "softwareupdate (Apple)"
	}
	return src
}

// auxSource: as fontes que só ajudam (o catálogo offline confere, a Microsoft é a reserva):
// falhando, são atenção e não contam como "busca falhando".
func auxSource(src string) bool { return src == "wua-offline" || src == "wua-microsoft" }

// A mesma máquina pode ter várias fontes com falha. O menu e o painel contam
// computadores distintos com ao menos uma falha em fonte principal.
func countSourceMachines(list []store.SourceFailure) int {
	seen := make(map[string]bool)
	for _, f := range list {
		if !auxSource(f.Source) {
			seen[f.MachineID] = true
		}
	}
	return len(seen)
}

// sourceAlerts monta os avisos. A fonte da política, o apt, o dnf e o softwareupdate são
// erro (sem eles, a máquina não recebe nada); o catálogo offline é atenção (ele só confere).
func (a *api) sourceAlerts(list []store.SourceFailure, now time.Time) []sourceAlert {
	out := make([]sourceAlert, 0, len(list))
	for _, f := range list {
		al := sourceAlert{MachineID: f.MachineID, Name: cmp.Or(f.Hostname, f.MachineID), Source: f.Source, Level: "erro"}
		if auxSource(f.Source) {
			al.Level = "atencao"
		}
		when := "nenhuma busca guardada com resposta dela"
		if f.LastOK != nil {
			al.since = *f.LastOK
			when = fmt.Sprintf("última resposta em %s (%s)", a.stamp(*f.LastOK), ago(now.Sub(*f.LastOK)))
		}
		msg := f.Error
		if msg == "" {
			msg = "sem detalhe"
		}
		al.Label, al.Error, al.Scanned = sourceLabel(f.Source), wuerr.Annotate(msg), a.stamp(f.ScannedAt)
		if f.LastOK != nil {
			al.LastOK = when
		}
		al.Text = fmt.Sprintf("A busca no %s falha: %s. Erro na busca de %s: %s", al.Label, when, al.Scanned, al.Error)
		out = append(out, al)
	}
	// O mais grave primeiro: erro antes de atenção; depois quem está sem resposta há mais tempo.
	slices.SortStableFunc(out, func(x, y sourceAlert) int {
		if x.Level != y.Level {
			return cmp.Compare(levelRank(x.Level), levelRank(y.Level))
		}
		return x.since.Compare(y.since)
	})
	return out
}

func levelRank(l string) int {
	if l == "erro" {
		return 0
	}
	return 1
}

// machineSourceAlerts: os avisos de uma máquina, para a página dela.
func (a *api) machineSourceAlerts(r *http.Request, id string) ([]sourceAlert, error) {
	list, err := a.store.SourceFailures(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return a.sourceAlerts(list, a.now()), nil
}

// overviewSourceAttention: os avisos da visão geral, um por máquina e fonte, até o limite.
func (a *api) overviewSourceAttention(list []store.SourceFailure, now time.Time) []ovAttention {
	alerts := a.sourceAlerts(list, now)
	var out []ovAttention
	for _, al := range alerts[:min(len(alerts), maxOverviewSources)] {
		out = append(out, ovAttention{Level: al.Level, Href: machinePath(al.MachineID), Text: al.Name + ": " + al.Text})
	}
	if len(alerts) > maxOverviewSources {
		// As principais vêm antes das auxiliares. Ofereça um link por grupo truncado.
		if !auxSource(alerts[maxOverviewSources].Source) {
			out = append(out, ovAttention{Level: "atencao", Href: patchSourcesHref, Text: "Ver todas as falhas nas fontes principais"})
		}
		if auxSource(alerts[len(alerts)-1].Source) {
			out = append(out, ovAttention{Level: "atencao", Href: auxSourcesHref, Text: "Ver todas as falhas nas fontes auxiliares"})
		}
	}
	return out
}
