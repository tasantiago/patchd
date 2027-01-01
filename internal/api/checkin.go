package api

import (
	"net/http"
	"slices"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// checkin é o contato periódico da máquina (Aula 4.4): atualiza o último contato e diz se
// o servidor já tem o inventário com o hash que o agente acabou de coletar. Na maioria das
// horas, o inventário não muda, e o agente economiza o envio inteiro.
func (a *api) checkin(w http.ResponseWriter, r *http.Request, id string) {
	var req protocol.CheckinRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.InventoryHash != "" && !hashPattern.MatchString(req.InventoryHash) {
		writeError(w, http.StatusUnprocessableEntity, "invalid_hash", "inventory_hash fora do formato sha256:<64 hex>")
		return
	}
	// O contato, o canal, por onde a máquina falou (dentro da rede ou pelo relé, docs/rele.md),
	// as capacidades, o estado (rede e discos, Aula 12.1) e a resposta ao "ligar pela rede"
	// (Aula 22.2: o check-in depois do pacote é a resposta da máquina) vão numa ida ao banco.
	secure := takePosture(req.State)     // vai para a tabela dela, não para o estado
	isolated := takeIsolation(req.State) // idem
	baits := takeBaits(req.State)        // idem
	daily := takeExperience(req.State)   // idem
	drives := a.takeUSB(req.State)       // idem
	temps, told := takeTempAdmins(req.State)
	state := a.checkedState(r, id, req.State)
	known, err := a.store.CheckInAll(r.Context(), id, store.Checkin{
		AgentVersion: req.AgentVersion, InventoryHash: req.InventoryHash, TLS: r.TLS != nil, Relay: viaRelay(r.Context()),
		Capabilities: agentCaps(req.Capabilities), State: state, Addr: remoteIP(r), At: a.now()})
	if err != nil {
		a.internalError(w, r, "registrar check-in", err)
		return
	}
	a.checkClock(r, id, req.SentAt)
	a.noteMissing(r, id, state)
	a.notePeople(r, id, state)
	a.noteIsolation(r, id, req.Capabilities, isolated)
	a.noteBaits(r, id, baits)
	a.noteExperience(r, id, daily)
	a.noteUSB(r, id, drives)
	a.noteTempAdmins(r, id, req.Capabilities, temps, told)
	a.noteSupport(r, id, state)
	a.noteUp(id, state)
	if secure != nil {
		a.savePosture(r.Context(), id, *secure)
	}
	// Tentar assim que fechar: o programa que adiou estes jobs fechou.
	if n := len(req.Unblocked); n > 0 && n <= protocol.MaxUnblocked {
		if k, err := a.store.MarkJobsUnblocked(r.Context(), id, req.Unblocked, a.now()); err != nil {
			a.logger.Error("jobs liberados pelo agente", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
		} else if k > 0 {
			a.logger.Info("programa fechado: jobs adiados liberados", "machine_id", id, "jobs", k, "request_id", RequestID(r.Context()))
		}
	}
	policy := a.monitorPolicy()
	a.savePerf(r, id, req.Perf, policy)
	if req.Reason != "" {
		a.logger.Info("check-in antecipado", "machine_id", id, "motivo", texto.Clip(req.Reason, 40), "request_id", RequestID(r.Context()))
	}
	canal := "http"
	if r.TLS != nil {
		canal = "https"
	}
	a.count(checkinsOf, canal)
	if slices.Contains(req.Capabilities, protocol.CapabilityStandardization) {
		a.standardizeCheckin(r, id)
	}
	resp := protocol.CheckinResponse{InventoryKnown: known && req.InventoryHash != "", ServerTime: a.now(), Monitor: &policy,
		CheckinMinutes: a.checkinMinutes()}
	// A oferta vai quando a versão publicada é outra. Se ela serve, quem decide é o agente:
	// ele confere a assinatura e recusa qualquer versão que não seja mais nova que a sua.
	if v := a.offeredVersion(r); v != "" && v != req.AgentVersion {
		resp.AgentUpdate = &protocol.AgentUpdate{Version: v}
	}
	resp.OfflineCatalog = a.offlineCatalog(r)
	resp.RepoCache = a.repoAnnouncement()
	// A fonte reserva: com ela ligada, o agente que entende busca também na Microsoft quando
	// a fonte da política falha (o agente antigo ignora o campo).
	resp.WinUpdateMicrosoft = a.microsoftAllowed()
	resp.Channel = a.channelOn() // o agente novo abre a espera do canal em tempo real
	resp.Relay = a.relayInfo()   // docs/rele.md: o relé, para quando estiver fora da rede
	resp.DesktopShortcuts = a.desktopShortcuts()
	resp.Neighbors = a.neighborsOn()           // docs/vizinhos.md: a tabela ARP do agente
	resp.Bait = a.baitPolicy(req.Capabilities) // docs/isca.md
	resp.PenDrives = a.penDrivesOn()           // docs/pen-drives.md
	resp.NoRecovery = a.noRecovery()           // docs/recuperacao.md
	resp.Talk = a.talkCall(r.Context(), id, req.Capabilities)
	resp.NeighborDetail = resp.Neighbors // e o detalhe que diz o tipo de cada vizinho (internal/devclass)
	resp.NeighborTTL = resp.Neighbors    // e se está ligado
	resp.NeighborWatch = a.watchOrder(r, id, req.Capabilities, state)
	if slices.Contains(req.Capabilities, protocol.CapabilityJobs) {
		a.deliverApproved(r, id, len(req.Unblocked) > 0) // o que foi aprovado vai nesta resposta
		// Uma falha aqui não derruba o check-in: os jobs ficam pendentes para o próximo.
		delivered, err := a.store.DeliverJobs(r.Context(), id, a.now())
		if err != nil {
			a.logger.Error("entrega de jobs", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
		}
		for _, j := range delivered {
			a.logger.Info("job entregue", "machine_id", id, "job_id", jobs.ID(j), "request_id", RequestID(r.Context()))
		}
		a.agentLimits.owe(id, len(delivered), a.now())
		resp.Jobs = delivered
	}
	writeJSON(w, http.StatusOK, resp)
}

// takePosture tira a segurança da máquina do estado (docs/seguranca-dispositivos.md).
func takePosture(st *protocol.MachineState) *protocol.Posture {
	if st == nil {
		return nil
	}
	p := st.Posture
	st.Posture = nil
	return p
}

// checkedState: o estado (rede e discos, Aula 12.1) que o check-in grava. É dado de
// conveniência: fora do formato, é descartado com um aviso no log (o anterior fica), e o
// check-in, que é o que mantém a máquina viva, segue.
func (a *api) checkedState(r *http.Request, id string, st *protocol.MachineState) *protocol.MachineState {
	if st != nil {
		st.NormalizeTexts() // o agente anterior mandava textos longos ou com várias linhas
	}
	if st != nil && len(st.Neighbors) > 0 && viaRelay(r.Context()) {
		// Pelo relé, a máquina está fora da rede (em casa, num hotel): o que está em volta dela
		// não é da instituição (a TV, os celulares e o roteador da casa de alguém). Não se
		// guarda nem se mostra; o agente novo nem coleta (docs/vizinhos.md).
		a.logger.Info("vizinhos ignorados: check-in pelo relé (fora da rede)", "machine_id", id, "vizinhos", len(st.Neighbors),
			"request_id", RequestID(r.Context()))
		st.Neighbors = nil
	}
	if st != nil && len(st.Neighbors) > 0 {
		// Os vizinhos (docs/vizinhos.md) são um extra: um vizinho fora do formato sai sozinho,
		// sem levar junto o estado inteiro (rede, discos, usuários, acesso remoto).
		valid := st.Neighbors[:0:0]
		for _, n := range st.Neighbors {
			if n.Check() == nil && len(valid) < protocol.MaxNeighbors {
				valid = append(valid, n)
			}
		}
		if dropped := len(st.Neighbors) - len(valid); dropped > 0 {
			a.logger.Warn("vizinhos descartados do estado", "machine_id", id, "descartados", dropped, "request_id", RequestID(r.Context()))
			st.Neighbors = valid
		}
	}
	// A outra parte opcional, do mesmo jeito: os serviços em execução com defeito não derrubam
	// a rede, os discos e os usuários. A parte com defeito fica com a última versão boa que o
	// servidor tem (um estado ruim não apaga o anterior).
	if st != nil && st.Services != nil && st.Services.Check() != nil {
		a.logger.Warn("lista de serviços descartada", "machine_id", id, "reason", st.Services.Check().Error(), "request_id", RequestID(r.Context()))
		st.Services = nil
		if hs, ok, err := a.store.HostState(r.Context(), id); err == nil && ok && hs.State != nil {
			st.Services = hs.State.Services
		}
	}
	if st != nil {
		if dropped, why := st.DropBadItems(); dropped > 0 {
			// Um item com defeito sai sozinho; o resto do estado fica.
			a.logger.Warn("itens descartados do estado", "machine_id", id, "descartados", dropped, "reason", why.Error(),
				"request_id", RequestID(r.Context()))
		}
		if err := st.Check(); err != nil {
			a.logger.Warn("estado da máquina descartado", "machine_id", id, "reason", err.Error(),
				"request_id", RequestID(r.Context()))
			return nil
		}
	}
	return st
}

// agentCaps: as capacidades anunciadas, como vão para o banco: no máximo
// protocol.MaxCapabilities (eram 16, e o agente do Windows passou de 16 com a Tela remota: a
// última da lista, desligar-v1, sumia em silêncio), cada uma com
// até 64 letras minúsculas, dígitos e hífens, sem repetir, em ordem (para comparar).
func agentCaps(list []string) []string {
	out := []string{}
	for _, c := range list {
		ok := c != "" && len(c) <= 64
		for _, r := range c {
			ok = ok && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
		}
		if ok && !slices.Contains(out, c) && len(out) < protocol.MaxCapabilities {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}
