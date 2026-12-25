package api

import (
	"context"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/aftereffect"
	"github.com/tasantiago/patchd/internal/alerts"
)

// O que começou depois de uma atualização (docs/lentidao.md): o programa que passou a fechar sozinho, ou a tela azul, em vários computadores
// nos dias seguintes à instalação.

const maxEffectComputers = 30

type effectSuspect struct {
	Label, Href      string
	Installed, After int
	Going            bool // a entrega ainda a leva aos que faltam
}

type effectRow struct {
	What, Versions, Since string
	N                     int
	Suspects              []effectSuspect
	Before                int
	Others, OthersOf      int
	Computers             []slowRow
	More                  int
}

// effects: o que começou, para a tela. row diz quem é o computador.
func (a *api) effects(ctx context.Context, row func(id string) slowRow) ([]effectRow, error) {
	found, err := a.effect.Find(ctx, a.now())
	if err != nil || len(found) == 0 {
		return nil, err
	}
	patches, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := a.store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]effectRow, len(found))
	for i, f := range found {
		x := effectRow{What: f.What(), Versions: strings.Join(f.Versions, ", "), Since: a.stamp(f.First), N: len(f.Computers), Before: f.Before, Others: f.Others, OthersOf: f.OthersOf}
		for _, s := range f.Suspects {
			y := effectSuspect{Label: s.Label, Installed: s.Installed, After: s.After}
			if d, going, ok := s.Approval(patches, apps); ok {
				y.Href, y.Going = alerts.DeliveryPath(d), going
			}
			x.Suspects = append(x.Suspects, y)
		}
		for _, c := range f.Computers[:min(len(f.Computers), maxEffectComputers)] {
			r := row(c.ID)
			r.Time, r.Why = a.stamp(c.InstalledAt), a.stamp(c.Began)
			x.Computers = append(x.Computers, r)
		}
		x.More = len(f.Computers) - len(x.Computers)
		out[i] = x
	}
	return out, nil
}

// effectOn: o aviso da página de uma correção ou de um programa que está entre as suspeitas. match diz se a suspeita é ela. A falha vai para
// o log: é um extra da página.
func (a *api) effectOn(ctx context.Context, match func(aftereffect.Suspect) bool) string {
	found, err := a.effect.Find(ctx, a.now())
	if err != nil {
		a.logger.Error("o que começou depois de uma atualização", "error", err, "request_id", RequestID(ctx))
		return ""
	}
	var texts []string
	for _, f := range found {
		if i := slices.IndexFunc(f.Suspects, match); i >= 0 {
			texts = append(texts, fmt.Sprintf("%s em %d dos %d computadores que a receberam", f.What(), f.Suspects[i].After, f.Suspects[i].Installed))
		}
	}
	return strings.Join(texts, "; ")
}

func init() {
	template.Must(pages.New("depois-de-atualizar").Parse(`{{if .}}<div class="card" id="depois"><div class="card-cab"><h2>Começou depois de uma atualização</h2><span class="muted">instaladas há até 3 semanas</span></div>
{{range .}}<section class="bloco"><p><b>{{.What}}</b> em <b>{{.N}}</b> computador(es), nos dias depois de receberem:</p>
<ul>{{range .Suspects}}<li>{{if .Href}}<a href="{{.Href}}">{{.Label}}</a>{{else}}{{.Label}}{{end}} <span class="muted">({{.After}} dos {{.Installed}} que a receberam{{if .Going}}; <b>ainda está indo para os outros</b>{{end}})</span></li>{{end}}</ul>
<p class="muted">Na semana antes, nos mesmos computadores: {{.Before}}.{{if .OthersOf}} Nos {{.OthersOf}} que não a receberam: {{.Others}}.{{end}} O primeiro foi em {{.Since}}.{{with .Versions}} Versão do programa: {{.}}.{{end}}</p>
<details><summary>Ver os computadores</summary><div class="tabela"><table><thead><tr><th>Computador</th><th>Lugar</th><th>Recebeu em</th><th>Começou em</th></tr></thead><tbody>{{range .Computers}}<tr>{{template "lentidao-pc" .}}<td>{{.Time}}</td><td>{{.Why}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}.</p>{{end}}</details></section>{{end}}
<p class="muted">É uma coincidência grande demais para o acaso, e não uma prova: quando várias atualizações entraram juntas, pode ter sido qualquer uma. Antes de liberar para o resto, abra a atualização e use <b>Parar a entrega</b>.</p></div>{{end}}`))
}
