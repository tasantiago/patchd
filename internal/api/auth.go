package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
)

// unauthorized responde 401 com o desafio Bearer. A mensagem nunca diz por que o segredo
// foi recusado (desconhecido, vencido, esgotado): isso ajudaria quem tenta adivinhar.
// O motivo vai só para o log do servidor.
func unauthorized(w http.ResponseWriter, message string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="patchd"`)
	writeError(w, http.StatusUnauthorized, "unauthorized", message)
}

// credentialProblem diz, para o log, o que há de errado no cabeçalho de um envio.
// O caso "token de enrollment no lugar da credencial" é um erro de instalação comum.
func credentialProblem(header string) string {
	cred, ok := identity.BearerToken(header)
	switch {
	case !ok:
		return "cabeçalho Authorization ausente ou fora do formato Bearer"
	case strings.HasPrefix(cred, identity.EnrollmentPrefix):
		return "token de enrollment usado no lugar da credencial da máquina"
	case !strings.HasPrefix(cred, identity.CredentialPrefix):
		return "segredo de tipo desconhecido"
	default:
		return ""
	}
}

// machineAuth exige a credencial da máquina e passa ao handler o ID da dona dela.
func (a *api) machineAuth(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return a.machineAuthWith(next, false, gateFull)
}

// machineAuthDownload: a autenticação das rotas que entregam arquivos. A vaga na fila dos
// agentes (agentgate.go) cobre só a conferência da credencial: a transferência leva minutos e
// não usa o banco.
func (a *api) machineAuthDownload(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return a.machineAuthWith(next, false, gateAuth)
}

// machineAuthCached: a mesma autenticação, com a credencial guardada por credTTL
// (credcache.go). Só para o canal em tempo real: o pedido mais frequente do agente, que não
// traz nem leva dados (só "venha agora"). Os outros conferem a credencial no banco sempre, e
// uma máquina aposentada perde o resto na hora.
func (a *api) machineAuthCached(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return a.machineAuthWith(next, true, gateNone)
}

func (a *api) machineAuthWith(next func(http.ResponseWriter, *http.Request, string), cached bool, mode gateMode) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if problem := credentialProblem(header); problem != "" {
			a.logger.Warn("envio recusado", "reason", problem, "request_id", RequestID(r.Context()), "remote", r.RemoteAddr)
			unauthorized(w, "credencial da máquina ausente ou inválida")
			return
		}
		cred, _ := identity.BearerToken(header)
		hash := identity.Hash(cred)
		// A fila dos agentes: a vaga é pega depois de conferir o formato da credencial (um
		// pedido sem credencial não ocupa fila) e antes da primeira ida ao banco.
		release := func() {}
		if mode != gateNone {
			var ok bool
			if release, ok = a.gate.acquire(r.Context()); !ok {
				busy(w)
				return
			}
		}
		released := false
		done := func() {
			if !released {
				released = true
				release()
			}
		}
		defer done()
		var id string
		found := false
		if cached {
			id, found = a.creds.get(hash, a.now())
		}
		if !found {
			var err error
			id, found, err = a.store.MachineByCredential(r.Context(), hash)
			if err != nil {
				a.internalError(w, r, "autenticar máquina", err)
				return
			}
			if found && cached {
				a.creds.put(hash, id, a.now())
			}
		}
		if !found {
			a.logger.Warn("envio recusado", "reason", "credencial desconhecida (revogada, de máquina aposentada ou de outro servidor)",
				"request_id", RequestID(r.Context()), "remote", r.RemoteAddr)
			if a.siemConfig().On() && a.siemSeen.once("credencial\x00"+limitAddr(remoteIP(r)), time.Hour, a.now()) {
				a.security(r.Context(), store.SecurityEvent{Action: siem.BadCredential, Remote: remoteIP(r), Detail: "revogada, de máquina aposentada ou de outro servidor" + whichWay(r)})
			}
			unauthorized(w, "credencial da máquina ausente ou inválida")
			return
		}
		if !a.checkAgentLimit(w, r, id) {
			return
		}
		if mode == gateAuth {
			done() // o download não segura a vaga
		}
		next(w, r, id)
	})
}

const (
	// maxEnrollBytes: o pedido de registro tem umas centenas de bytes, e chega antes de qualquer prova de quem o manda.
	maxEnrollBytes = 64 << 10
	// enrollSlots: quantos pedidos de registro são atendidos ao mesmo tempo.
	enrollSlots = 32
	enrollWait  = 10 * time.Second
	// Quantos computadores entram em 15 minutos do mesmo endereço, e pelo relé, onde todos têm o mesmo. Um andar inteiro ligando junto cabe, porque
	// cada um tem o seu endereço; quem copiou o instalador não registra milhares que não existem.
	enrollPerAddr  = 200
	enrollPerRelay = 200
)

// whichWay: o pedido que veio pelo relé, no detalhe de um evento.
func whichWay(r *http.Request) string {
	if viaRelay(r.Context()) {
		return ", pelo relé"
	}
	return ""
}

func enrollQuota(r *http.Request) quota {
	if viaRelay(r.Context()) {
		return quota{"entra\x00rele", enrollPerRelay}
	}
	return quota{"entra\x00" + limitAddr(remoteIP(r)), enrollPerAddr}
}

// enroll registra uma máquina: confere o token de enrollment, exige uma evidência forte,
// emite o ID e a credencial, e registra os alertas de identidade.
func (a *api) enroll(w http.ResponseWriter, r *http.Request) {
	tok, ok := identity.BearerToken(r.Header.Get("Authorization"))
	if !ok || !strings.HasPrefix(tok, identity.EnrollmentPrefix) {
		a.logger.Warn("enrollment sem token válido", "request_id", RequestID(r.Context()), "remote", r.RemoteAddr)
		unauthorized(w, "token de enrollment ausente ou inválido")
		return
	}
	var req protocol.EnrollRequest
	if !decodeJSONUpTo(w, r, &req, maxEnrollBytes, maxEnrollBytes) {
		return
	}
	// O registro escreve no banco uma vez de cada (a trava do store), e quem pede ainda não provou quem é: os outros agentes não esperam por ele.
	patience := time.NewTimer(enrollWait)
	defer patience.Stop()
	select {
	case a.enrolling <- struct{}{}:
		defer func() { <-a.enrolling }()
	case <-patience.C:
		busy(w)
		return
	case <-r.Context().Done():
		return
	}
	places := enrollQuota(r)
	if a.limiter.take(a.now(), places) == 0 {
		a.logger.Warn("registros demais", "pelo_rele", viaRelay(r.Context()), "remote", r.RemoteAddr, "request_id", RequestID(r.Context()))
		if a.limiter.take(a.now(), quota{"entrademais\x00" + places.key, 1}) == 1 { // uma vez por ataque: vira aviso de segurança (internal/alerts)
			from := remoteIP(r)
			if viaRelay(r.Context()) {
				from = "relé"
			}
			a.auditAs(r, "", "", "registro.ataque", from, fmt.Sprintf("%d computadores registrados em 15 minutos; os próximos esperam", places.limit))
		}
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "registros demais daqui; tente de novo em alguns minutos")
		return
	}
	entered := false
	defer func() {
		if !entered { // quem espera um token renovado tenta de 5 em 5 minutos: a recusa não gasta o lugar de quem entra
			a.limiter.giveBack(places)
		}
	}()
	if req.Evidence.OSFamily == "" {
		writeError(w, http.StatusUnprocessableEntity, "missing_os", "o pedido não identifica o sistema operacional")
		return
	}
	keys, discarded := identity.Normalize(req.Evidence)
	if len(discarded) > 0 {
		a.logger.Warn("evidências descartadas no registro", "discarded", discarded,
			"hostname", req.Evidence.Hostname, "request_id", RequestID(r.Context()))
	}
	if !keys.Strong() {
		writeError(w, http.StatusUnprocessableEntity, "insufficient_evidence",
			"o pedido não traz identidade da instalação nem UUID de hardware válidos")
		return
	}

	cred, credHash := identity.NewSecret(identity.CredentialPrefix)
	m := identity.NewMachine{
		ID:             identity.NewMachineID(),
		CredentialHash: credHash,
		AgentVersion:   req.AgentVersion,
		Evidence:       req.Evidence,
		Keys:           keys,
	}
	var links []protocol.IdentityLink
	var err error
	if binder, ok := a.store.(interface {
		EnrollWithApple(context.Context, []byte, *identity.NewMachine) ([]protocol.IdentityLink, error)
	}); ok && a.apple != nil {
		links, err = binder.EnrollWithApple(r.Context(), identity.Hash(tok), &m)
	} else {
		links, err = a.store.Enroll(r.Context(), identity.Hash(tok), m)
	}
	if errors.Is(err, identity.ErrEnrollmentRejected) {
		// O motivo (desconhecido, vencido, esgotado, revogado) fica no log e no painel; nunca o token.
		a.logger.Warn("enrollment recusado", "reason", err.Error(), "hostname", req.Evidence.Hostname, "pelo_rele", viaRelay(r.Context()), "request_id", RequestID(r.Context()), "remote", r.RemoteAddr)
		a.noteRefused(r, m, err)
		unauthorized(w, "token de enrollment ausente ou inválido")
		return
	}
	if err != nil {
		a.internalError(w, r, "registrar máquina", err)
		return
	}

	entered = true
	a.noteArrival(r.Context(), m.ID, keys.Serial, req.Evidence.Hostname)
	a.logger.Info("máquina registrada",
		"machine_id", m.ID, "hostname", req.Evidence.Hostname, "os_family", req.Evidence.OSFamily,
		"agent_version", req.AgentVersion, "pelo_rele", viaRelay(r.Context()), "request_id", RequestID(r.Context()))
	a.security(r.Context(), store.SecurityEvent{Action: siem.MachineEnrolled, MachineID: m.ID, Target: req.Evidence.Hostname, Remote: remoteIP(r),
		Detail: req.Evidence.OSFamily + ", agente " + req.AgentVersion + whichWay(r)})
	for _, l := range links {
		a.security(r.Context(), store.SecurityEvent{Action: siem.SameIdentity, MachineID: m.ID, Target: req.Evidence.Hostname, Remote: remoteIP(r),
			Detail: string(l.Relation) + ": a mesma identidade do computador " + l.RelatedMachineID})
	}
	// Os alertas vão para o log e para /api/v1/identity-links; nunca para a resposta, que
	// não pode revelar a quem pede o ID de outras máquinas.
	for _, l := range links {
		a.logger.Warn("alerta de identidade", "machine_id", l.MachineID, "related_machine_id", l.RelatedMachineID,
			"relation", l.Relation, "request_id", RequestID(r.Context()))
	}
	// A credencial só aparece nesta resposta: nenhum cache pode guardá-la.
	w.Header().Set("Cache-Control", "no-store")
	a.creds.reset() // um novo registro pode ter trocado a credencial de uma máquina já conhecida
	writeJSON(w, http.StatusCreated, protocol.EnrollResponse{MachineID: m.ID, Credential: cred, ServerTime: a.now()})
}
