package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O diagnóstico da máquina para o atendimento (docs/diagnostico.md): o botão da aba
// Diagnóstico (ou o /maquina do robô) cria o job diagnostico, o agente lê o que costuma
// explicar um chamado e o servidor diz o que está errado e o que fazer (internal/diagnose).
// Só leitura na máquina. Quem está no canal em tempo real responde em menos de um minuto.

const (
	diagnosisTTL     = 2 * time.Hour
	diagnosisRefresh = 5 // segundos, enquanto se espera
	// diagnosisRefreshFor: depois disso sem resposta (máquina desligada), a página para de se
	// recarregar sozinha.
	diagnosisRefreshFor = 5 * time.Minute
)

// requestDiagnosis cria o job do diagnóstico. refusal: por que nada foi pedido, para quem
// pediu; open: o job em aberto que já vai responder.
func (a *api) requestDiagnosis(ctx context.Context, id, by string) (rec jobs.Record, open int64, refusal string, err error) {
	if a.jobKey == nil {
		return rec, 0, "o servidor está sem a chave de jobs", nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return rec, 0, "", err
	}
	if !slices.Contains(caps, protocol.CapabilityDiagnose) {
		return rec, 0, "o agente desta máquina é anterior ao diagnóstico: atualize o agente", nil
	}
	if open, err = a.openJob(ctx, id, jobs.TypeDiagnose); err != nil || open > 0 {
		return rec, open, "", err
	}
	rec, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeDiagnose, TTL: diagnosisTTL, By: by}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, 0, "a máquina foi aposentada ou não existe mais", nil
	}
	return rec, 0, "", err
}

// diagnosisAction: POST /painel/maquinas/{id}/diagnostico.
func (a *api) diagnosisAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	back := machinePath(id) + "?aba=diagnostico"
	rec, open, refusal, err := a.requestDiagnosis(r.Context(), id, s.Username)
	switch {
	case err != nil:
		a.internalError(w, r, "pedir o diagnóstico", err)
		return
	case refusal != "":
		http.Redirect(w, r, back+"&erro=diagnostico", http.StatusSeeOther)
		return
	case open == 0:
		a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "username", s.Username,
			"request_id", RequestID(r.Context()))
		a.audit(r, s, "job.criar", id, fmt.Sprintf("job %d · %s", rec.ID, typeLabel(rec.Type)))
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// diagnosisContext: o que o servidor já sabia da máquina e entra na leitura.
func (a *api) diagnosisContext(ctx context.Context, id string) (diagnose.Context, error) {
	c := diagnose.Context{Now: a.now()}
	family, _, err := a.store.MachinePlatform(ctx, id)
	if err != nil {
		return c, err
	}
	c.OS = family
	h, ok, err := a.store.HostState(ctx, id)
	if err != nil {
		return c, err
	}
	if ok && h.State != nil {
		c.Disks = h.State.Disks
	}
	c.RebootPending, err = a.canReboot(ctx, id)
	return c, err
}

type diagFindingRow struct {
	diagnose.Finding
	New bool // não estava no diagnóstico anterior
}

// Coded: onde um código pode estar ("Tela azul 0x00000133", "Spooler (erro 1067)").
func (r diagFindingRow) Coded() string { return r.Title + " " + r.Detail }

type diagHistoryRow struct {
	Href, When, By, Summary, Level string
	Current                        bool
}

type diagTable struct {
	Title, Note string
	Head        []string
	Rows        [][]string
}

type diagView struct {
	CanAsk   bool // pode pedir: o admin e o atendimento
	Message  bool // o agente mostra recados
	Refusal  string
	Waiting  string // o pedido em aberto
	Has      bool
	When, By string
	Summary  string
	Level    string
	Problems []diagFindingRow
	Good     []diagFindingRow
	Tables   []diagTable
	Errors   []string
	History  []diagHistoryRow
	Fixes    quickFixView // docs/correcoes-rapidas.md
}

