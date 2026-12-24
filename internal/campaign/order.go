package campaign

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/window"
)

// Order é o pedido a um computador fora de campanha, com as mesmas regras dela: a entrega automática do que foi aprovado
// (docs/entrega-automatica.md). Quem decide se é hora é o internal/delivery.
type Order struct {
	MachineID string
	By        string
	TTL       time.Duration
	// Window: o job só vale na próxima janela. nil: já.
	Window *window.Window
	// QuietSpent: o computador já esperou reunião o bastante, e o job vai sem o "não atrapalhar".
	QuietSpent bool
	// Allow diz, com o job já montado, se ele sai; senão, por quê.
	Allow func(typ string, params json.RawMessage) (skip string)
}

// QuietSpent: os adiados deste computador já somam as esperas de reunião que uma campanha aceita.
func QuietSpent(postponed []string) bool {
	n := 0
	for _, detail := range postponed {
		if strings.Contains(detail, jobs.ErrBusy.Error()) {
			n++
		}
	}
	return n >= jobs.MaxQuietAttempts
}

func (e *Engine) order(o Order, typ string) (Engine, *Campaign, *[]jobs.Record) {
	x, out := *e, []jobs.Record{}
	x.allow, x.issued = o.Allow, func(r jobs.Record) { out = append(out, r) }
	return x, &Campaign{Type: typ, State: StateRunning, TTL: o.TTL, Daily: o.Window, CreatedBy: o.By, quietSpent: o.QuietSpent,
		MicrosoftFallback: e.MicrosoftAllowed != nil && e.MicrosoftAllowed()}, &out
}

// OrderSystem cria o job do sistema com as pendências dadas, como a campanha TypeOSAll. nil: skip diz por que não saiu.
func (e *Engine) OrderSystem(ctx context.Context, o Order, items []protocol.PendingItem, now time.Time) (*jobs.Record, string, error) {
	x, c, out := e.order(o, TypeOSAll)
	x.Pending = func(context.Context, string) ([]protocol.PendingItem, bool, error) { return items, true, nil }
	_, skip, err := x.issueOSAll(ctx, c, nil, jobs.Request{MachineID: o.MachineID, TTL: o.TTL, By: o.By}, o.MachineID, now)
	if err != nil || len(*out) == 0 {
		return nil, skip, err
	}
	return &(*out)[0], "", nil
}

// OrderApp cria o job de um programa de terceiros na versão aprovada, se o plano manda atualizar neste computador.
func (e *Engine) OrderApp(ctx context.Context, o Order, a AppVersion, now time.Time) (*jobs.Record, string, error) {
	if e.ThirdParty == nil {
		return nil, "servidor sem as regras de terceiros", nil
	}
	p, skip, err := e.ThirdParty.Job(ctx, o.MachineID, a.App, a.Version)
	if err != nil || p == nil {
		return nil, skip, err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	x, c, out := e.order(o, jobs.TypeThirdParty)
	_, skip, err = x.send(ctx, c, nil, jobs.Request{MachineID: o.MachineID, Type: jobs.TypeThirdParty, TTL: o.TTL, By: o.By, Params: raw}, o.MachineID, now)
	if err != nil || len(*out) == 0 {
		return nil, skip, err
	}
	return &(*out)[0], "", nil
}
