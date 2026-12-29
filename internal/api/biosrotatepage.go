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

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// A página Rotação das senhas (docs/bios-rotacao.md): o que está ligado, quem é o próximo, por que alguém espera, e o que parou.

const (
	biosRotateURL  = "/painel/bios/rotacao"
	biosRotateRows = 50
	biosRotateDays = 90 // as últimas trocas
)

type biosHoldRow struct{ Scope, Label, Reason, When string }

type biosDueRow struct{ ID, Name, Model, Why, Since, Wait string }

type biosTurnRow struct {
	ID, Name, When, By, State, Level, Result string
	at                                       time.Time
}

// biosAgeRow: uma faixa de idade, com quantos computadores em cada guarda.
type biosAgeRow struct {
	Label       string
	BIOS, Local int
	Class       string
}

type biosRotateView struct {
	pageBase
	Ages                 []biosAgeRow
	Copy                 biosCopyState
	LocalDays            int    // a troca da senha do administrador local, em dias; 0: só a pedido
	Ready                string // por que o servidor não grava senhas; vazio: grava
	On                   bool
	Rules                []string
	Limit, Left          int
	Holds                []biosHoldRow
	Next                 []biosDueRow
	NextMore, Waiting    int
	Turns                []biosTurnRow
	TurnsMore, TurnsDays int
	Good, Bad            int
	MinReason, MaxReason int
}

// biosRotatePage: GET /painel/bios/rotacao.
func (a *api) biosRotatePage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v := biosRotateView{pageBase: a.baseFor(r.Context(), s, "Rotação das senhas", "bios"), TurnsDays: biosRotateDays, MinReason: minReasonLength, MaxReason: maxReasonLength}
	q := r.URL.Query()
	switch {
	case q.Has("continua"):
		v.Flash = "A troca automática continua. Ela recomeça por um computador de cada modelo."
	case q.Get("erro") == "motivo":
		v.Error = fmt.Sprintf("Escreva o que foi visto e resolvido (de %d a %d caracteres).", minReasonLength, maxReasonLength)
	case q.Get("erro") == "vazia":
		v.Error = "Ainda não há senha guardada para copiar."
	case q.Get("erro") == "solta":
		v.Error = "Essa parada já não existe: alguém mandou continuar antes."
	}
	switch {
	case a.escrow == nil:
		v.Ready = "falta a chave de guarda (PATCHD_BIOS_ESCROW_KEY_FILE)"
	case a.jobKey == nil:
		v.Ready = "falta a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE)"
	}
	rot, err := a.biosRotationNow(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler a rotação das senhas da BIOS", err)
		return
	}
	c, now := rot.Config, a.now()
	v.On, v.Limit, v.Left = c.on(), c.PerDay, rot.Gate.Left()
	if c.Days > 0 {
		v.Rules = append(v.Rules, fmt.Sprintf("a cada %d dias", c.Days))
	}
	if c.Seen > 0 {
		v.Rules = append(v.Rules, fmt.Sprintf("%d horas depois de alguém ver", int(c.Seen/time.Hour)))
	}
	if c.New {
		v.Rules = append(v.Rules, "em quem está sem nenhuma")
	}
	for _, h := range rot.Holds {
		if h.On() {
			v.Holds = append(v.Holds, biosHoldRow{h.Scope, biosHoldScope(h.Scope), h.Reason, a.stamp(h.HeldAt)})
		}
	}
	guard, err := a.guardedPasswords(r.Context(), rot)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler as senhas do administrador local", err)
		return
	}
	if v.Copy, err = a.biosCopyState(r.Context(), guard); err != nil {
		a.internalError(w, r, "ler a última cópia de emergência", err)
		return
	}
	v.Ages, v.LocalDays = biosAges(guard, rot.Plans, now), a.localAdminDays()
	// A vez de cada um, como a próxima passada faria.
	for _, d := range rot.Due {
		row := biosDueRow{ID: d.plan.row.MachineID, Name: cmp.Or(d.plan.row.Hostname, short(d.plan.row.MachineID)), Model: d.Model, Why: d.Why, Wait: d.Wait}
		if !d.Since.IsZero() {
			row.Since = a.stamp(d.Since)
		}
		if row.Wait == "" {
			row.Wait = rot.Gate.Take(d.Model)
		}
		if row.Wait != "" {
			v.Waiting++
		}
		if len(v.Next) == biosRotateRows {
			v.NextMore++
			continue
		}
		v.Next = append(v.Next, row)
	}
	since := now.AddDate(0, 0, -biosRotateDays)
	for _, p := range rot.Plans {
		for _, b := range p.row.Passwords {
			if b.State == store.BIOSPending && b.JobID == 0 || b.UpdatedAt.Before(since) {
				continue
			}
			t := biosTurnRow{ID: p.row.MachineID, Name: cmp.Or(p.row.Hostname, short(p.row.MachineID)), When: a.stamp(b.UpdatedAt), By: b.CreatedBy, Result: b.Result, at: b.UpdatedAt}
			switch b.State {
			case store.BIOSActive, store.BIOSReplaced:
				t.State, t.Level = "gravada", "ok"
				v.Good++
			case store.BIOSPending:
				t.State = "a caminho"
			case store.BIOSFailed:
				t.State, t.Level = "a BIOS recusou", "erro"
				v.Bad++
			case store.BIOSUncertain:
				t.State, t.Level = "incerta: conferir no computador", "erro"
				v.Bad++
			}
			v.Turns = append(v.Turns, t)
		}
	}
	slices.SortStableFunc(v.Turns, func(x, y biosTurnRow) int { return cmp.Or(y.at.Compare(x.at), cmp.Compare(x.ID, y.ID)) })
	if n := len(v.Turns) - biosRotateRows; n > 0 {
		v.Turns, v.TurnsMore = v.Turns[:biosRotateRows], n
	}
	a.render(w, r, http.StatusOK, "bios-rotacao", v)
}

