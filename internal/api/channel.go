package api

import (
	"context"
	"io"
	"net/http"
	"slices"

	"github.com/tasantiago/patchd/internal/canal"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O canal em tempo real (internal/canal): o agente espera aqui, e o servidor o acorda quando
// surge um job para a máquina. Ligado por padrão; Configuração › Parâmetros › Agentes desliga.

// ChannelKey: o interruptor do canal em Parâmetros.
const ChannelKey = "PATCHD_CANAL"

// WithChannel liga o canal com o hub (o servidor alimenta o hub pelo LISTEN do PostgreSQL).
func WithChannel(h *canal.Hub) Option {
	return func(a *api) { a.channel = h }
}

// channelOn: o canal existe e não foi desligado na tela.
func (a *api) channelOn() bool {
	if a.channel == nil {
		return false
	}
	return a.params == nil || a.params.Value(ChannelKey) != "0"
}

// channelWait: POST /api/v1/agent/canal.
func (a *api) channelWait(w http.ResponseWriter, r *http.Request, id string) {
	if !a.channelOn() {
		writeJSON(w, http.StatusOK, protocol.ChannelResponse{})
		return
	}
	// Lê o corpo (vazio) antes de esperar: só com ele lido o servidor HTTP passa a vigiar a
	// conexão e cancela o contexto quando o agente desiste (reiniciou, perdeu a rede).
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	// Acabou de ligar: o que já esperava por ela (um job, um "avise quando ligar") não espera o
	// check-in marcado.
	if a.channel.Arrive(id) && a.waitedFor(r.Context(), id) {
		writeJSON(w, http.StatusOK, protocol.ChannelResponse{Enabled: true, Wake: true, Reason: "voltou"})
		return
	}
	woke, reason := a.channel.Wait(r.Context(), id, canal.HoldFor)
	if r.Context().Err() != nil {
		return // o agente desistiu (reiniciou, perdeu a rede): ninguém para ler
	}
	writeJSON(w, http.StatusOK, protocol.ChannelResponse{Enabled: a.channelOn(), Wake: woke, Reason: reason})
}

// presence: a máquina está ligada agora? Com o canal, quem responde é ela; sem ele, vale o contato das
// últimas 2 horas, que é o que se sabe. text é a frase para quem atende.
func (a *api) presence(e equip) (on bool, text string) {
	last := ago(a.now().Sub(e.LastSeen))
	switch {
	case a.channelOn() && a.channel.Present(e.ID), !a.channelOn() && e.Online:
		return true, "ligado agora"
	case a.channelOn() && e.Online:
		return false, "não responde agora; último contato " + last
	}
	return false, "sem contato " + last
}

// waitedFor: há um job por entregar à máquina, ou alguém pediu para saber quando ela ligar. Falha na
// leitura não derruba a espera: vale o check-in marcado.
func (a *api) waitedFor(ctx context.Context, id string) bool {
	js, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		a.logger.Warn("canal: ler os jobs da máquina que voltou", "machine_id", id, "error", err)
		return false
	}
	now := a.now()
	if slices.ContainsFunc(js, func(j store.JobRow) bool {
		return j.State == jobs.StatePending && j.NotAfter.After(now) && (j.NotBefore == nil || !j.NotBefore.After(now))
	}) {
		return true
	}
	if _, ok, err := a.machineTalk(ctx, id); err == nil && ok { // um técnico chamou enquanto ela estava desligada
		return true
	}
	ws, err := a.store.ReturnWatches(ctx)
	if err != nil {
		a.logger.Warn("canal: ler quem espera a máquina", "machine_id", id, "error", err)
		return false
	}
	return slices.ContainsFunc(ws, func(x store.TelegramReturnWatch) bool { return x.MachineID == id })
}

// Porta só de agentes (docs/rele.md): o servidor marca as requisições que chegaram por ela.

type viaRelayKey struct{}

// ViaRelay marca a requisição como vinda pelo relé (a porta só de agentes).
func ViaRelay(ctx context.Context) context.Context {
	return context.WithValue(ctx, viaRelayKey{}, true)
}

func viaRelay(ctx context.Context) bool { v, _ := ctx.Value(viaRelayKey{}).(bool); return v }

// RelayKey (docs/rele.md): o relé para fora da rede, mandado no check-in. Vazio: sem relé.
const RelayKey = "PATCHD_RELAY_ADDR"

// relayInfo: o que vai no check-in. nil sem o serviço de parâmetros (servidor de teste).
func (a *api) relayInfo() *protocol.RelayInfo {
	if a.params == nil {
		return nil
	}
	addr := a.params.Value(RelayKey)
	if addr != "" && protocol.CheckRelayAddr(addr) != nil {
		addr = ""
	}
	return &protocol.RelayInfo{Addr: addr}
}

// relayAddr: o endereço do relé, que vai nos instaladores; vazio: não há.
func (a *api) relayAddr() string {
	if ri := a.relayInfo(); ri != nil {
		return ri.Addr
	}
	return ""
}
