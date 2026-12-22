package api

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/canal"
)

// "Ligado agora" é quem responde agora: com o canal, um contato de minutos atrás não basta.
func TestLigadoAgora(t *testing.T) {
	agora := time.Now()
	par := map[string]string{ChannelKey: "1"}
	a := &api{channel: canal.New(), params: paramsFalsos{v: par}, now: func() time.Time { return agora }}
	recente, antiga := equip{ID: "m1", LastSeen: agora.Add(-20 * time.Minute), Online: true}, equip{ID: "m2", LastSeen: agora.Add(-5 * time.Hour)}
	confere := func(e equip, on bool, text string) {
		t.Helper()
		if o, s := a.presence(e); o != on || s != text {
			t.Errorf("%v %q, queria %v %q", o, s, on, text)
		}
	}
	confere(recente, false, "não responde agora; último contato há 20 min")
	confere(antiga, false, "sem contato há 5 h")
	ctx, cancel := context.WithCancel(t.Context())
	go a.channel.Wait(ctx, "m1", time.Hour)
	for range 1000 {
		if a.channel.IsConnected("m1") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	confere(recente, true, "ligado agora")
	cancel()
	for range 1000 {
		if !a.channel.IsConnected("m1") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	confere(recente, true, "ligado agora") // entre uma espera e a seguinte
	par[ChannelKey] = "0"
	confere(recente, true, "ligado agora") // sem o canal, vale o contato das últimas 2 horas
	confere(antiga, false, "sem contato há 5 h")
}
