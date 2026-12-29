package api

import (
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
)

// maxStageCalls: quantos sinais um endereço dá em 15 minutos. Uma sala inteira formatada atrás do mesmo NAT cabe.
const maxStageCalls = 600

// bootID: o que o Linux dá a cada partida (/proc/sys/kernel/random/boot_id).
var bootID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// secretWords: o que pode parecer senha, resumo de senha ou token no que o instalador escreveu. O pen drive já tira; aqui é a segunda peneira.
var secretWords = regexp.MustCompile(`(?i)patchd_\w+|\$[0-9a-z]{1,2}\$\S+|\b(password|passwd|senha|token|secret)\b\s*[=:]?\s*\S*`)

// installerWords limpa o que o instalador escreveu ao falhar.
func installerWords(s string) string {
	return strings.Trim(provision.Line(secretWords.ReplaceAllString(s, "…")), " ;·")
}

// provisionStage: o sinal do pen drive de uma ficha (etapa, serie; do que apaga sem perguntar, também apaga=sim, a partida e o disco), com o token dela. A resposta diz se a
// formatação ainda está autorizada: antes de tocar no disco, o pen drive pergunta, e para se ouvir que não. Sem resposta, o que apaga sem perguntar espera; o
// outro segue, porque quem escolhe o disco está na frente dele.
func (a *api) provisionStage(w http.ResponseWriter, r *http.Request) {
	tok, ok := identity.BearerToken(r.Header.Get("Authorization"))
	if !ok || !strings.HasPrefix(tok, identity.EnrollmentPrefix) {
		unauthorized(w, "token ausente ou inválido")
		return
	}
	if a.limiter.take(a.now(), quota{"etapa\x00" + limitAddr(remoteIP(r)), maxStageCalls}) == 0 {
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "sinais demais daqui")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	stage := r.PostFormValue("etapa")
	if !slices.Contains(provision.Stages, stage) {
		writeError(w, http.StatusUnprocessableEntity, "unknown_stage", "etapa desconhecida")
		return
	}
	detail := ""
	if s := texto.Clip(provision.Line(r.PostFormValue("serie")), 80); s != "" && stage != provision.StageCopied {
		detail = "série " + s
	}
	if stage == provision.StageFailed || stage == provision.StageHalted {
		detail = strings.TrimPrefix(texto.Clip(installerWords(r.PostFormValue("motivo")), 400)+" · "+detail, " · ")
	}
	sig := provision.Signal{Stage: stage, Detail: detail, Wipe: r.PostFormValue("apaga") == "sim"}
	if s := r.PostFormValue("partida"); bootID.MatchString(s) {
		sig.Boot = s
	}
	if sig.Wipe {
		line := func(k string) string { return texto.Clip(provision.Line(r.PostFormValue(k)), 100) }
		sig.Disk = provision.Disk{ID: line("disco"), Model: line("modelo"), Empty: r.PostFormValue("vazio") == "sim"}
		sig.Disk.Bytes, _ = strconv.ParseUint(r.PostFormValue("tamanho"), 10, 63)
		if s := sig.Disk.String(); s != "" {
			sig.Detail = strings.TrimPrefix(sig.Detail+" · disco "+s, " · ")
		}
	}
	id, answer, known, err := a.store.StageProvisionOrder(r.Context(), identity.Hash(tok), sig, a.now())
	if err != nil {
		a.internalError(w, r, "guardar a etapa da instalação", err)
		return
	}
	if !known {
		unauthorized(w, "token ausente ou inválido")
		return
	}
	a.provisionStale()
	a.logger.Info("provisionamento: sinal do pen drive", "ficha", id, "etapa", stage, "resposta", answer, "remote", remoteIP(r), "request_id", RequestID(r.Context()))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, answer+"\n")
}

// provisionReleaseAction: POST /painel/provisionamento/{id}/liberar (confirma): o pen drive que já apagou este computador pode apagar mais uma vez, ou apagar
// o disco que não era o esperado. É a mesma
// confirmação de baixar o pen drive, sem precisar fazer outro.
func (a *api) provisionReleaseAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	refuse := func(why string) {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
	}
	if !confirms(o, r.PostFormValue("confirma")) {
		_, label := confirmText(o)
		refuse("o " + label + " escrito não é o desta ficha")
		return
	}
	done, err := a.store.ReleaseProvisionWipe(r.Context(), o.ID, s.Username, a.now())
	a.provisionStale()
	if err != nil {
		a.internalError(w, r, "liberar o pen drive", err)
		return
	}
	if !done {
		refuse("não há o que liberar, ou a autorização venceu")
		return
	}
	detail := provisionAudit(o)
	if o.Stage == provision.StageDisk && o.DiskSeen != nil {
		detail += " · disco " + o.DiskSeen.String()
	}
	a.audit(r, s, "provisionamento.liberar", o.MachineID, texto.Clip(detail, 900))
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=liberada", http.StatusSeeOther)
}
