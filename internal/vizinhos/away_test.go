package vizinhos

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Fora da rede (pelo relé: em casa, num hotel), o que está em volta da máquina não é da
// instituição: o agente não lê a tabela ARP, não varre, não manda e esquece o que leu antes
// de a rota mudar. De volta à rede, volta a coletar.
func TestForaDaRedeNaoColeta(t *testing.T) {
	agora := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	r := &redeFalsa{arp: []Entry{{IP: ip("192.0.2.20"), MAC: "aa:aa:aa:aa:aa:20"}}}
	w := novo(r, &agora)
	var fora atomic.Bool
	w.Away = fora.Load
	w.mu.Lock()
	w.on = true
	w.mu.Unlock()

	// Lido ainda "na rede" (a rota não tinha mudado); depois a rota passa para o relé.
	w.Refresh(context.Background())
	fora.Store(true)
	if got := w.Report(); got != nil {
		t.Fatalf("fora da rede mandou vizinhos: %+v", got)
	}
	antes := r.dials.Load()
	w.Refresh(context.Background())
	if r.dials.Load() != antes {
		t.Error("fora da rede, sondou vizinhos")
	}
	if _, err := w.Sweep(context.Background()); err == nil {
		t.Error("fora da rede, a varredura saiu")
	}
	if r.dials.Load() != antes {
		t.Error("fora da rede, a varredura sondou")
	}

	// De volta à rede: o que foi lido fora não reaparece sozinho; a próxima leitura traz a rede.
	fora.Store(false)
	if got := w.Report(); got != nil {
		t.Fatalf("o que foi lido fora da rede ficou: %+v", got)
	}
	w.Refresh(context.Background())
	if got := w.Report(); len(got) != 1 || got[0].IP != "192.0.2.20" {
		t.Fatalf("de volta à rede: %+v", got)
	}
}
