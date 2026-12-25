package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/canal"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// paramsFalsos: só o Value; o resto da interface não é chamado.
type paramsFalsos struct {
	Settings
	v map[string]string
}

func (p paramsFalsos) Value(k string) string { return p.v[k] }

func torreDeTeste(t *testing.T, agora *time.Time, par map[string]string) (*api, *store.Memory, *canalFalso) {
	t.Helper()
	f, st := novoCanalFalso(t), store.NewMemory()
	st.SetClock(func() time.Time { return *agora })
	a := &api{store: st, tg: f, params: paramsFalsos{v: par}, now: func() time.Time { return *agora }, channel: canal.New(), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return a, st, f
}

// Oito computadores da mesma rede perdem o canal juntos: um aviso, com som mesmo no silêncio;
// voltam: outro. No fim de semana ou fora do horário, nada (e a volta também não).
func TestQuedaEmMassaNoCanal(t *testing.T) {
	agora := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC) // terça
	par := map[string]string{TelegramOutageKey: TelegramOutageDefault, TelegramQuietKey: "00:00-23:59", "PATCHD_TIMEZONE": "UTC", ChannelKey: "1"}
	a, st, f := torreDeTeste(t, &agora, par)
	ctx := t.Context()
	ligadas := map[string]context.CancelFunc{}
	liga := func(id string) {
		wctx, cancel := context.WithCancel(ctx)
		go a.channel.Wait(wctx, id, time.Hour)
		for range 500 {
			if a.channel.IsConnected(id) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		ligadas[id] = cancel
	}
	desliga := func(id string) {
		ligadas[id]()
		for range 500 {
			if !a.channel.IsConnected(id) {
				break
			}
			time.Sleep(time.Millisecond)
		}
	}
	for i := range 8 {
		id := fmt.Sprintf("torre-%02d", i)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "PC-" + id}}); err != nil {
			t.Fatal(err)
		}
		estado := protocol.MachineState{CollectedAt: agora, Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, IPv4: []string{fmt.Sprintf("192.0.2.%d/24", 10+i)}}}}
		if err := st.SaveHostState(ctx, id, &estado, ""); err != nil {
			t.Fatal(err)
		}
		liga(id)
	}
	anda := func(min int) string {
		t.Helper()
		antes := len(f.enviadas())
		for range min {
			agora = agora.Add(time.Minute)
			if err := a.tgOutages(ctx, f.c, f.Chat()); err != nil {
				t.Fatal(err)
			}
		}
		var s string
		for _, m := range f.enviadas()[antes:] {
			if m["disable_notification"] == true {
				t.Error("a queda toca sempre")
			}
			s += m["text"].(string) + "\n"
		}
		return s
	}
	todas := func(fn func(string)) {
		for i := range 8 {
			fn(fmt.Sprintf("torre-%02d", i))
		}
	}
	if s := anda(3); s != "" {
		t.Fatal(s)
	}
	todas(desliga)
	// O Telegram não responde na hora (a rede que caiu é a do servidor também): o aviso espera.
	poe := func(fora bool) { f.mu.Lock(); f.fora = fora; f.mu.Unlock() }
	poe(true)
	falhas := 0
	for range 5 {
		agora = agora.Add(time.Minute)
		if a.tgOutages(ctx, f.c, f.Chat()) != nil {
			falhas++
		}
	}
	if falhas < 2 {
		t.Fatalf("tenta a cada passada: %d", falhas)
	}
	poe(false)
	if s := anda(3); strings.Count(s, "🚨") != 1 || !strings.Contains(s, "rede 192.0.2.0/24: 8 de 8 computadores perderam o contato") || !strings.Contains(s, "às 10:03") {
		t.Fatalf("%s", s)
	}
	todas(liga)
	if s := anda(2); !strings.Contains(s, "🟢 <b>rede 192.0.2.0/24 voltou</b>") {
		t.Fatalf("%s", s)
	}
	// O prédio reiniciado pelo patchd não é queda, por mais trabalhos que venham depois dos reinícios.
	pede := func(maquina, tipo string) {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, store.NewJob{ID: id, MachineID: maquina, Type: tipo, CreatedBy: "ana", NotAfter: agora.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	todas(func(id string) {
		pede(id, jobs.TypeReboot)
		if l, err := st.DeliverJobs(ctx, id, agora); len(l) != 1 || err != nil {
			t.Fatal(len(l), err)
		}
	})
	for range 1100 {
		pede("torre-00", jobs.TypeRescan)
	}
	todas(desliga)
	if s := anda(4); s != "" {
		t.Errorf("reinício pedido: %s", s)
	}
	todas(liga)
	anda(2)
	agora = time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	anda(3)
	todas(desliga)
	if s := anda(8); s != "" {
		t.Errorf("à noite: %s", s)
	}
	todas(liga)
	if s := anda(3); s != "" {
		t.Errorf("a volta do que ninguém soube: %s", s)
	}
	todas(desliga)
	par[TelegramOutageKey] = "desligado"
	todas(liga)
	if s := anda(5); s != "" {
		t.Errorf("desligado: %s", s)
	}
}

// O relatório: só o que aconteceu nos 7 dias, uma vez, na hora; no silêncio, sem som.
func TestRelatorioDaSemana(t *testing.T) {
	agora := time.Date(2026, 12, 21, 7, 59, 0, 0, time.UTC) // segunda
	a, st, f := torreDeTeste(t, &agora, map[string]string{TelegramWeeklyKey: "seg 08:00", TelegramQuietKey: "22:00-09:00", "PATCHD_TIMEZONE": "UTC"})
	ctx := t.Context()
	for _, id := range []string{"sem-1", "sem-2"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: id}}); err != nil {
			t.Fatal(err)
		}
	}
	for i, d := range []time.Duration{24 * time.Hour, 48 * time.Hour, 30 * 24 * time.Hour} {
		at := agora.Add(-d)
		id, _ := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: "sem-1", Account: "ana", Category: "impressora", Text: "não imprime", CreatedAt: at})
		if i == 0 {
			k, _, _, _ := st.HelpTicket(ctx, id)
			n, ev, _ := helpdesk.Apply(k, helpdesk.Resolve, "bia", "feito", at.Add(20*time.Minute))
			if err := st.SaveHelpTicket(ctx, n, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	sim := true
	fato := protocol.Posture{CollectedAt: agora, OS: "windows", UAC: &sim, Firewall: &protocol.PostureFirewall{Enabled: &sim}}
	_ = st.SavePosture(ctx, store.MachinePosture{MachineID: "sem-1", Data: fato, SeenAt: agora}, []store.PostureEvent{{At: agora.Add(-26 * time.Hour), Check: posture.Firewall, From: posture.Bad, To: posture.OK}})
	_ = st.SavePosture(ctx, store.MachinePosture{MachineID: "sem-2", SeenAt: agora}, []store.PostureEvent{{At: agora.Add(-time.Hour), Check: posture.UAC, To: posture.Bad, Worse: true},
		{At: agora.Add(-9 * 24 * time.Hour), Check: posture.SMB1, To: posture.Bad, Worse: true}})
	manda := func() int {
		t.Helper()
		if err := a.tgWeekly(ctx, f.c, f.Chat()); err != nil {
			t.Fatal(err)
		}
		return len(f.enviadas())
	}
	if manda() != 0 {
		t.Fatal("antes da hora")
	}
	agora = agora.Add(time.Minute)
	for range 2 {
		if n := manda(); n != 1 {
			t.Fatalf("na hora, uma vez: %d", n)
		}
	}
	m := f.enviadas()[0]
	s := m["text"].(string)
	for _, quer := range []string{"Relatório da semana</b> · 14/12 a 21/12", "<b>2</b> pedidos de ajuda", "<b>1</b> resolvido", "até alguém assumir: <b>20 min</b>", "o que mais pediram: Impressora (2)",
		"<b>1</b> computador ficou menos protegido", "🖥 <b>2</b> computadores", "há uma semana, com problema grave: <b>1</b>"} {
		if !strings.Contains(s, quer) {
			t.Errorf("sem %q:\n%s", quer, s)
		}
	}
	if strings.Contains(s, "Operação") {
		t.Error("a seção vazia não aparece")
	}
	if m["disable_notification"] != true {
		t.Error("no silêncio, sem som")
	}
	agora = agora.Add(30 * time.Hour)
	if manda() != 1 {
		t.Error("fora do prazo")
	}
}
