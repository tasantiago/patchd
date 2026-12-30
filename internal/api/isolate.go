package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// Isolar um computador da rede (docs/isolar.md): na suspeita de invasão, ele passa a falar só com
// este servidor e com o DNS. O pedido é um job assinado, com prazo; quem decide o que continua
// permitido é o agente, que se solta sozinho no fim do prazo ou se perder o servidor.

const (
	minIsolationReason = 5
	releaseTTL         = 24 * time.Hour
)

type isolationTerm struct {
	Hours int
	Label string
}

// isolationHours: os prazos oferecidos.
var isolationHours = []isolationTerm{{4, "4 horas"}, {24, "24 horas"}, {72, "3 dias"}}

const defaultIsolationHours = 24

// isolationNotice: o recado na tela de quem usa o computador. Não diz o motivo.
const isolationNotice = "A equipe de TI tirou este computador da rede por segurança. Internet, e-mail e pastas da rede não vão funcionar por enquanto. Não desligue o computador e não conecte pen drive. Ligue para o suporte."

// takeIsolation tira o isolamento do estado: ele tem a tabela dele.
func takeIsolation(st *protocol.MachineState) *protocol.Isolation {
	if st == nil {
		return nil
	}
	i := st.Isolation
	st.Isolation = nil
	return i
}

// noteIsolation guarda o que a máquina disse. É um extra do check-in: a falha vai para o log e ele
// segue; o próximo contato guarda. O agente que não isola não custa nada ao banco.
func (a *api) noteIsolation(r *http.Request, id string, caps []string, i *protocol.Isolation) {
	if !slices.Contains(caps, protocol.CapabilityIsolate) {
		return
	}
	var rep *store.IsolationReport
	if i != nil {
		now := a.now()
		rep = &store.IsolationReport{JobID: max(i.JobID, 0), Since: i.Since, Until: i.Until, Proven: i.Proven, Bait: i.Bait}
		// Relógio errado na máquina não vira prazo de anos no painel.
		if rep.Since.IsZero() || rep.Since.After(now) {
			rep.Since = now
		}
		if limit := now.Add(jobs.MaxIsolation + time.Hour); rep.Until.After(limit) {
			rep.Until = limit
		}
	}
	var open *store.Isolation
	if rep == nil && a.siemConfig().On() {
		open, _ = a.isolationOf(r.Context(), id)
	}
	if err := a.store.ReportIsolation(r.Context(), id, rep, a.now()); err != nil {
		a.logger.Error("isolamento da rede: guardar o que a máquina informou", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
		return
	}
	if open == nil {
		return
	}
	if l, err := a.store.Isolations(r.Context(), store.IsolationFilter{MachineID: id, Limit: 1}); err == nil && len(l) > 0 && l[0].ID == open.ID && l[0].EndedHow == store.IsolationLocal {
		a.security(r.Context(), store.SecurityEvent{Action: siem.Unisolated, MachineID: id, Remote: remoteIP(r), Detail: "isolado por " + cmp.Or(open.RequestedBy, "ele mesmo") + ": " + open.Reason})
	}
}

// isolationOf: o isolamento em curso da máquina (nil: nenhum).
func (a *api) isolationOf(ctx context.Context, id string) (*store.Isolation, error) {
	l, err := a.store.Isolations(ctx, store.IsolationFilter{MachineID: id, Open: true, Limit: 1})
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// isolationUntold: o isolamento foi pedido, e o recado não.
const isolationUntold = "O recado na tela não pôde ser enviado: avise quem está usando por outro meio."

// canIsolate: o agente da máquina isola.
func (a *api) canIsolate(ctx context.Context, id string) (bool, error) {
	if a.jobKey == nil {
		return false, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	return slices.Contains(caps, protocol.CapabilityIsolate), err
}

// requestIsolation pede o isolamento (ou o prorroga). told: o recado na tela também foi pedido. refusal: por que nada foi pedido.
func (a *api) requestIsolation(ctx context.Context, id string, hours int, reason, by string, notice bool) (rec jobs.Record, told bool, refusal string, err error) {
	ok, err := a.canIsolate(ctx, id)
	reason = protocol.CleanText(reason)
	switch {
	case err != nil:
		return rec, false, "", err
	case a.jobKey == nil:
		return rec, false, "o servidor está sem a chave de jobs", nil
	case !ok:
		return rec, false, "o agente deste computador não isola a rede: atualize o agente (no Linux, instale também o nftables)", nil
	case !slices.ContainsFunc(isolationHours, func(h isolationTerm) bool { return h.Hours == hours }):
		return rec, false, "prazo inválido", nil
	}
	if err := protocol.CheckSuggestionText(reason, minIsolationReason, store.MaxIsolationReason, true); err != nil {
		return rec, false, "o motivo: " + err.Error(), nil
	}
	now := a.now()
	until := now.Add(time.Duration(hours) * time.Hour).UTC().Truncate(time.Second)
	raw, err := json.Marshal(jobs.IsolateParams{Until: until})
	if err != nil {
		return rec, false, "", err
	}
	// O pedido vale até o fim do prazo: o computador desligado é isolado assim que ligar.
	rec, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeIsolate, TTL: until.Sub(now), By: by, Params: raw}, now)
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, false, "a máquina foi aposentada ou não existe mais", nil
	}
	if err != nil {
		return rec, false, "", err
	}
	if _, _, err := a.store.SaveIsolation(ctx, store.Isolation{MachineID: id, Reason: reason, RequestedAt: now, RequestedBy: by, JobID: rec.ID, Until: until}); err != nil {
		// Sem o registro, a TI não veria o computador isolado: o pedido volta atrás.
		_, _ = a.store.CancelJob(context.WithoutCancel(ctx), rec.ID, "isolamento: o registro não gravou")
		return rec, false, "", err
	}
	if notice {
		if _, why, err := a.requestMessage(ctx, id, by, isolationNotice); err != nil || why != "" {
			a.logger.Warn("isolamento da rede: o recado na tela não foi pedido", "machine_id", id, "motivo", why, "error", err)
		} else {
			told = true
		}
	}
	return rec, told, "", nil
}

