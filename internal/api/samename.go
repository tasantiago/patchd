package api

import (
	"cmp"
	"context"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
)

// Dois computadores do parque com o mesmo nome (docs/registros-recusados.md). Quase sempre é um só, reinstalado, e o registro antigo ficou. Mas o nome é
// o próprio computador quem diz, e quem copia um instalador registra um com o nome que quiser: antes de abrir o terminal ou revelar uma senha, a
// equipe precisa saber que há outro.

type sameName struct {
	ID, Short, Serial, Since, Seen string
	Newer                          bool // registrado depois do que está na tela
	at                             time.Time
}

const maxSameName = 5

// sameNameAs: os outros com o nome deste, o mais novo primeiro.
func (a *api) sameNameAs(ctx context.Context, id string) ([]sameName, error) {
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	name := ""
	for _, r := range rows {
		if r.ID == id {
			name = strings.TrimSpace(r.Hostname)
		}
	}
	if name == "" {
		return nil, nil
	}
	ids := []string{id}
	var out []sameName
	for _, r := range rows {
		if r.ID != id && strings.EqualFold(strings.TrimSpace(r.Hostname), name) {
			ids = append(ids, r.ID)
			serial, _ := identity.NormalizeSerial(r.Serial) // o de fábrica ("To be filled") não diz nada
			out = append(out, sameName{ID: r.ID, Short: short(r.ID), Serial: serial, Seen: ago(a.now().Sub(r.LastSeenAt))})
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	since, err := a.store.EnrolledAt(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].at = since[out[i].ID]
		out[i].Since, out[i].Newer = a.stamp(out[i].at), out[i].at.After(since[id])
	}
	slices.SortFunc(out, func(x, y sameName) int { return cmp.Or(y.at.Compare(x.at), strings.Compare(x.ID, y.ID)) })
	return out[:min(len(out), maxSameName)], nil
}

func init() {
	template.Must(pages.New("mesmo-nome").Parse(`{{define "mesmo-nome"}}{{if .SameName}}<div class="aviso atencao" role="status"><strong>{{if eq (len .SameName) 1}}Outro computador também tem este nome{{else}}Outros computadores também têm este nome{{end}}</strong>
<ul>{{range .SameName}}<li><a href="/painel/maquinas/{{.ID}}"><code>{{.Short}}</code></a>, registrado em {{.Since}}{{if .Newer}} (depois deste){{end}}, último contato {{.Seen}}{{with .Serial}}, serial {{.}}{{end}}</li>{{end}}</ul>
<span>O nome é o computador quem diz. Confira o serial antes de abrir o terminal, a tela ou revelar uma senha. Se é o mesmo, reinstalado, aposente o registro antigo.</span></div>{{end}}{{end}}`))
}
