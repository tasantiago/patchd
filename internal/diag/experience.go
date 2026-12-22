package diag

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	experienceEvery = 6 * time.Hour
	// settleTime: logo depois de ligar, o computador já está lento e o Windows ainda não mediu a partida.
	settleTime = 10 * time.Minute
)

// Experience lê a demora para ligar e as quedas, de tempos em tempos e à parte: o check-in nunca espera.
type Experience struct {
	Collect func(context.Context) protocol.Diagnosis
	now     func() time.Time
	uptime  func() (time.Duration, error)

	mu   sync.Mutex
	busy bool
	last *protocol.Experience
	at   time.Time
}

// Experience monta a leitura com os blocos deste coletor.
func (c *Collector) Experience() *Experience {
	crashes := protocol.DiagBlockCrashes
	if !slices.ContainsFunc(c.list, func(b block) bool { return b.name == crashes }) {
		crashes = protocol.DiagBlockEvents // no Linux, as quedas saem da mesma leitura do journal
	}
	return &Experience{Collect: c.Only(protocol.DiagBlockBoot, crashes).Collect, now: time.Now, uptime: uptime}
}

// Report devolve a última leitura (nil: ainda não há) e, se ela passou do prazo, começa outra.
func (e *Experience) Report() *protocol.Experience {
	e.mu.Lock()
	defer e.mu.Unlock()
	age := e.now().Sub(e.at)
	if e.busy || e.last != nil && age >= 0 && age < experienceEvery {
		return e.last
	}
	if up, err := e.uptime(); err == nil && up < settleTime {
		return e.last
	}
	e.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*blockTimeout)
		defer cancel()
		d := e.Collect(ctx)
		x := protocol.Experience{CollectedAt: d.CollectedAt, Boot: d.Boot, Crashes: d.Crashes}.Clip()
		e.mu.Lock()
		defer e.mu.Unlock()
		e.busy, e.last, e.at = false, &x, e.now()
	}()
	return e.last
}
