package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As exceções por computador (docs/excecoes.md): a TV do saguão, sem teclado, cuja tela abre sem a pergunta, e o servidor físico fora do controle da BIOS. Só um
// administrador dá, com um motivo que explique, e tudo fica na trilha.

const (
	exceptionsURL      = "/painel/excecoes"
	minExceptionReason = 15
	maxExceptionReason = 200
	exceptionWords     = 3
	exceptionSoon      = 15 * 24 * time.Hour // vence logo
	maxExceptionBatch  = 100
	exceptionDays      = 180 // o prazo de partida
)

var exceptionTerms = []int{30, 90, 180, 365}

// exceptionActions: as ações da trilha, por tipo.
var exceptionActions = map[string]struct{ grant, end string }{
	store.ExceptionScreen: {"tela.sem_pergunta.autorizar", "tela.sem_pergunta.encerrar"},
	store.ExceptionBIOS:   {"bios.excecao.criar", "bios.excecao.encerrar"},
}

var errNotAudited = errors.New("a auditoria não gravou")

// auditFirst grava na trilha antes do ato: sem o registro, ele não acontece.
func (a *api) auditFirst(r *http.Request, s panel.Session, action, target, detail string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	e := store.AuditEvent{At: a.now(), Username: s.Username, Source: s.Source, Action: action, Target: target, Detail: detail, Remote: remoteIP(r), RequestID: RequestID(r.Context())}
	if err := a.store.RecordAudit(ctx, e); err != nil {
		a.logger.Error("nada foi feito: a auditoria não gravou", "acao", action, "alvo", target, "error", err, "request_id", e.RequestID)
		return errNotAudited
	}
	return nil
}

