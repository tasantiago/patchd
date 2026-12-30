package agent

import (
	"context"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A conversa com o técnico (docs/conversa.md). O servidor diz no check-in que há uma esperando; o agente guarda isso na memória, para a Central
// perguntar, e leva as mensagens. Nada roda no computador por causa dela.

// TalkCall é a conversa que espera agora; nil: nenhuma.
func (a *Agent) TalkCall() *protocol.TalkCall { return a.talk.Load() }

// setTalk guarda o que o check-in disse.
func (a *Agent) setTalk(t *protocol.TalkCall) {
	if t != nil && t.ID <= 0 {
		t = nil
	}
	if old := a.talk.Swap(t); t != nil && (old == nil || old.ID != t.ID) {
		a.Logger.Info("a equipe de TI quer conversar com quem está neste computador", "conversa", t.ID, "por", t.By)
	}
}

// Talk leva o que a pessoa fez na conversa e devolve como ela está. A que acabou deixa de esperar.
func (a *Agent) Talk(ctx context.Context, q protocol.TalkRequest) (protocol.TalkView, error) {
	v, err := onDemand(ctx, a, func(c *Client) (protocol.TalkView, error) { return c.Talk(ctx, q) })
	if t := a.talk.Load(); err == nil && v.Ended && t != nil && t.ID == q.ID {
		a.talk.CompareAndSwap(t, nil)
	}
	return v, err
}

// Talk manda a ação ao servidor.
func (c *Client) Talk(ctx context.Context, q protocol.TalkRequest) (protocol.TalkView, error) {
	var out protocol.TalkView
	_, err := c.post(ctx, protocol.TalkPath, q, &out)
	return out, err
}