// diagnosisView monta a aba. refresh: a página se recarrega enquanto espera a resposta.
func (a *api) diagnosisView(r *http.Request, id string, support bool) (v *diagView, refresh bool, err error) {
	ctx := r.Context()
	v = &diagView{CanAsk: support}
	if support {
		if v.Message, err = a.canMessage(ctx, id); err != nil {
			return nil, false, err
		}
	}
	list, err := a.store.Diagnostics(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if a.jobKey == nil {
		v.Refusal = "O servidor está sem a chave de jobs: não dá para pedir o diagnóstico."
	} else {
		caps, err := a.store.MachineCapabilities(ctx, id)
		if err != nil {
			return nil, false, err
		}
		if !slices.Contains(caps, protocol.CapabilityDiagnose) {
			v.Refusal = "O agente desta máquina é anterior ao diagnóstico. Atualize o agente para usar esta aba."
		}
	}
	js, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		return nil, false, err
	}
	for _, j := range js {
		if j.Type == jobs.TypeDiagnose && !jobs.Final(j.State) && j.NotAfter.After(a.now()) {
			v.Waiting = fmt.Sprintf("Diagnóstico %s %s (job %d). A máquina responde no próximo contato", askedBy(j.CreatedBy), ago(a.now().Sub(j.CreatedAt)), j.ID)
			refresh = a.now().Sub(j.CreatedAt) < diagnosisRefreshFor
			break
		}
	}
	fixes, fixing, err := a.quickFixView(ctx, id, support, false, js)
	if err != nil {
		return nil, false, err
	}
	v.Fixes, refresh = fixes, refresh || fixing
	if refresh { // a página se recarrega, e apagaria o recado no meio
		v.Message = false
	}
	if len(list) == 0 {
		return v, refresh, nil
	}
	c, err := a.diagnosisContext(ctx, id)
	if err != nil {
		return nil, false, err
	}
	at := 0
	if n, err := strconv.ParseInt(r.URL.Query().Get("diagnostico"), 10, 64); err == nil {
		if i := slices.IndexFunc(list, func(d store.MachineDiagnosis) bool { return d.JobID == n }); i >= 0 {
			at = i
		}
	}
	judged := func(i int) []diagnose.Finding {
		cc := c
		cc.Now = list[i].Data.CollectedAt
		if i > 0 { // os discos e o reinício são os de agora: não valem para um retrato antigo
			cc.Disks, cc.RebootPending = nil, false
		}
		return diagnose.Judge(list[i].Data, cc)
	}
	d := list[at]
	findings := judged(at)
	v.Has, v.When, v.By = true, a.stamp(d.Data.CollectedAt), askedBy(d.By)
	v.Summary, v.Level = diagnose.Summary(findings)
	var before map[string]bool
	if at+1 < len(list) {
		before = map[string]bool{}
		for _, f := range judged(at + 1) {
			before[f.Area+f.Title] = true
		}
	}
	for _, f := range findings {
		row := diagFindingRow{Finding: f}
		switch f.Level {
		case diagnose.LevelError, diagnose.LevelWarn:
			// Só o que vem do retrato se compara (os discos e o reinício são os de agora).
			row.New = before != nil && !before[f.Area+f.Title] && f.Area != "Disco" && f.Title != "Reinício pendente"
			v.Problems = append(v.Problems, row)
		default:
			v.Good = append(v.Good, row)
		}
	}
	v.Errors = d.Data.Errors
	v.Tables = a.diagTables(d.Data, support)
	for i, h := range list {
		text, level := diagnose.Summary(judged(i))
		v.History = append(v.History, diagHistoryRow{Href: fmt.Sprintf("%s?aba=diagnostico&diagnostico=%d", machinePath(id), h.JobID),
			When: a.stamp(h.Data.CollectedAt), By: h.By, Summary: text, Level: level, Current: i == at})
	}
	return v, refresh, nil
}