// openException: a que ninguém encerrou, daquele tipo, do computador. nil: nenhuma. A vencida também vem (Live diz).
func (a *api) openException(ctx context.Context, id, kind string) (*store.MachineException, error) {
	l, err := a.store.Exceptions(ctx, store.ExceptionFilter{Kind: kind, MachineID: id, Open: true, Limit: 1})
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// screenAccount: a conta que está na tela, a da frente do computador. Vazio: ninguém.
func screenAccount(st *protocol.MachineState) string {
	if st == nil {
		return ""
	}
	for _, u := range st.Users {
		if u.Active && u.Session == protocol.SessionConsole {
			return u.Account
		}
	}
	return ""
}

// exceptionReason confere o motivo. problem vazio: serve.
func exceptionReason(v string) (reason, problem string) {
	reason = strings.Join(strings.Fields(v), " ")
	switch n := utf8.RuneCountInString(reason); {
	case n < minExceptionReason || n > maxExceptionReason || strings.ContainsFunc(reason, unicode.IsControl):
		return reason, fmt.Sprintf("Escreva o motivo, de %d a %d caracteres.", minExceptionReason, maxExceptionReason)
	case weakReason(reason, exceptionWords):
		return reason, "O motivo não explica a exceção. Diga qual é o computador, onde fica e por que ele é assim (ex.: painel de senhas do saguão, TV sem teclado)."
	}
	return reason, ""
}

// grantExceptions dá a exceção em cada computador. why: por que um ficou de fora.
func (a *api) grantExceptions(r *http.Request, s panel.Session, kind, reason string, until *time.Time, ids []string) (made int, why []string, err error) {
	ctx := r.Context()
	fleet, err := a.fleetEquip(ctx)
	if err != nil {
		return 0, nil, err
	}
	for _, id := range ids {
		i := slices.IndexFunc(fleet, func(e equip) bool { return e.ID == id })
		if i < 0 {
			why = append(why, short(id)+": não está no parque")
			continue
		}
		e := fleet[i]
		name, x := cmp.Or(e.Name, short(id)), store.MachineException{Kind: kind, MachineID: id, Reason: reason, By: s.Username, At: a.now(), Until: until}
		detail := "motivo: " + reason
		if kind == store.ExceptionScreen {
			h, _, err := a.store.HostState(ctx, id)
			if err != nil {
				return made, why, err
			}
			if !linuxOSName(e.OS) && !strings.HasPrefix(e.OS, "Windows") {
				why = append(why, name+": a Tela remota não atende este sistema")
				continue
			}
			if x.Account = screenAccount(h.State); x.Account == "" {
				why = append(why, name+": ninguém está na tela dele agora. Ligue-o, espere o login automático entrar e tente de novo")
				continue
			}
			detail = fmt.Sprintf("só com a conta %s na tela, até %s; %s", x.Account, a.stamp(*until), detail)
		} else if virtualMachine(e.Manufacturer, e.Model) {
			why = append(why, name+": é uma máquina virtual, e já está fora sozinha")
			continue
		}
		if err := a.auditFirst(r, s, exceptionActions[kind].grant, id, detail); err != nil {
			return made, why, err
		}
		n, err := a.store.GrantException(ctx, x)
		if err != nil {
			return made, why, err
		}
		made++
		a.logger.Warn("exceção dada", "tipo", kind, "machine_id", id, "username", s.Username, "excecao", n, "conta", x.Account)
	}
	return made, why, nil
}

// exceptionGrantAction: POST /painel/excecoes. Um computador (maquina, da página dele) ou vários (nomes).
func (a *api) exceptionGrantAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	kind, one := r.PostFormValue("tipo"), r.PostFormValue("maquina")
	if _, ok := exceptionActions[kind]; !ok || one != "" && !machineIDPattern.MatchString(one) {
		http.NotFound(w, r)
		return
	}
	back := func(k, v string) { http.Redirect(w, r, exceptionBack(kind, one, k, v), http.StatusSeeOther) }
	reason, problem := exceptionReason(r.PostFormValue("motivo"))
	if problem != "" {
		back("excecao-erro", problem)
		return
	}
	var until *time.Time
	if kind == store.ExceptionScreen {
		days, _ := strconv.Atoi(r.PostFormValue("dias"))
		if !slices.Contains(exceptionTerms, days) {
			back("excecao-erro", "Escolha o prazo.")
			return
		}
		if r.PostFormValue("sem-pessoa") != "1" {
			back("excecao-erro", "Confirme que ninguém trabalha neste computador: a pergunta protege quem está na frente dele.")
			return
		}
		t := a.now().AddDate(0, 0, days)
		until = &t
	}
	ids := []string{one}
	if one == "" {
		var err error
		if ids, problem, err = a.machineList(r.Context(), r.PostFormValue("nomes")); err != nil {
			a.internalError(w, r, "ler a lista", err)
			return
		}
		switch {
		case problem != "":
			back("excecao-erro", problem)
			return
		case len(ids) == 0:
			back("excecao-erro", "Escreva o nome dos computadores, um por linha.")
			return
		case len(ids) > maxExceptionBatch:
			back("excecao-erro", fmt.Sprintf("São %d computadores, e cada pedido leva até %d.", len(ids), maxExceptionBatch))
			return
		}
	}
	made, why, err := a.grantExceptions(r, s, kind, reason, until, ids)
	switch {
	case errors.Is(err, errNotAudited):
		back("excecao-erro", "A auditoria não gravou, e a exceção não foi dada.")
	case err != nil:
		a.internalError(w, r, "gravar a exceção", err)
	case len(why) > 0:
		text := firstNames(why, 5) + "."
		if made > 0 {
			text = counted(made, "exceção dada.", "exceções dadas.") + " Ficou de fora: " + text
		}
		back("excecao-erro", text)
	default:
		back("excecao-feita", strconv.Itoa(made))
	}
}

// exceptionEndAction: POST /painel/excecoes/{id}/encerrar.
func (a *api) exceptionEndAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	machine, kind := r.PostFormValue("maquina"), r.PostFormValue("tipo")
	if _, ok := exceptionActions[kind]; err != nil || !ok || !machineIDPattern.MatchString(machine) {
		http.NotFound(w, r)
		return
	}
	x, err := a.openException(r.Context(), machine, kind)
	if err != nil {
		a.internalError(w, r, "ler a exceção", err)
		return
	}
	one := ""
	if r.PostFormValue("volta") == "maquina" {
		one = machine
	}
	back := func(k, v string) { http.Redirect(w, r, exceptionBack(kind, one, k, v), http.StatusSeeOther) }
	if x == nil || x.ID != id {
		back("excecao-erro", "Esta exceção já tinha terminado.")
		return
	}
	detail := fmt.Sprintf("exceção %d, dada por %s em %s; %s", x.ID, x.By, a.stamp(x.At), counted(x.Uses, "uso", "usos"))
	switch err := a.auditFirst(r, s, exceptionActions[kind].end, machine, detail); {
	case err != nil:
		back("excecao-erro", "A auditoria não gravou, e a exceção continua.")
		return
	}
	if _, err := a.store.EndException(r.Context(), id, s.Username, "encerrada no painel", a.now()); err != nil {
		a.internalError(w, r, "encerrar a exceção", err)
		return
	}
	back("excecao-encerrada", "1")
}