// requestRelease pede a volta à rede. canceled: a máquina ainda não tinha recebido o pedido de
// isolar, que foi cancelado.
func (a *api) requestRelease(ctx context.Context, id, by string) (rec jobs.Record, canceled bool, refusal string, err error) {
	cur, err := a.isolationOf(ctx, id)
	switch {
	case err != nil:
		return rec, false, "", err
	case cur == nil:
		return rec, false, "este computador não está isolado", nil
	case a.jobKey == nil:
		return rec, false, "o servidor está sem a chave de jobs", nil
	}
	if cur.SeenAt == nil && cur.JobID > 0 {
		ok, err := a.store.CancelJob(ctx, cur.JobID, by)
		if err != nil {
			return rec, false, "", err
		}
		if ok {
			_, err = a.store.EndIsolation(ctx, id, cur.JobID, store.IsolationCanceled, "cancelado por "+by, false, a.now())
			return rec, err == nil, "", err
		}
	}
	open, err := a.openRelease(ctx, id)
	if err != nil {
		return rec, false, "", err
	}
	if open > 0 {
		return rec, false, fmt.Sprintf("a volta à rede já foi pedida (job %d): espere o computador responder", open), nil
	}
	raw, err := json.Marshal(jobs.IsolateParams{Release: true})
	if err != nil {
		return rec, false, "", err
	}
	rec, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeIsolate, TTL: releaseTTL, By: by, Params: raw}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, false, "a máquina foi aposentada: ela volta à rede sozinha no fim do prazo", nil
	}
	if err != nil {
		return rec, false, "", err
	}
	_, err = a.store.ReleaseIsolation(ctx, id, by, a.now())
	return rec, false, "", err
}

// isolateParamsOf: o que o job pede, do que foi assinado.
func isolateParamsOf(payload string) (p jobs.IsolateParams, ok bool) {
	var j jobs.Job
	if json.Unmarshal([]byte(payload), &j) != nil {
		return p, false
	}
	p, err := jobs.ParseIsolateParams(j.Params)
	return p, err == nil
}

// openRelease: o job de volta à rede ainda sem resposta.
func (a *api) openRelease(ctx context.Context, id string) (int64, error) {
	list, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		return 0, err
	}
	for _, j := range list {
		if j.Type != jobs.TypeIsolate || jobs.Final(j.State) || !j.NotAfter.After(a.now()) {
			continue
		}
		full, ok, err := a.store.JobForMachine(ctx, id, j.ID) // a lista não traz os parâmetros
		if err != nil {
			return 0, err
		}
		if p, valid := isolateParamsOf(full.Payload); ok && valid && p.Release {
			return j.ID, nil
		}
	}
	return 0, nil
}

