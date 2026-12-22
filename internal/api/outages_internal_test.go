package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// redesDeTeste: n computadores em cada rede 10.0.<rede>.0/24, com o canal
// aberto. Devolve quem corta e quem liga uma rede.
func redesDeTeste(t *testing.T, a *api, st *store.Memory, redes, n int, agora time.Time) (corta, liga func(rede int)) {
	t.Helper()
	ctx := t.Context()
	cancela := map[string]context.CancelFunc{}
	id := func(r, i int) string { return fmt.Sprintf("queda-%02d-%02d", r, i) }
	espera := func(x string, quer bool) {
		for range 1000 {
			if a.channel.IsConnected(x) == quer {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("canal", x)
	}
	liga = func(r int) {
		for i := range n {
			wctx, cancel := context.WithCancel(ctx)
			cancela[id(r, i)] = cancel
			go a.channel.Wait(wctx, id(r, i), time.Hour)
			espera(id(r, i), true)
		}
	}
	corta = func(r int) {
		for i := range n {
			cancela[id(r, i)]()
			espera(id(r, i), false)
		}
	}
	for r := range redes {
		for i := range n {
			if _, err := st.SaveInventory(ctx, id(r, i), protocol.InventoryReport{SchemaVersion: 1, Hash: id(r, i), OS: protocol.OSInfo{Hostname: "PC-" + id(r, i)}}); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveHostState(ctx, id(r, i), &protocol.MachineState{CollectedAt: agora, Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, IPv4: []string{fmt.Sprintf("10.0.%d.%d/24", r, 10+i)}}}}, ""); err != nil {
				t.Fatal(err)
			}
		}
		liga(r)
	}
	return corta, liga
}

// O painel mostra o lugar sem contato mesmo sem Telegram e fora do horário de aviso; na página da
// máquina, só o lugar dela; some quando volta, com a detecção desligada e quando o detector para.
func TestQuedaNoPainel(t *testing.T) {
	agora := time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC) // domingo à noite
	par := map[string]string{TelegramOutageKey: TelegramOutageDefault, "PATCHD_TIMEZONE": "UTC", ChannelKey: "1"}
	a, st, _ := torreDeTeste(t, &agora, par)
	a.tg = nil
	corta, liga := redesDeTeste(t, a, st, 2, 6, agora)
	anda := func(min int) {
		t.Helper()
		for range min {
			agora = agora.Add(time.Minute)
			if err := a.outagePass(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	anda(3)
	corta(1)
	anda(2)
	if l := a.outagesNow(""); len(l) != 0 {
		t.Fatalf("cedo demais: %+v", l)
	}
	anda(3)
	l := a.outagesNow("")
	if len(l) != 1 || l[0].Place != "rede 10.0.1.0/24" || l[0].Missing != 6 || l[0].Total != 6 || l[0].Since != "23:03" || l[0].For != "5 min" || !strings.HasPrefix(l[0].Names, "PC-queda-01-00, ") {
		t.Fatalf("%+v", l)
	}
	if l := a.outagesNow("queda-01-03"); len(l) != 1 || !l[0].Here {
		t.Errorf("a que caiu: %+v", l)
	}
	if l := a.outagesNow("queda-00-03"); len(l) != 0 {
		t.Errorf("a do outro lugar: %+v", l)
	}
	if n := len(a.tower.queue); n != 0 {
		t.Errorf("fora do horário, nada para o canal: %d", n)
	}
	agora = agora.Add(11 * time.Minute)
	if l := a.outagesNow(""); len(l) != 0 {
		t.Errorf("detector parado: %+v", l)
	}
	liga(1)
	anda(3)
	corta(1)
	anda(5)
	if l := a.outagesNow(""); len(l) != 1 {
		t.Fatalf("de novo: %+v", l)
	}
	liga(1)
	anda(2)
	if l := a.outagesNow(""); len(l) != 0 {
		t.Errorf("voltou: %+v", l)
	}
	corta(0)
	anda(5)
	par[TelegramOutageKey] = "desligado"
	anda(1)
	if l := a.outagesNow(""); len(l) != 0 {
		t.Errorf("desligado: %+v", l)
	}
}

// Muitos lugares ao mesmo tempo: uma mensagem com a lista e o botão do aviso; a volta também.
func TestQuedasJuntasNoCanal(t *testing.T) {
	agora := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	a, st, f := torreDeTeste(t, &agora, map[string]string{TelegramOutageKey: TelegramOutageDefault, "PATCHD_TIMEZONE": "UTC", ChannelKey: "1"})
	corta, liga := redesDeTeste(t, a, st, 17, 5, agora)
	anda := func(min int) []map[string]any {
		t.Helper()
		antes := len(f.enviadas())
		for range min {
			agora = agora.Add(time.Minute)
			if err := a.tgOutages(t.Context(), f.c, f.Chat()); err != nil {
				t.Fatal(err)
			}
		}
		return f.enviadas()[antes:]
	}
	anda(2)
	for r := range 17 {
		corta(r)
	}
	m := anda(5)
	if len(m) != 1 {
		t.Fatalf("%d mensagens", len(m))
	}
	s, kb := m[0]["text"].(string), fmt.Sprint(m[0]["reply_markup"])
	if !strings.HasPrefix(s, "🚨 <b>17 lugares perderam o contato ao mesmo tempo</b>") || !strings.Contains(s, "• rede 10.0.0.0/24: <b>5</b> de 5, às 10:02") || !strings.Contains(s, "e mais 2") || !strings.Contains(kb, "Avisar quem usa") {
		t.Errorf("%s\n%s", s, kb)
	}
	for r := range 17 {
		liga(r)
	}
	if m := anda(2); len(m) != 1 || !strings.Contains(m[0]["text"].(string), "🟢 <b>17 lugares voltaram</b>") || m[0]["reply_markup"] != nil {
		t.Errorf("a volta: %v", m)
	}
}