// exceptionBack: de volta à página do computador (one) ou à das exceções.
func exceptionBack(kind, one, key, value string) string {
	v, place, at := url.Values{key: {value}}, exceptionsURL, "#"+kind
	if one != "" {
		place, at = machinePath(one), "#tela-remota"
		if kind == store.ExceptionBIOS {
			v.Set("aba", "bios")
			at = "#bios-excecao"
		}
	}
	return place + "?" + v.Encode() + at
}

func exceptionFlash(v url.Values) (text string, bad bool) {
	switch {
	case v.Get("excecao-erro") != "":
		return shortError(v.Get("excecao-erro"), 700), true
	case v.Get("excecao-encerrada") != "":
		return "Exceção encerrada: o computador voltou à regra de todos.", false
	case v.Get("excecao-feita") != "":
		n, _ := strconv.Atoi(v.Get("excecao-feita"))
		return counted(min(max(n, 1), maxExceptionBatch), "exceção dada.", "exceções dadas."), false
	}
	return "", false
}

// exceptionRow é uma exceção na tela.
type exceptionRow struct {
	ID                          int64
	Kind, MachineID, Name       string
	Account, Reason, By, At     string
	Until, Left, Class          string
	Live                        bool
	Uses                        int
	Used, Ended, EndedBy, EndIs string
}

func (a *api) exceptionRow(x store.MachineException, name string) exceptionRow {
	now := a.now()
	r := exceptionRow{ID: x.ID, Kind: x.Kind, MachineID: x.MachineID, Name: cmp.Or(name, short(x.MachineID)), Account: x.Account, Reason: x.Reason, By: x.By, At: a.stamp(x.At), Live: x.Live(now), Uses: x.Uses}
	if x.UsedAt != nil {
		r.Used = a.stamp(*x.UsedAt) + ", por " + x.UsedBy
	}
	if x.EndedAt != nil {
		r.Ended, r.EndedBy, r.EndIs = a.stamp(*x.EndedAt), x.EndedBy, x.EndReason
	}
	if x.Until != nil {
		r.Until = a.stamp(*x.Until)
		switch left := x.Until.Sub(now); {
		case left <= 0:
			r.Left, r.Class = "venceu: voltou a perguntar", "nivel-erro"
		case left < exceptionSoon:
			r.Left, r.Class = "vence em "+counted(int(left/(24*time.Hour))+1, "dia", "dias"), "nivel-atencao"
		}
	}
	return r
}

// exceptionForm: o que o formulário mostra.
type exceptionForm struct {
	Kind, MachineID string
	Account         string // a conta que está na tela agora, na página do computador
	Terms           []int
	Term            int
	Min, Max        int
}

func newExceptionForm(kind, machine string) exceptionForm {
	return exceptionForm{Kind: kind, MachineID: machine, Terms: exceptionTerms, Term: exceptionDays, Min: minExceptionReason, Max: maxExceptionReason}
}

type exceptionsView struct {
	pageBase
	Bad                  bool
	ScreenOn             bool
	Screens, BIOS, Ended []exceptionRow
	ScreenForm, BIOSForm exceptionForm
	Virtual              int
}

// exceptionsPage: GET /painel/excecoes.
func (a *api) exceptionsPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v := exceptionsView{pageBase: a.baseFor(r.Context(), s, "Exceções", "excecoes"), ScreenOn: a.screenOn(), ScreenForm: newExceptionForm(store.ExceptionScreen, ""), BIOSForm: newExceptionForm(store.ExceptionBIOS, "")}
	if v.Flash, v.Bad = exceptionFlash(r.URL.Query()); v.Bad {
		v.Error, v.Flash = v.Flash, ""
	}
	fleet, err := a.fleetEquip(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	names := map[string]string{}
	for _, e := range fleet {
		names[e.ID] = e.Name
		if virtualMachine(e.Manufacturer, e.Model) {
			v.Virtual++
		}
	}
	open, err := a.store.Exceptions(r.Context(), store.ExceptionFilter{Open: true, Limit: 5000})
	if err != nil {
		a.internalError(w, r, "ler as exceções", err)
		return
	}
	all, err := a.store.Exceptions(r.Context(), store.ExceptionFilter{Limit: 1000})
	if err != nil {
		a.internalError(w, r, "ler as exceções", err)
		return
	}
	for _, x := range open {
		if row := a.exceptionRow(x, names[x.MachineID]); x.Kind == store.ExceptionScreen {
			v.Screens = append(v.Screens, row)
		} else {
			v.BIOS = append(v.BIOS, row)
		}
	}
	slices.SortStableFunc(v.Screens, func(x, y exceptionRow) int { return compareText(x.Name, y.Name) })
	slices.SortStableFunc(v.BIOS, func(x, y exceptionRow) int { return compareText(x.Name, y.Name) })
	for _, x := range all {
		if x.EndedAt != nil && len(v.Ended) < 50 {
			v.Ended = append(v.Ended, a.exceptionRow(x, names[x.MachineID]))
		}
	}
	a.render(w, r, http.StatusOK, "excecoes", v)
}