// isolationJobFinished: a máquina recusou ou não conseguiu isolar. A recusa não encerra o isolamento
// que já valia (a prorrogação recusada); a falha, sim: o agente desfez tudo.
func (a *api) isolationJobFinished(ctx context.Context, job store.JobRow, state, detail string) {
	p, ok := isolateParamsOf(job.Payload)
	if !ok || p.Release || state == jobs.StateDone {
		return
	}
	detail = strings.TrimPrefix(strings.TrimPrefix(detail, "recusado pelo agente: "), "o agente informou falha: ")
	if _, err := a.store.EndIsolation(ctx, job.MachineID, job.ID, store.IsolationFailed, texto.Clip(detail, 500), state == jobs.StateRejected, a.now()); err != nil {
		a.logger.Error("isolamento da rede: guardar a falha", "job_id", job.ID, "error", err)
	}
}

func isolationAudit(job int64, hours int, reason string) string {
	return fmt.Sprintf("job %d · %d h · %s", job, hours, texto.Clip(strings.Join(strings.Fields(reason), " "), 300))
}

const isolationAnchor = "?aba=seguranca"

// isolateAction: POST /painel/maquinas/{id}/isolar (horas, motivo, avisar).
func (a *api) isolateAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	hours, _ := strconv.Atoi(r.PostFormValue("horas"))
	reason := r.PostFormValue("motivo")
	notice := r.PostFormValue("avisar") != ""
	rec, told, refusal, err := a.requestIsolation(r.Context(), id, hours, reason, s.Username, notice)
	if err != nil {
		a.internalError(w, r, "isolar o computador da rede", err)
		return
	}
	back := machinePath(id) + isolationAnchor
	if refusal != "" {
		http.Redirect(w, r, back+"&"+url.Values{"isolar-erro": {refusal}}.Encode()+"#isolar", http.StatusSeeOther)
		return
	}
	a.logger.Warn("isolamento da rede pedido pelo painel", "job_id", rec.ID, "machine_id", id, "horas", hours, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "maquina.isolar", id, isolationAudit(rec.ID, hours, reason))
	if notice && !told {
		back += "&isolar-recado=nao"
	}
	http.Redirect(w, r, back+"#isolar", http.StatusSeeOther)
}

// releaseAction: POST /painel/maquinas/{id}/isolar/voltar.
func (a *api) releaseAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	rec, canceled, refusal, err := a.requestRelease(r.Context(), id, s.Username)
	if err != nil {
		a.internalError(w, r, "devolver o computador à rede", err)
		return
	}
	back := machinePath(id) + isolationAnchor
	if refusal != "" {
		http.Redirect(w, r, back+"&"+url.Values{"isolar-erro": {refusal}}.Encode()+"#isolar", http.StatusSeeOther)
		return
	}
	a.logger.Warn("volta à rede pedida pelo painel", "job_id", rec.ID, "cancelado", canceled, "machine_id", id, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "maquina.voltar_rede", id, releaseAudit(rec.ID, canceled))
	http.Redirect(w, r, back+"#isolar", http.StatusSeeOther)
}

func releaseAudit(job int64, canceled bool) string {
	if canceled {
		return "cancelado antes de o computador receber"
	}
	return fmt.Sprintf("job %d", job)
}

// isolationView: o quadro da aba Segurança.
type isolationView struct {
	ID      string
	Admin   bool
	Can     bool        // o agente isola
	Lack    *linuxPiece // o que falta para isolar, no Linux
	Current string
	Class   string // ok, atencao ou erro, a cor da faixa
	Reason  string
	Release bool // cabe pedir a volta
	Error   string
	Untold  string // o recado na tela não foi pedido
	Hours   []isolationTerm
	Default int
	MinR    int
	MaxR    int
	Past    []isolationPast
}

type isolationPast struct{ When, By, Reason, End string }

// isolationText: a situação em uma frase.
func (a *api) isolationText(i store.Isolation) (text, class string) {
	by := i.RequestedBy
	if by != "" {
		by = ", por " + by
	}
	switch {
	case i.SeenAt == nil:
		return fmt.Sprintf("Isolamento da rede pedido %s%s. Esperando o computador responder; se estiver desligado, isola assim que ligar (até %s).",
			ago(a.now().Sub(i.RequestedAt)), by, a.stamp(i.Until)), "atencao"
	case i.ReleaseAt != nil:
		return fmt.Sprintf("Volta à rede pedida %s por %s. Esperando o computador responder.", ago(a.now().Sub(*i.ReleaseAt)), i.ReleaseBy), "atencao"
	}
	text = fmt.Sprintf("Isolado da rede desde %s%s, até %s. Ele só fala com este servidor e com o DNS.", a.stamp(*i.SeenAt), by, a.stamp(i.Until))
	if !i.Proven {
		text += " O bloqueio não foi confirmado: confira no próprio computador."
	}
	return text, "erro"
}

