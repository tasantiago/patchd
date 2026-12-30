package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A conversa com quem está no computador, antes do acesso remoto (docs/conversa.md): quem começa é o técnico, uma de cada vez por computador, só texto.
// Aqui, o lado do agente.

// readTalk lê a conversa, já encerrada se passou de TalkIdle sem mensagem.
func (a *api) readTalk(ctx context.Context, id int64) (t store.Talk, lines []protocol.TalkLine, ok bool, err error) {
	t, lines, ok, err = a.store.Talk(ctx, id)
	if err != nil || !ok || !a.idleTalk(t) {
		return t, lines, ok, err
	}
	if err := a.store.CloseIdleTalks(ctx, a.now()); err != nil {
		return t, nil, false, err
	}
	return a.store.Talk(ctx, id)
}

func (a *api) idleTalk(t store.Talk) bool {
	return t.Open() && a.now().Sub(t.LastAt) > store.TalkIdle
}

// machineTalk: a conversa aberta neste computador.
func (a *api) machineTalk(ctx context.Context, machineID string) (t store.Talk, ok bool, err error) {
	l, err := a.store.Talks(ctx, store.TalkFilter{MachineID: machineID, Open: true, Limit: 1})
	if err != nil || len(l) == 0 || a.idleTalk(l[0]) {
		return t, false, err
	}
	return l[0], true, nil
}

// talkCall: o que vai no check-in de quem tem uma conversa esperando. Uma falha não derruba o check-in.
func (a *api) talkCall(ctx context.Context, machineID string, caps []string) *protocol.TalkCall {
	if !slices.Contains(caps, protocol.CapabilityTalk) {
		return nil
	}
	t, ok, err := a.machineTalk(ctx, machineID)
	if err != nil {
		a.logger.Warn("conversa: ler a que espera o computador", "machine_id", machineID, "error", err)
		return nil
	}
	if !ok {
		return nil
	}
	c := &protocol.TalkCall{ID: t.ID, By: t.OpenedBy, Account: t.Account}
	if c.Account == "" {
		c.Account = t.Target
	}
	return c
}

// talkView: a conversa como a pessoa a vê.
func talkView(t store.Talk, lines []protocol.TalkLine) protocol.TalkView {
	v := protocol.TalkView{ID: t.ID, By: t.OpenedBy, At: t.OpenedAt, Lines: lines, Ended: !t.Open(), Nudges: t.Nudges}
	switch t.Outcome {
	case "", store.TalkIdled:
	case store.TalkByPerson:
		v.EndedBy = protocol.TalkPerson
	default:
		v.EndedBy = protocol.TalkIT
	}
	return v
}

// talkAgent: POST /api/v1/agent/conversa. O agente fala pela conta que o sistema diz que abriu a Central; só ela lê e escreve.
func (a *api) talkAgent(w http.ResponseWriter, r *http.Request, id string) {
	var q protocol.TalkRequest
	if !decodeJSON(w, r, &q) {
		return
	}
	q.Text = protocol.CleanText(q.Text)
	if err := q.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_talk", err.Error())
		return
	}
	ctx, now := r.Context(), a.now()
	shown := q.Action == protocol.TalkRead || q.Action == protocol.TalkSay || q.Action == protocol.TalkSeen
	mine, err := a.store.MeetTalk(ctx, q.ID, id, q.Account, q.DisplayName, shown, q.Action == protocol.TalkBusy, now)
	if err != nil {
		a.internalError(w, r, "receber a conversa", err)
		return
	}
	if !mine {
		writeError(w, http.StatusNotFound, "no_talk", "não há esta conversa para você neste computador")
		return
	}
	if q.Action == protocol.TalkSeen || q.Action == protocol.TalkSay {
		if err := a.store.NoticeTalk(ctx, q.ID, now); err != nil { // só o técnico deixa de saber que ela percebeu: a mensagem segue
			a.logger.Warn("conversa: não anotado que a pessoa percebeu", "conversa", q.ID, "error", err)
		}
	}
	var before store.Talk // a conversa com a mensagem recém-guardada, para o caso de a leitura do fim falhar
	var said []protocol.TalkLine
	switch q.Action {
	case protocol.TalkSay:
		t, lines, ok, err := a.readTalk(ctx, q.ID)
		if err != nil {
			a.internalError(w, r, "ler a conversa", err)
			return
		}
		if ok && t.Open() && len(lines) >= protocol.MaxTalkLines {
			writeError(w, http.StatusConflict, "talk_full", "esta conversa já tem mensagens demais: fale com a equipe de TI pelo telefone")
			return
		}
		// A encerrada devolve a conversa como está: a página mostra que acabou.
		line := protocol.TalkLine{At: now, From: protocol.TalkPerson, By: q.Account, Text: q.Text}
		saved, err := a.store.SayTalk(ctx, q.ID, line)
		if err != nil {
			a.internalError(w, r, "guardar a mensagem da conversa", err)
			return
		}
		if saved {
			if len(lines) > 0 {
				line.ID = lines[len(lines)-1].ID + 1
			}
			before, said = t, append(lines, line)
		}
	case protocol.TalkEnd:
		closed, err := a.store.CloseTalk(ctx, q.ID, q.Account, store.TalkByPerson, now)
		if err != nil {
			a.internalError(w, r, "encerrar a conversa", err)
			return
		}
		if closed {
			a.auditAs(r, q.Account, "autoatendimento", "conversa.encerrar", id, fmt.Sprintf("conversa %d · a pessoa encerrou", q.ID))
		}
	}
	t, lines, ok, err := a.readTalk(ctx, q.ID)
	if err != nil && said != nil { // um erro aqui faria a pessoa mandar de novo a mensagem que já chegou
		a.logger.Warn("conversa: a mensagem foi guardada, e a leitura falhou", "conversa", q.ID, "error", err)
		t, lines, ok, err = before, said, true, nil
	}
	if err != nil {
		a.internalError(w, r, "ler a conversa", err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no_talk", "não há esta conversa para você neste computador")
		return
	}
	writeJSON(w, http.StatusOK, talkView(t, lines))
}