// diagTables: os fatos, para quem quer ir além do veredito. As mensagens do log do sistema (que
// podem citar arquivos e contas) só para o admin.
func (a *api) diagTables(d protocol.Diagnosis, admin bool) []diagTable {
	var out []diagTable
	if len(d.Processes) > 0 {
		t := diagTable{Title: "O que pesa agora", Head: []string{"Processo", "PID", "CPU", "Memória"}}
		for _, p := range d.Processes {
			t.Rows = append(t.Rows, []string{p.Name, strconv.FormatInt(p.PID, 10), strconv.FormatFloat(p.CPU, 'f', 1, 64) + "%", bytesLabel(p.Memory)})
		}
		out = append(out, t)
	}
	if admin && len(d.Events) > 0 {
		t := diagTable{Title: "Erros nas últimas 24 horas", Note: "do log do sistema, agrupados", Head: []string{"Origem", "Vezes", "Último", "Mensagem"}}
		for _, e := range d.Events {
			src := e.Source
			if e.ID != 0 {
				src += fmt.Sprintf(" (%d)", e.ID)
			}
			if e.Level == protocol.DiagCritical {
				src += " · crítico"
			}
			t.Rows = append(t.Rows, []string{src, strconv.Itoa(e.Count), a.stamp(e.Last), dash(e.Message)})
		}
		out = append(out, t)
	}
	if len(d.Shares) > 0 {
		t := diagTable{Title: "Pastas de rede", Note: "abertas com a conta de cada pessoa; nada do que há nelas é lido", Head: []string{"Unidade", "Endereço", "De quem", "Situação"}}
		for _, x := range d.Shares {
			state := "abre"
			if x.Problem != "" {
				state = "não abre"
			}
			t.Rows = append(t.Rows, []string{dash(x.Drive), x.Path, dash(x.Person), state})
		}
		out = append(out, t)
	}
	if d.Printing != nil && len(d.Printing.Printers) > 0 {
		t := diagTable{Title: "Impressoras da máquina", Note: "as de cada usuário (conectadas pela rede no perfil) não aparecem aqui", Head: []string{"Impressora", "Fila", "Situação"}}
		for _, p := range d.Printing.Printers {
			name, state := p.Name, "em ordem"
			if p.Default {
				name += " (padrão)"
			}
			if p.Problem != "" {
				state = p.Problem
			}
			t.Rows = append(t.Rows, []string{name, strconv.Itoa(p.Jobs), state})
		}
		out = append(out, t)
	}
	if len(d.Services) > 0 {
		t := diagTable{Title: "Serviços automáticos parados", Note: "parado com código 0 costuma ser normal: o sistema inicia quando precisa", Head: []string{"Serviço", "Nome", "Estado", "Código"}}
		for _, s := range d.Services {
			t.Rows = append(t.Rows, []string{dash(s.Label), s.Name, s.State, strconv.FormatInt(s.ExitCode, 10)})
		}
		out = append(out, t)
	}
	if len(d.DiskHealth) > 0 {
		t := diagTable{Title: "Saúde dos discos", Head: []string{"Disco", "Tipo", "Situação", "Vida gasta", "Temperatura"}}
		for _, h := range d.DiskHealth {
			state := "não informada"
			if h.Failing != nil {
				state = "em ordem"
				if *h.Failing {
					state = "com defeito"
				}
			}
			if h.Status != "" && (h.Failing == nil || *h.Failing) {
				state += " (" + h.Status + ")"
			}
			wear, temp := "—", "—"
			if h.Wear != nil {
				wear = strconv.Itoa(*h.Wear) + "%"
			}
			if h.TempC != nil {
				temp = strconv.Itoa(*h.TempC) + " °C"
			}
			t.Rows = append(t.Rows, []string{h.Model, dash(h.Kind), state, wear, temp})
		}
		out = append(out, t)
	}
	return out
}

// --- No robô do Telegram ---------------------------------------------------------------

const tgDiagnose = "diagnostico" // o botão "Diagnóstico" do /maquina