func init() {
	template.Must(pages.New("excecao-campos").Parse(`<input type="hidden" name="tipo" value="{{.Kind}}">{{if .MachineID}}<input type="hidden" name="maquina" value="{{.MachineID}}">{{else}}
<div class="campo"><label for="ex-nomes-{{.Kind}}">Computadores</label><textarea id="ex-nomes-{{.Kind}}" name="nomes" rows="4" required placeholder="um por linha: nome, patrimônio ou série"></textarea></div>{{end}}
<div class="campo"><label for="ex-motivo-{{.Kind}}">Motivo</label><input id="ex-motivo-{{.Kind}}" name="motivo" required minlength="{{.Min}}" maxlength="{{.Max}}" placeholder="{{if eq .Kind "tela"}}ex.: painel de senhas do saguão, TV sem teclado{{else}}ex.: servidor de arquivos, a senha é da equipe de infra{{end}}"></div>
{{if eq .Kind "tela"}}<div class="campo"><label for="ex-dias">Vale por</label><select id="ex-dias" name="dias">{{$t := .Term}}{{range .Terms}}<option value="{{.}}"{{if eq . $t}} selected{{end}}>{{.}} dias</option>{{end}}</select></div>
<label class="caixa"><input type="checkbox" name="sem-pessoa" value="1" required> Ninguém trabalha {{if .MachineID}}neste computador{{else}}nestes computadores{{end}}: só exibe{{if not .MachineID}}m{{end}} painel, gráfico ou senha</label>{{end}}`))
	template.Must(pages.New("excecao-fim").Parse(`<form class="inline" method="post" action="/painel/excecoes/{{.ID}}/encerrar"><input type="hidden" name="tipo" value="{{.Kind}}"><input type="hidden" name="maquina" value="{{.MachineID}}"><button class="perigo" type="submit">Encerrar</button></form>`))
	template.Must(pages.New("bios-excecao").Parse(`{{if .Outside}}<div class="card" id="bios-excecao"><div class="card-cab"><h2>Fora do controle da BIOS</h2>{{if .Virtual}}<span class="muted">máquina virtual</span>{{end}}</div>
{{if .Virtual}}<p>Esta é uma máquina virtual. A BIOS dela é a do servidor que a hospeda, sem senha nem parâmetro que o patchd possa mudar. Ela não entra na troca de senha, no padrão da casa nem nas contagens. <a href="/painel/servidores">Ver os servidores e as VMs</a>.</p>
{{else}}{{with .Exception}}<p>O patchd não troca a senha, não muda parâmetro nem a inicialização deste computador.</p><dl class="dados"><dt>Motivo</dt><dd>{{.Reason}}</dd><dt>Quem pôs</dt><dd>{{.By}}, {{.At}}</dd></dl>{{end}}{{if .Admin}}{{template "excecao-daqui" .Exception}}{{end}}{{end}}</div>
{{else if .Admin}}<details class="card" id="bios-excecao"><summary>É um servidor, e a BIOS dele não é com o patchd?</summary><form class="formulario" method="post" action="/painel/excecoes">{{template "excecao-campos" .Form}}<div class="acoes"><button type="submit">Pôr fora do controle da BIOS</button> <span class="muted">Sem troca de senha, de parâmetro nem de inicialização. Fica na trilha.</span></div></form></details>{{end}}`))
	template.Must(pages.New("excecao-daqui").Parse(`<form class="acao" method="post" action="/painel/excecoes/{{.ID}}/encerrar"><input type="hidden" name="tipo" value="{{.Kind}}"><input type="hidden" name="maquina" value="{{.MachineID}}"><input type="hidden" name="volta" value="maquina"><button class="perigo" type="submit">Encerrar a exceção</button></form>`))
	template.Must(pages.New("excecoes").Parse(`{{template "topo" .}}
<header class="painel-titulo"><span class="painel-simbolo">` + icGuia + `</span><div><h1>Exceções</h1>
<p>Somente administradores podem autorizar exceções. O motivo e o responsável ficam registrados.</p></div><a class="btn" href="/painel/configuracao?aba=auditoria">Ver auditoria</a></header>
<div class="ex-regras">
<div class="card" id="tela"><div class="card-cab"><h2>Tela remota sem confirmação <span class="muted">({{len .Screens}})</span></h2><span class="muted">TVs e painéis sem teclado</span></div>
{{if not .ScreenOn}}<p class="aviso atencao">A Tela remota está desligada: ligue em <a href="/painel/configuracao?aba=parametros">Parâmetros</a> › Acesso remoto.</p>{{end}}
{{if .Screens}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Só com esta conta na tela</th><th>Motivo</th><th>Autorizou</th><th>Vale até</th><th>Usos</th><th></th></tr></thead><tbody>
{{range .Screens}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.MachineID}}#tela-remota"><b>{{.Name}}</b></a></td><td><code>{{.Account}}</code></td><td class="col-texto">{{.Reason}}</td><td>{{.By}}<br><small class="muted">{{.At}}</small></td><td>{{.Until}}{{if .Left}}<br><span class="nivel-pill {{.Class}}">{{.Left}}</span>{{end}}</td><td>{{.Uses}}{{if .Used}}<br><small class="muted">{{.Used}}</small>{{end}}</td><td>{{template "excecao-fim" .}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma exceção ativa. Todos os acessos exigem confirmação no computador.</p>{{end}}
<details{{if .Bad}} open{{end}}><summary>Autorizar acesso sem confirmação</summary><p class="muted">A tela abre sem a pergunta só enquanto a conta que está nela agora, a do login automático, continuar lá. Com outra pessoa, o computador volta a perguntar. O aviso no alto da tela, com o nome de quem vê, continua.</p>
<form class="formulario" method="post" action="/painel/excecoes">{{template "excecao-campos" .ScreenForm}}<div class="acoes"><button type="submit">Autorizar</button></div></form></details></div>
<div class="card" id="bios"><div class="card-cab"><h2>Fora do controle da BIOS <span class="muted">({{len .BIOS}})</span></h2><span class="muted">Senha, parâmetros e inicialização</span></div>
<p>As máquinas virtuais ficam de fora sozinhas, porque a BIOS delas é a do servidor que as hospeda{{if .Virtual}} (<a href="/painel/servidores?tipo=vm">{{if eq .Virtual 1}}é uma{{else}}são {{.Virtual}}{{end}} no parque</a>){{end}}. Aqui entram os computadores físicos que a equipe não quer que o patchd altere.</p>
{{if .BIOS}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Motivo</th><th>Responsável</th><th></th></tr></thead><tbody>
{{range .BIOS}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.MachineID}}?aba=bios"><b>{{.Name}}</b></a></td><td class="col-texto">{{.Reason}}</td><td>{{.By}}<br><small class="muted">{{.At}}</small></td><td>{{template "excecao-fim" .}}</td></tr>{{end}}</tbody></table></div>{{end}}
<details><summary>Adicionar exceção da BIOS</summary><form class="formulario" method="post" action="/painel/excecoes">{{template "excecao-campos" .BIOSForm}}<div class="acoes"><button type="submit">Pôr de fora</button></div></form></details></div>
{{if .Ended}}<div class="card" id="terminadas"><div class="card-cab"><h2>Exceções encerradas</h2><span class="muted">as 50 mais novas</span></div><div class="tabela"><table><thead><tr><th>Computador</th><th>Qual</th><th>Motivo</th><th>Autorizou</th><th>Terminou</th><th>Usos</th></tr></thead><tbody>
{{range .Ended}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.MachineID}}">{{.Name}}</a></td><td>{{if eq .Kind "tela"}}Tela sem perguntar{{if .Account}}<br><small class="muted"><code>{{.Account}}</code></small>{{end}}{{else}}Fora da BIOS{{end}}</td><td class="col-texto">{{.Reason}}</td><td>{{.By}}<br><small class="muted">{{.At}}</small></td><td>{{.EndedBy}}<br><small class="muted">{{.Ended}}, {{.EndIs}}</small></td><td>{{.Uses}}{{if .Used}}<br><small class="muted">{{.Used}}</small>{{end}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
</div>{{template "fim" .}}`))
}