func (a *api) isolationView(ctx context.Context, id string, admin bool) (v isolationView, waiting bool, err error) {
	v = isolationView{ID: id, Admin: admin, Hours: isolationHours, Default: defaultIsolationHours, MinR: minIsolationReason, MaxR: store.MaxIsolationReason}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return v, false, err
	}
	v.Can = a.jobKey != nil && slices.Contains(caps, protocol.CapabilityIsolate)
	if v.Lack, err = a.linuxLack(ctx, id, caps, protocol.CapabilityIsolate); err != nil {
		return v, false, err
	}
	l, err := a.store.Isolations(ctx, store.IsolationFilter{MachineID: id, Limit: 6})
	if err != nil {
		return v, false, err
	}
	for _, i := range l {
		if i.EndedAt != nil {
			v.Past = append(v.Past, isolationPast{When: a.stamp(i.RequestedAt), By: dash(i.RequestedBy), Reason: dash(i.Reason),
				End: a.stamp(*i.EndedAt) + ": " + alerts.IsolationEndText(i)})
			continue
		}
		v.Current, v.Class = a.isolationText(i)
		v.Reason, v.Release = i.Reason, true
		since := i.RequestedAt
		if i.ReleaseAt != nil {
			since = *i.ReleaseAt
		}
		waiting = v.Class == "atencao" && a.now().Sub(since) < diagnosisRefreshFor
	}
	return v, waiting, nil
}

// isolationBanner: a faixa no topo da página da máquina. "": não está isolada.
func (a *api) isolationBanner(ctx context.Context, id string) (string, error) {
	i, err := a.isolationOf(ctx, id)
	if err != nil || i == nil {
		return "", err
	}
	text, _ := a.isolationText(*i)
	return text, nil
}

// isolatedRow: uma linha da página Segurança dos dispositivos.
type isolatedRow struct{ ID, Name, Text, Class, Reason string }

func (a *api) isolatedNow(ctx context.Context, names map[string]string) ([]isolatedRow, error) {
	l, err := a.store.Isolations(ctx, store.IsolationFilter{Open: true})
	if err != nil {
		return nil, err
	}
	var out []isolatedRow
	for _, i := range l {
		text, class := a.isolationText(i)
		out = append(out, isolatedRow{ID: i.MachineID, Name: cmp.Or(names[i.MachineID], short(i.MachineID)), Text: text, Class: class, Reason: i.Reason})
	}
	return out, nil
}

func init() {
	template.Must(pages.New("isolar").Parse(`{{define "isolar"}}{{if or .Current .Can .Past .Error (and .Admin .Lack)}}<div class="card" id="isolar"><div class="card-cab"><h2>Isolar da rede</h2><span class="muted">para a suspeita de invasão: ele para de se espalhar, e a TI continua no controle</span></div>
{{if .Error}}<p class="aviso erro" role="alert">Nada foi pedido: {{.Error}}.</p>{{end}}
{{if .Untold}}<p class="aviso atencao" role="status">{{.Untold}}</p>{{end}}
{{if .Current}}<p class="aviso {{.Class}}" role="status">🚧 {{.Current}}</p>{{if .Reason}}<p class="muted">Motivo: {{.Reason}}</p>{{end}}{{end}}
{{if .Admin}}{{template "peca-linux" .Lack}}{{if .Release}}<form class="acao" method="post" action="/painel/maquinas/{{.ID}}/isolar/voltar"><button type="submit">Devolver à rede</button></form>{{end}}
{{if .Can}}{{if .Release}}<details><summary>Mudar o prazo</summary>{{else}}<p class="muted">Corta internet, pastas da rede, e-mail e acesso remoto, de dentro para fora e de fora para dentro. Continuam o patchd (terminal, diagnóstico, perguntas) e o DNS. Volta sozinho no fim do prazo. Se, ao isolar, ele deixar de alcançar este servidor, tudo se desfaz na hora.</p>{{end}}
<form class="formulario" method="post" action="/painel/maquinas/{{.ID}}/isolar"><div class="campo"><label for="iso-motivo">Motivo</label><textarea id="iso-motivo" name="motivo" rows="2" minlength="{{.MinR}}" maxlength="{{.MaxR}}" required placeholder="Ex.: abriu o anexo do golpe; arquivos mudando de nome."></textarea></div>
<div class="campo"><label for="iso-horas">Por quanto tempo</label><select id="iso-horas" name="horas">{{range .Hours}}<option value="{{.Hours}}"{{if eq .Hours $.Default}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<label class="opcao"><input type="checkbox" name="avisar" value="1"{{if not .Release}} checked{{end}}><span><b>Avisar na tela de quem está usando</b><small>desmarque se quem usa for parte da suspeita</small></span></label>
<p class="acoes"><button class="perigo" type="submit">{{if .Release}}Isolar com o novo prazo{{else}}Isolar da rede{{end}}</button></p></form>{{if .Release}}</details>{{end}}{{end}}{{end}}
{{if .Past}}<details><summary>Isolamentos anteriores</summary><div class="tabela"><table><thead><tr><th>Pedido</th><th>Por</th><th>Motivo</th><th>Fim</th></tr></thead><tbody>{{range .Past}}<tr><td class="nowrap">{{.When}}</td><td>{{.By}}</td><td class="col-texto">{{.Reason}}</td><td class="col-texto">{{.End}}</td></tr>{{end}}</tbody></table></div></details>{{end}}</div>{{end}}{{end}}`))

	template.Must(pages.New("isolados").Parse(`{{define "isolados"}}{{if .}}<div class="card" id="isolados"><div class="card-cab"><h2>Isolados da rede <span class="muted">({{len .}})</span></h2></div><ul class="motivos">{{range .}}<li>🚧 <a href="/painel/maquinas/{{.ID}}?aba=seguranca#isolar"><b>{{.Name}}</b></a>: {{.Text}}{{if .Reason}} <span class="muted">{{.Reason}}</span>{{end}}</li>{{end}}</ul></div>{{end}}{{end}}`))
}