// tgDiagnoseRequest pede o diagnóstico. Sem o código do autenticador: é só leitura, como o
// próprio /maquina (a conta vinculada já foi conferida); fica na trilha.
func (a *api) tgDiagnoseRequest(ctx context.Context, c *telegram.Client, l store.TelegramLink, chat int64, id string) {
	rec, open, refusal, err := a.requestDiagnosis(ctx, id, l.Username)
	switch {
	case err != nil:
		a.logger.Error("Telegram: pedir o diagnóstico", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, tgWarn("Erro ao pedir o diagnóstico; tente de novo em instantes."), nil)
		return
	case refusal != "":
		a.tgSend(ctx, c, chat, tgWarn("Nada foi pedido: "+refusal+"."), nil)
		return
	case open > 0:
		a.tgSend(ctx, c, chat, telegram.Fmt("🩺 Já há um diagnóstico a caminho (job %d). %s", open,
			a.tgWatchJob(ctx, l, id, open, "Mando o resultado aqui.")), nil)
		return
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "job.criar", id, fmt.Sprintf("job %d · %s · %s", rec.ID, typeLabel(rec.Type), tgViaTelegram))
	a.tgSend(ctx, c, chat, telegram.Fmt("🩺 Diagnóstico pedido (job %d). %s", rec.ID,
		a.tgWatchJob(ctx, l, id, rec.ID, "Com a máquina ligada, o resultado chega aqui em cerca de um minuto.")), nil)
}

// tgDiagnosisText: o resultado do diagnóstico para a conversa: só o que está errado, com o que
// fazer. ok falso: o job não trouxe diagnóstico (falhou, venceu).
func (a *api) tgDiagnosisText(ctx context.Context, j store.JobRow, title string) (text telegram.HTML, kb telegram.Keyboard, ok bool, err error) {
	list, err := a.store.Diagnostics(ctx, j.MachineID)
	if err != nil {
		return "", nil, false, err
	}
	i := slices.IndexFunc(list, func(d store.MachineDiagnosis) bool { return d.JobID == j.ID })
	if i < 0 {
		return "", nil, false, nil
	}
	c, err := a.diagnosisContext(ctx, j.MachineID)
	if err != nil {
		return "", nil, false, err
	}
	findings := diagnose.Judge(list[i].Data, c)
	sum, level := diagnose.Summary(findings)
	icon := map[string]string{diagnose.LevelError: "🔴", diagnose.LevelWarn: "🟡", diagnose.LevelOK: "🟢"}
	h := telegram.Fmt("🩺 <b>Diagnóstico de %s</b>\n%s %s", title, icon[level], sum)
	n := 0
	for _, f := range findings {
		if f.Level != diagnose.LevelError && f.Level != diagnose.LevelWarn {
			continue
		}
		if n++; n > tgDiagFindings {
			h += "\n\n" + tgHint("… e mais; veja no painel.")
			break
		}
		h += telegram.Fmt("\n\n%s <b>%s</b>", icon[f.Level], telegram.ClipTo(f.Title, 200))
		if f.Detail != "" {
			h += telegram.Fmt("\n%s", telegram.ClipTo(f.Detail, 200))
		}
		if f.Do != "" {
			h += "\n" + telegram.I("→ "+telegram.ClipTo(f.Do, 260))
		}
	}
	if up := bootText(list[i].Data); up != "" {
		h += telegram.Fmt("\n\n⏱ %s", up)
	}
	if a.publicURL != "" {
		h += "\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+machinePath(j.MachineID)+"?aba=diagnostico", "Ver tudo no painel")
	}
	kb, err = a.tgDiagnosisButtons(ctx, j.MachineID, findings)
	return h, kb, true, err
}

const tgDiagFindings = 8

func bootText(d protocol.Diagnosis) string {
	if d.BootAt == nil {
		return ""
	}
	return "Ligada " + ago(d.CollectedAt.Sub(*d.BootAt))
}

// --- Tela -------------------------------------------------------------------------------

