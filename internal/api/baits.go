package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
)

// As iscas contra sequestro de arquivos (docs/isca.md): o agente as põe e vigia, se o parâmetro
// mandar; o servidor guarda cada disparo, avisa com som e mostra na segurança do computador.

// BaitKey: o parâmetro das iscas.
const BaitKey = "PATCHD_ISCA"

// Os valores do parâmetro.
const (
	BaitOff     = "0"
	BaitWarn    = "avisar"
	BaitIsolate = "isolar"
)

// baitShownFor: por quanto tempo um disparo aparece na segurança do computador e do parque.
const baitShownFor = 7 * 24 * time.Hour

func (a *api) baitMode() string {
	if a.params == nil {
		return BaitOff
	}
	return cmp.Or(a.params.Value(BaitKey), BaitOff)
}

// baitPolicy: a política para o agente. nil: desligado, ou o agente é anterior.
func (a *api) baitPolicy(caps []string) *protocol.BaitPolicy {
	mode := a.baitMode()
	if mode == BaitOff || !slices.Contains(caps, protocol.CapabilityBait) {
		return nil
	}
	return &protocol.BaitPolicy{On: true, Isolate: mode == BaitIsolate}
}

// WithAlarm: ring adianta os avisos no canal e no e-mail, para o que não espera a passada de 5 minutos.
func WithAlarm(ring func()) Option { return func(a *api) { a.ring = ring } }

// takeBaits tira os disparos do estado: eles têm a tabela deles.
func takeBaits(st *protocol.MachineState) []protocol.BaitHit {
	if st == nil {
		return nil
	}
	l := st.Baits
	st.Baits = nil
	return protocol.ClipBaitHits(l)
}

// noteBaits guarda os disparos. É um extra do check-in: a falha vai para o log, e o agente repete o
// aviso por 24 horas.
func (a *api) noteBaits(r *http.Request, id string, hits []protocol.BaitHit) {
	if len(hits) == 0 {
		return
	}
	n, err := a.store.SaveBaitHits(r.Context(), id, hits, a.now())
	if err != nil {
		a.logger.Error("iscas: guardar o disparo", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
		return
	}
	if n > 0 {
		if a.ring != nil {
			a.ring()
		}
		for _, h := range hits[:min(n, len(hits))] {
			a.security(r.Context(), store.SecurityEvent{Action: siem.Bait, MachineID: id, Remote: remoteIP(r), Detail: fmt.Sprintf("%s: %s; computador isolado: %s", h.Folder, strings.Join(h.What, ", "), yesNo(h.Isolated))})
		}
		a.logger.Warn("ISCA MEXIDA: possível sequestro de arquivos", "machine_id", id, "pasta", hits[0].Folder, "isolado", hits[0].Isolated, "request_id", RequestID(r.Context()))
	}
}

type baitRow struct{ ID, Name, When, Folder, What, Writers, Done, Class string }

// baitRows: os disparos recentes de um computador, ou do parque (id vazio).
func (a *api) baitRows(ctx context.Context, id string, names map[string]string) ([]baitRow, error) {
	l, err := a.store.BaitHits(ctx, store.BaitFilter{MachineID: id, Since: a.now().Add(-baitShownFor), Limit: 50})
	if err != nil {
		return nil, err
	}
	var out []baitRow
	for _, h := range l {
		row := baitRow{ID: h.MachineID, Name: cmp.Or(names[h.MachineID], short(h.MachineID)), When: a.stamp(h.At), Folder: h.Folder,
			What: strings.Join(h.What, "; "), Writers: alerts.BaitWritersText(h), Done: alerts.BaitIsolationText(h), Class: "atencao"}
		if h.Isolated {
			row.Class = "ok"
		}
		out = append(out, row)
	}
	return out, nil
}

func init() {
	template.Must(pages.New("iscas").Parse(`{{define "iscas"}}{{if .}}<div class="card" id="iscas"><div class="card-cab"><h2>🚨 Possível sequestro de arquivos</h2><span class="muted">as iscas foram mexidas; últimos 7 dias</span></div>
<ul class="achados">{{range .}}<li class="grave"><b><a href="/painel/maquinas/{{.ID}}?aba=seguranca#isolar">{{.Name}}</a></b> · {{.When}}<br>{{.What}}<br><span class="muted">{{.Folder}}</span>{{if .Writers}}<br>Quem mais gravava: {{.Writers}} <span class="muted">(uma pista, não uma prova)</span>{{end}}<span class="faz">{{.Done}}</span></li>{{end}}</ul></div>{{end}}{{end}}`))
}