// biosResumeAction: POST /painel/bios/rotacao/continuar (escopo, motivo). Só uma pessoa solta uma parada, e diz por quê.
func (a *api) biosResumeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := len([]rune(reason)); n < minReasonLength || n > maxReasonLength {
		http.Redirect(w, r, biosRotateURL+"?erro=motivo", http.StatusSeeOther)
		return
	}
	a.resumeBIOSAuto(w, r, s, store.BIOSAutoPassword, r.PostFormValue("escopo"), reason, biosRotateURL)
}

// resumeBIOSAuto solta uma parada, com a trilha antes: sem ela, continua parado.
func (a *api) resumeBIOSAuto(w http.ResponseWriter, r *http.Request, s panel.Session, kind, scope, reason, back string) {
	holds, err := a.store.BIOSHolds(r.Context(), kind)
	if err != nil {
		a.internalError(w, r, "ler as paradas da BIOS", err)
		return
	}
	if !slices.ContainsFunc(holds, func(h biosauto.Hold) bool { return h.Scope == scope && h.On() }) {
		http.Redirect(w, r, back+"?erro=solta", http.StatusSeeOther)
		return
	}
	now := a.now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(ctx, store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: "bios.auto.continuar", Target: biosHoldScope(scope),
		Detail: map[string]string{store.BIOSAutoPassword: "troca automática das senhas", store.BIOSAutoStandard: "padrão automático"}[kind] + "; motivo: " + reason, Remote: remoteIP(r), RequestID: RequestID(ctx)}); err != nil {
		a.internalError(w, r, "registrar na auditoria", err)
		return
	}
	if _, err := a.store.ResumeBIOSAuto(ctx, kind, scope, s.Username, now); err != nil {
		a.internalError(w, r, "soltar a parada da BIOS", err)
		return
	}
	http.Redirect(w, r, back+"?continua=1", http.StatusSeeOther)
}

