package api

import (
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
)

// maxStageCalls: quantos sinais um endereço dá em 15 minutos. Uma sala inteira formatada atrás do mesmo NAT cabe.
const maxStageCalls = 600

// provisionStage: o sinal do pen drive de uma ficha (etapa, serie), com o token dela. A resposta diz se a formatação ainda está autorizada: antes de tocar no
// disco, o pen drive pergunta, e para se ouvir que não. Sem resposta ele segue: a rede de uma sala nova pode não estar pronta, e quem autorizou já autorizou.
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
	id, may, known, err := a.store.StageProvisionOrder(r.Context(), identity.Hash(tok), stage, detail, a.now())
	if err != nil {
		a.internalError(w, r, "guardar a etapa da instalação", err)
		return
	}
	if !known {
		unauthorized(w, "token ausente ou inválido")
		return
	}
	a.provisionStale()
	a.logger.Info("provisionamento: sinal do pen drive", "ficha", id, "etapa", stage, "autorizada", may, "remote", remoteIP(r), "request_id", RequestID(r.Context()))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, map[bool]string{true: provision.StageMay, false: provision.StageMayNot}[may]+"\n")
}