// --- No robô do Telegram ---------------------------------------------------------------

const (
	tgIsolate = "isolar"      // A a máquina; com o motivo e o código; 24 horas
	tgRelease = "voltar-rede" // A a máquina; com o código
)

// tgIsolationLine: a linha do /maquina.
func (a *api) tgIsolationLine(ctx context.Context, id string) (telegram.HTML, error) {
	text, err := a.isolationBanner(ctx, id)
	if err != nil || text == "" {
		return "", err
	}
	return telegram.Fmt("🚧 <b>%s</b>", text), nil
}

// tgIsolationButton: isolar, ou devolver à rede.
func (a *api) tgIsolationButton(ctx context.Context, e equip, caps []string) []telegram.Button {
	if i, err := a.isolationOf(ctx, e.ID); err != nil {
		return nil
	} else if i != nil {
		return a.tgActionButton(e, "a:", tgRelease, "✅ Devolver à rede", "Devolver à rede")
	}
	if !slices.Contains(caps, protocol.CapabilityIsolate) {
		return nil
	}
	return a.tgActionButton(e, "a:", tgIsolate, "🚧 Isolar da rede", "Isolar da rede, por 24 horas,")
}

// tgIsolationExecute: isolar ou devolver, já com o motivo e o código.
func (a *api) tgIsolationExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	if act.Kind == tgRelease {
		rec, canceled, refusal, err := a.requestRelease(ctx, act.A, l.Username)
		switch {
		case err != nil:
			a.logger.Error("Telegram: devolver à rede", "error", err, "machine_id", act.A)
			return "Erro ao gravar; confira no painel se a volta foi pedida."
		case refusal != "":
			return "Nada foi pedido: " + refusal + "."
		}
		a.auditTelegram(ctx, l.Username, l.Source, "maquina.voltar_rede", act.A, releaseAudit(rec.ID, canceled)+" · "+tgViaTelegram)
		if canceled {
			return "Isolamento cancelado por " + l.Username + ": o computador ainda não tinha recebido o pedido."
		}
		return fmt.Sprintf("Volta à rede pedida por %s: job %d. %s", l.Username, rec.ID, a.tgWatchJob(ctx, l, act.A, rec.ID, "Aviso aqui quando ele responder."))
	}
	rec, told, refusal, err := a.requestIsolation(ctx, act.A, defaultIsolationHours, act.Note, l.Username, true)
	switch {
	case err != nil:
		a.logger.Error("Telegram: isolar da rede", "error", err, "machine_id", act.A)
		return "Erro ao gravar; nada foi pedido. Tente no painel."
	case refusal != "":
		return "Nada foi pedido: " + refusal + "."
	}
	a.logger.Warn("isolamento da rede pedido pelo Telegram", "job_id", rec.ID, "machine_id", act.A, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "maquina.isolar", act.A, isolationAudit(rec.ID, defaultIsolationHours, act.Note)+" · "+tgViaTelegram)
	screen := "Quem está usando recebe um recado na tela."
	if !told {
		screen = isolationUntold
	}
	return fmt.Sprintf("Isolamento por 24 horas pedido por %s: job %d. %s %s", l.Username, rec.ID, screen,
		a.tgWatchJob(ctx, l, act.A, rec.ID, "Aviso aqui quando ele responder."))
}