const diagCSS = `
.achados{list-style:none;margin:0;padding:0}.achados li{padding:.6rem .85rem;margin:0 0 .5rem;border-left:4px solid var(--borda);background:#fafbfc;border-radius:4px;overflow-wrap:anywhere}
.achados li.erro{border-left-color:var(--vermelho);background:#fdf2f2}.achados li.atencao{border-left-color:var(--laranja);background:#fffaf0}.achados li.ok{border-left-color:var(--verde-ok)}
.achados .ach-area{display:inline-block;margin-right:.4rem;font-size:.72rem;font-weight:600;text-transform:uppercase;letter-spacing:.03em;color:var(--muted)}
form.formulario textarea{font:inherit;width:100%;padding:.5rem .7rem;border:1px solid var(--borda);border-radius:6px;resize:vertical}
.help-texto{white-space:pre-line;overflow-wrap:anywhere;margin:.35rem 0 0}.guias{list-style:none;margin:.4rem 0 0;padding:0}.guias>li{padding:.55rem 0;border-top:1px solid var(--borda)}.guias summary{cursor:pointer}.fotos{list-style:none;display:flex;flex-wrap:wrap;gap:.8rem;margin:.8rem 0 0;padding:0}.fotos li{max-width:22rem}.fotos img{display:block;width:100%;height:auto;border:1px solid var(--borda);border-radius:6px;margin:0 0 .25rem}.help-acoes{display:flex;flex-wrap:wrap;gap:.5rem;margin-top:.6rem}
.help-hist{list-style:none;margin:0;padding:0}.help-hist li{padding:.5rem .85rem;margin:0 0 .5rem;border-left:4px solid var(--azul);background:#fafbfc;border-radius:4px}.help-hist li.pessoa{border-left-color:var(--laranja)}
.achados .faz{display:block;margin-top:.2rem}.achados .faz::before{content:"→ ";color:var(--azul);font-weight:700}
.achados .ach-novo{display:inline-block;margin-left:.4rem;padding:0 .4rem;border-radius:999px;background:var(--azul);color:#fff;font-size:.68rem;font-weight:600;vertical-align:middle}
.achados.bons{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(20rem,100%),1fr));gap:.5rem}.achados.bons li{margin:0;font-size:.9rem}
.achados form.corrigir{margin:.45rem 0 .1rem}
.correcoes{list-style:none;margin:0;padding:0}.correcoes li{display:flex;flex-wrap:wrap;align-items:center;gap:.35rem .9rem;padding:.55rem 0;border-bottom:1px solid var(--borda)}.correcoes li:last-child{border-bottom:0}
.correcoes form{margin:0;flex:0 0 17rem;max-width:100%}.correcoes form button{width:100%}.correcoes li>span{flex:1 1 18rem;min-width:0;font-size:.9rem;color:var(--muted)}.correcoes b{color:var(--texto);font-weight:600}
.perguntar span{display:block;color:var(--texto)}.perguntar span::before{content:"• ";color:var(--azul)}
.diag-topo{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem 1rem}.diag-topo form{margin:0}.diag-topo .diag-resumo{font-size:1.05rem;font-weight:600}
`