func init() {
	template.Must(pages.New("bios-rotacao").Parse(`{{template "topo" .}}
<p><a href="/painel/bios">← Controle da BIOS</a></p>
<h1>Rotação das senhas</h1>
{{if .Ready}}<p class="aviso atencao">O servidor ainda não grava senhas na BIOS: {{.Ready}}.</p>{{end}}
{{range $i, $h := .Holds}}<div class="aviso erro" role="alert"><p><b>Parada em {{$h.Label}}</b>, desde {{$h.When}}: {{$h.Reason}}.</p>
<form class="acao" method="post" action="/painel/bios/rotacao/continuar"><input type="hidden" name="escopo" value="{{$h.Scope}}"><label for="cont-{{$i}}">Já viu o que falhou?</label> <input id="cont-{{$i}}" name="motivo" required minlength="{{$.MinReason}}" maxlength="{{$.MaxReason}}" placeholder="O que foi visto e resolvido"> <button type="submit">Continuar</button></form></div>
{{end}}<div class="card" id="regra"><div class="card-cab"><h2>Troca automática da senha da BIOS</h2><span class="nivel-pill {{if .Holds}}erro{{else if .On}}ok{{end}}">{{if not .On}}desligada{{else if .Holds}}parada{{else}}ligada{{end}}</span></div>
{{if .On}}<p>Troca {{range $i, $r := .Rules}}{{if $i}}; {{end}}{{$r}}{{end}}. Até <b>{{.Limit}}</b> por dia; hoje ainda cabem <b>{{.Left}}</b>.</p>{{else}}<p>Hoje a senha só muda quando alguém pede, num computador ou em <a href="/painel/bios/lote">lote</a>.</p>{{end}}
<p class="muted">Um computador de cada modelo vai antes dos outros. Se ele falhar, o modelo para; três falhas param tudo, e o aviso vai para o canal. <a href="/painel/configuracao?aba=parametros">Mudar em Parâmetros › Senha da BIOS e padrão</a></p></div>
<div class="card" id="idades"><div class="card-cab"><h2>Há quanto tempo valem</h2><a href="/painel/bios/rotacao.csv">planilha</a></div>
<div class="tabela"><table><thead><tr><th>Idade da senha</th><th>BIOS</th><th>Administrador local</th></tr></thead><tbody>
{{range .Ages}}<tr><td>{{.Label}}</td><td>{{if and .BIOS .Class}}<span class="{{.Class}}">{{.BIOS}}</span>{{else}}{{.BIOS}}{{end}}</td><td>{{if lt .Local 0}}—{{else if and .Local .Class}}<span class="{{.Class}}">{{.Local}}</span>{{else}}{{.Local}}{{end}}</td></tr>{{end}}</tbody></table></div>
<p class="muted">A do administrador local do Windows, do Mac e do Linux troca {{if .LocalDays}}a cada {{.LocalDays}} dias, e um dia depois de vista{{else}}um dia depois de vista; o prazo está desligado{{end}}.</p></div>
<div class="card" id="proximas"><div class="card-cab"><h2>Na hora de trocar</h2>{{if .Next}}<span class="muted">{{.Waiting}} esperando</span>{{end}}</div>
{{if .Next}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Por que</th><th>O que falta</th></tr></thead><tbody>
{{range .Next}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a><br><small class="muted">{{.Model}}</small></td><td>{{.Why}}{{if .Since}}<br><small class="muted">desde {{.Since}}</small>{{end}}</td><td>{{if .Wait}}{{.Wait}}{{else}}<span class="nivel-ok">vai na próxima passada, em até 10 minutos</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .NextMore}}<p class="muted">E mais {{.NextMore}}.</p>{{end}}{{else}}<p class="vazio">{{if .On}}Ninguém: todas as senhas estão no prazo.{{else}}Com a troca automática desligada, ninguém entra na fila.{{end}}</p>{{end}}</div>
<div class="card" id="copia"><div class="card-cab"><h2>Cópia de emergência</h2>{{if .Copy.Total}}<span class="nivel-pill {{if .Copy.Never}}erro{{else if .Copy.Missing}}atencao{{else}}ok{{end}}">{{if .Copy.Never}}nenhuma{{else if .Copy.Missing}}desatualizada{{else}}em dia{{end}}</span>{{end}}</div>
{{if .Copy.Total}}<p>{{if .Copy.Never}}Nenhuma cópia nos registros. Se o servidor se perder, as {{.Copy.Total}} senhas vão junto.{{else}}A última saiu em {{.Copy.When}}, por {{.Copy.By}}.{{if .Copy.Missing}} Depois dela, <b>{{.Copy.Missing}}</b> das {{.Copy.Total}} senhas mudaram.{{else}} Ela tem as {{.Copy.Total}} senhas de hoje.{{end}}{{end}}</p>
<form method="post" action="/painel/bios/copia"><button type="submit">Baixar a cópia cifrada</button></form>
<p class="muted">Tem as senhas da BIOS e do administrador local e as chaves do FileVault dos Macs, fechadas: só a chave de guarda, que fica no cofre, as abre. Para sair sozinha todo dia, agende <code>patchd-server bios export</code>. Para provar que a chave do cofre serve, <code>patchd-server bios check</code>.</p>{{else}}<p class="vazio">Ainda não há senha guardada.</p>{{end}}</div>
<div class="card" id="ultimas"><div class="card-cab"><h2>Últimas trocas</h2><span class="muted">{{.TurnsDays}} dias: {{.Good}} gravada(s), {{.Bad}} com problema</span></div>
{{if .Turns}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Situação</th><th>Pedida por</th></tr></thead><tbody>
{{range .Turns}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a><br><small class="muted">{{.When}}</small></td><td><span{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.State}}</span>{{if .Result}}<br><small class="muted">{{.Result}}</small>{{end}}</td><td>{{.By}}</td></tr>{{end}}</tbody></table></div>
{{if .TurnsMore}}<p class="muted">E mais {{.TurnsMore}}, mais antigas.</p>{{end}}{{else}}<p class="vazio">Nenhuma senha trocada neste período.</p>{{end}}</div>
{{template "fim" .}}`))
}