func init() {
	template.Must(pages.New("diagnostico-aba").Parse(`{{define "diagnostico-aba"}}
<div class="card" id="diagnostico"><div class="card-cab"><h2>Diagnóstico</h2>{{if .V.Has}}<span class="muted">coletado em {{.V.When}}, {{.V.By}}</span>{{end}}</div>
<div class="diag-topo">{{if .V.Has}}<span class="diag-resumo nivel-{{.V.Level}}">{{.V.Summary}}</span>{{end}}
{{if and .V.CanAsk (not .V.Refusal) (not .V.Waiting)}}<form method="post" action="/painel/maquinas/{{.ID}}/diagnostico"><button type="submit">{{if .V.Has}}Diagnosticar de novo{{else}}Fazer o diagnóstico{{end}}</button></form>{{end}}</div>
{{if .V.CanAsk}}<p class="muted">Vai formatar ou trocar este computador? <a href="/painel/maquinas/{{.ID}}/formatar">Veja antes o que só existe nele</a>. Para pôr outro no lugar, <a href="/painel/provisionamento/nova?substitui={{.ID}}">prepare a troca</a>.</p>{{end}}
{{if .V.Refusal}}<p class="muted">{{.V.Refusal}}</p>{{end}}
{{if .V.Waiting}}<p class="aviso ok" role="status">{{.V.Waiting}}; ligada e em tempo real, em menos de um minuto.</p>{{end}}
{{if and (not .V.Has) (not .V.Refusal)}}<p class="muted">O agente lê, sem mudar nada, o que costuma explicar um chamado: rede e DNS, relógio, domínio, serviços, impressão, erros recentes, quedas, o que pesa agora e a saúde do disco. O patchd diz o que está errado e o que fazer.</p>{{end}}
</div>
{{if .V.Problems}}<div class="card"><div class="card-cab"><h2>O que está errado</h2></div><ul class="achados">{{range .V.Problems}}{{$fix := .Fix}}<li class="{{.Level}}"><span class="ach-area">{{.Area}}</span><b>{{.Title}}</b>{{if .New}}<span class="ach-novo" title="não aparecia no diagnóstico anterior">novo</span>{{end}}{{if .Detail}}<br>{{.Detail}}{{end}}{{template "que-erro" .Coded}}{{if .Do}}<span class="faz">{{.Do}}</span>{{end}}{{with index $.V.Fixes.Labels .Fix}}<form class="corrigir" method="post" action="/painel/maquinas/{{$.ID}}/corrigir"><input type="hidden" name="correcao" value="{{$fix}}"><button class="sec" type="submit">{{.}}</button></form>{{end}}</li>{{end}}</ul></div>{{end}}
{{template "correcoes-rapidas" .}}
{{if .V.Message}}<div class="card" id="recado"><div class="card-cab"><h2>Recado na tela</h2><span class="muted">aparece agora para quem está no computador, com o seu usuário; não tem resposta</span></div><form class="formulario" method="post" action="/painel/maquinas/{{.ID}}/recado"><div class="campo"><label for="rec-texto">Texto</label><textarea id="rec-texto" name="texto" rows="2" minlength="3" maxlength="500" required placeholder="Ex.: Já arrumei a impressora, pode tentar de novo."></textarea></div><p class="acoes"><button type="submit">Mostrar na tela</button></p></form></div>{{end}}
{{if .V.Good}}<div class="card"><div class="card-cab"><h2>O que está em ordem</h2></div><ul class="achados bons">{{range .V.Good}}<li class="{{.Level}}"><span class="ach-area">{{.Area}}</span><b>{{.Title}}</b>{{if .Detail}}<br><span class="muted">{{.Detail}}</span>{{end}}{{if .Do}}<br><small class="muted">{{.Do}}</small>{{end}}</li>{{end}}</ul></div>{{end}}
{{range .V.Tables}}<div class="card"><div class="card-cab"><h2>{{.Title}}</h2>{{if .Note}}<span class="muted">{{.Note}}</span>{{end}}</div><div class="tabela"><table><thead><tr>{{range .Head}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table></div></div>{{end}}
{{if .V.Errors}}<div class="card"><div class="card-cab"><h2>O que o agente não conseguiu ler</h2></div><ul class="motivos">{{range .V.Errors}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if gt (len .V.History) 1}}<div class="card"><div class="card-cab"><h2>Diagnósticos anteriores</h2><span class="muted">os últimos ficam guardados para comparar</span></div><div class="tabela"><table><thead><tr><th>Quando</th><th>Pedido por</th><th>Resultado</th></tr></thead><tbody>
{{range .V.History}}<tr><td class="nowrap">{{if .Current}}<b>{{.When}}</b>{{else}}<a href="{{.Href}}">{{.When}}</a>{{end}}</td><td>{{.By}}</td><td><span class="nivel-{{.Level}}">{{.Summary}}</span></td></tr>{{end}}</tbody></table></div></div>{{end}}
{{end}}`))
}

// DiagTab junta o que o modelo da aba usa.
type diagTab struct {
	ID string
	V  *diagView
}

// tgDiagnoseCommand: /diagnostico NOME: com uma máquina só, pede na hora; com várias, a lista.
func (a *api) tgDiagnoseCommand(ctx context.Context, c *telegram.Client, l store.TelegramLink, chat int64, q string) {
	a.tgPickMachine(ctx, c, chat, "/diagnostico", q, tgDiagnose, func(e equip) { a.tgDiagnoseRequest(ctx, c, l, chat, e.ID) })
}

// askedBy escreve quem pediu o diagnóstico: uma pessoa, ou o pedido de ajuda que o trouxe junto.
func askedBy(by string) string {
	if strings.HasPrefix(by, "pedido de ajuda") {
		return "pelo " + by
	}
	return "pedido por " + by
}
