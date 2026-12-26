package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// canalVivo: um canal que guarda as mensagens e aceita que o robô as edite, como o de verdade.
type canalVivo struct {
	canalFalso
	textos  map[int64]string
	botoes  map[int64][]string
	edicoes int
	recusa  string // a próxima edição volta com este erro (400)
	codigo  int
}

func novoCanalVivo(t *testing.T, kinds ...string) *canalVivo {
	f := &canalVivo{canalFalso: canalFalso{kinds: kinds}, textos: map[int64]string{}, botoes: map[int64][]string{}}
	var mu sync.Mutex
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		var p struct {
			MessageID   int64  `json:"message_id"`
			Text        string `json:"text"`
			ReplyMarkup struct {
				Rows [][]telegram.Button `json:"inline_keyboard"`
			} `json:"reply_markup"`
		}
		_ = json.Unmarshal(b, &p)
		id := p.MessageID
		if strings.HasSuffix(r.URL.Path, "/editMessageText") {
			if f.recusa != "" {
				w.WriteHeader(f.codigo)
				_, _ = fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":%q}`, f.codigo, f.recusa)
				f.recusa = ""
				return
			}
			f.edicoes++
		} else {
			id = int64(len(f.textos) + 1)
		}
		f.textos[id], f.botoes[id] = p.Text, nil
		for _, row := range p.ReplyMarkup.Rows {
			for _, x := range row {
				f.botoes[id] = append(f.botoes[id], x.Data)
			}
		}
		_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d,"chat":{"id":-1001234567890,"type":"channel"}}}`, id)
	}))
	t.Cleanup(srv.Close)
	c, err := telegram.New("123456789:"+strings.Repeat("D", 35), telegram.Options{HTTP: srv.Client(), BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	f.c = c
	return f
}

type frotaFixa struct {
	ComplianceSource
	list []protocol.MachineItems
}

func (f *frotaFixa) Items(context.Context) ([]protocol.MachineItems, error) { return f.list, nil }

const canalDaTI = "@canal_da_ti"

// Quem aprova uma por uma rende uma mensagem só, que diz quem, por onde, o quê e em quantos computadores; e a mensagem que pedia a aprovação passa a
// dizer quem decidiu cada linha, sem o botão dela.
func TestCanalDizQuemAprovouOQue(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	f := novoCanalVivo(t, "pedidos", "aprovacoes")
	agora := time.Date(2026, 12, 24, 14, 30, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return agora })
	kb := "26300.9711 (KB5127648)"
	frota := &frotaFixa{list: []protocol.MachineItems{
		{MachineID: "m1", Hostname: "PC-1", Unit: "CVEs", Items: []protocol.PendingItem{{ID: "CVE-2026-1", FixedIn: kb, Severity: "Critical"}, {ID: "CVE-2026-2", FixedIn: kb, Severity: "Critical", Exploited: true}}},
		{MachineID: "m2", Hostname: "PC-2", Unit: "CVEs", Items: []protocol.PendingItem{{ID: "CVE-2026-1", FixedIn: kb, Severity: "Critical"}}},
		{MachineID: "m3", Hostname: "PC-3", Unit: "pacotes", Items: []protocol.PendingItem{{ID: "openssl", FixedIn: "3.0.13-0ubuntu3.6", Severity: "high", Packages: []string{"libssl3"}}}},
	}}
	a := &api{store: st, compliance: frota, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }, timezone: "America/Sao_Paulo", tg: f, publicURL: "https://patchd.exemplo.local:8443/"}
	_, _ = st.SaveInventory(ctx, "60ef97e4-0001", protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Hostname: "PC-42"}})
	pedido, _ := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\bia`, AppID: "vlc", Version: "3.0.21", Action: "instalar"})
	_ = st.CreatePanelSession(ctx, []byte("x"), panel.Session{Username: "ana.souza", DisplayName: "Ana Souza", Role: "admin", Source: "ad", ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	passada := func() {
		t.Helper()
		once := &tgOnce{Store: st}
		if err := a.tgRefreshPosts(ctx, f.c, once, nil); err != nil {
			t.Fatal(err)
		}
		if err := a.tgDecisions(ctx, f.c, canalDaTI, once); err != nil {
			t.Fatal(err)
		}
	}
	confere := func(id int64, quer ...string) {
		t.Helper()
		for _, q := range quer {
			if !strings.Contains(f.textos[id], q) {
				t.Errorf("a mensagem %d não diz %q:\n%s", id, q, f.textos[id])
			}
		}
	}

	// 1. As aprovações novas, com um botão para cada.
	if err := a.tgChannelAlerts(ctx, f.c, canalDaTI); err != nil {
		t.Fatal(err)
	}
	confere(1, "🚨 <b>4 aprovações pendentes</b>", "• 🛡 <code>openssl</code>", "· 1 máquina\n", "· 2 máquinas\n", "• 🙋 nº 1: vlc", "Só administradores vinculados podem aprovar")
	if len(f.textos) != 1 || len(f.botoes[1]) != 4 {
		t.Fatalf("%d mensagens, botões %v", len(f.textos), f.botoes[1])
	}
	token := strings.TrimPrefix(f.botoes[1][0], "a:")
	passada()
	if len(f.textos) != 1 || f.edicoes != 0 {
		t.Fatalf("nada mudou: %d mensagens, %d edições", len(f.textos), f.edicoes)
	}

	// 2. Ana aprova o KB, com as duas CVEs; meio minuto depois, o pacote. O botão sai logo; a notícia espera ela parar.
	agora = agora.Add(time.Minute)
	if _, err := st.ApprovePatches(ctx, []store.PatchApproval{{Item: "CVE-2026-1", FixedIn: kb, ApprovedBy: "ana.souza", Note: "chamado 1234"}, {Item: "CVE-2026-2", FixedIn: kb, ApprovedBy: "ana.souza", Note: "chamado 1234"}}); err != nil {
		t.Fatal(err)
	}
	agora = agora.Add(30 * time.Second)
	passada()
	confere(1, "🚨 <b>Aprovações pendentes · 2 de 4</b>", "✅ 🛡 <code>CVE-2026-1</code>", "aprovada por <b>Ana Souza</b> (ana.souza) às 11:31", "• 🛡 <code>openssl</code>")
	if len(f.botoes[1]) != 2 || len(f.textos) != 1 {
		t.Fatalf("botões %v, %d mensagens", f.botoes[1], len(f.textos))
	}
	_, _ = st.ApprovePatch(ctx, store.PatchApproval{Item: "openssl", FixedIn: "3.0.13-0ubuntu3.6", ApprovedBy: "ana.souza", Note: "chamado 1234"})
	agora = agora.Add(20 * time.Second)
	passada()
	if len(f.textos) != 1 {
		t.Fatalf("a notícia saiu com ela ainda aprovando:\n%s", f.textos[2])
	}
	agora = agora.Add(time.Minute)
	passada()
	if len(f.textos) != 2 {
		t.Fatalf("%d mensagens", len(f.textos))
	}
	confere(2, "✍️ <b>Quem aprovou o quê</b>\n\n👤 <b>Ana Souza</b> (ana.souza), pelo painel, às 11:31\n✅ Aprovou 2 atualizações:", "• <code>KB5127648</code> · 2 CVEs · <b>EXPLORADA</b> · 2 computadores",
		"• <code>openssl 3.0.13-0ubuntu3.6</code> · 1 computador", "💬 chamado 1234", `href="https://patchd.exemplo.local:8443/painel/patch?status=aprovados"`)
	if n := f.edicoes; n != 2 {
		t.Errorf("%d edições", n)
	}

	// 3. Rui recusa o pedido pelo robô: a última linha se decide, e a mensagem fica sem botão nenhum.
	agora = agora.Add(time.Minute)
	if err := st.DecideSelfServiceRequest(ctx, pedido, store.RequestRefused, "rui.lima", "já há outro <programa>", 0, agora); err != nil {
		t.Fatal(err)
	}
	_ = st.RecordAudit(ctx, store.AuditEvent{At: agora, Username: "rui.lima", Action: "autoatendimento.reprovar", Remote: "telegram", Detail: "pedido 1 · vlc 3.0.21 · instalar"})
	agora = agora.Add(2 * time.Minute)
	passada()
	confere(1, "✅ <b>Sem pendências nesta lista</b>", "🚫 🙋 nº 1: vlc", "recusado por <b>rui.lima</b> às 11:33: <i>já há outro &lt;programa&gt;</i>")
	if len(f.botoes[1]) != 0 || strings.Contains(f.textos[1], "Só administradores") {
		t.Errorf("sobrou: %v\n%s", f.botoes[1], f.textos[1])
	}
	confere(3, "👤 <b>rui.lima</b>, pelo robô do Telegram, às 11:33\n🚫 Recusou o pedido nº 1: instalar vlc <code>3.0.21</code> · EXEMPLO\\bia em <b>PC-42</b>\n   💬 já há outro &lt;programa&gt;",
		`href="https://patchd.exemplo.local:8443/painel/autoatendimento"`)

	// 4. A aprovação revogada volta a esperar, com o botão de antes, que vale mesmo depois de o servidor reiniciar.
	agora = agora.Add(time.Minute)
	_, _ = st.RevokePatch(ctx, "CVE-2026-1", kb)
	_ = st.RecordAudit(ctx, store.AuditEvent{At: agora, Username: "rui.lima", Action: "patch.revogar", Target: "CVE-2026-1", Detail: "correção " + kb})
	agora = agora.Add(2 * time.Minute)
	passada()
	confere(4, "↩️ Revogou a aprovação de <code>KB5127648 (CVE-2026-1)</code>")
	volta := f.botoes[1]
	if len(volta) != 1 {
		t.Fatalf("botões: %v", volta)
	}
	b := &api{store: st, logger: a.logger, now: a.now} // outro processo: nada na memória
	if act, ok := b.tgPostAct(ctx, strings.TrimPrefix(volta[0], "a:")); !ok || act.Kind != tgPatch || act.A != "CVE-2026-1" || act.B != kb || act.Label == "" {
		t.Errorf("o botão depois de reiniciar: %+v %v", act, ok)
	}
	for _, x := range []string{"", "outro", token + "x"} {
		if _, ok := b.tgPostAct(ctx, x); ok {
			t.Errorf("o botão %q vale", x)
		}
	}

	// 5. O que ninguém espera mais perde o botão, e volta com ele se voltar a faltar.
	todos := frota.list
	frota.list = []protocol.MachineItems{}
	agora = agora.Add(time.Hour)
	if err := a.tgChannelAlerts(ctx, f.c, canalDaTI); err != nil {
		t.Fatal(err)
	}
	confere(1, "➖ 🛡 <code>CVE-2026-1</code>", "nenhum computador espera mais")
	if len(f.botoes[1]) != 0 {
		t.Errorf("botões: %v", f.botoes[1])
	}
	passada() // sem avaliar o parque, fica como estava
	confere(1, "nenhum computador espera mais")
	frota.list = todos
	agora = agora.Add(time.Hour)
	if err := a.tgChannelAlerts(ctx, f.c, canalDaTI); err != nil {
		t.Fatal(err)
	}
	if len(f.botoes[1]) != 1 || len(f.textos) != 4 {
		t.Errorf("voltou a faltar: %v, %d mensagens", f.botoes[1], len(f.textos))
	}

	// 6. No outro dia, a hora escrita não muda; em sete, os botões vencem e o robô larga a mensagem.
	antes := f.edicoes
	agora = agora.Add(24 * time.Hour)
	passada()
	if f.edicoes != antes {
		t.Errorf("editou à toa:\n%s", f.textos[1])
	}
	agora = agora.Add(tgPostTTL)
	passada()
	confere(1, "Os botões venceram")
	if l, _ := st.TelegramPosts(ctx); len(l) != 0 || len(f.botoes[1]) != 0 {
		t.Errorf("sobrou: %+v %v", l, f.botoes[1])
	}
	if len(f.textos) != 4 {
		t.Errorf("%d mensagens", len(f.textos))
	}
}

// A quantidade da entrega em lote fica legível no canal, inclusive para eventos gravados antes da mudança.
func TestCanalEntregaEmLote(t *testing.T) {
	for _, caso := range []struct{ detalhe, quer string }{
		{"1 item(ns) que já estavam aprovados", "<b>1</b> item já aprovado"},
		{"18117 item(ns) que já estavam aprovados", "<b>18.117</b> itens já aprovados"},
		{"KB1, <KB2>", "<code>KB1, &lt;KB2&gt;</code>"},
	} {
		ctx := t.Context()
		st := store.NewMemory()
		f := novoCanalVivo(t, "aprovacoes")
		agora := time.Date(2026, 12, 24, 14, 30, 0, 0, time.UTC)
		a := &api{store: st, now: func() time.Time { return agora }, timezone: "UTC", tg: f}
		if err := st.RecordAudit(ctx, store.AuditEvent{At: agora.Add(-2 * time.Minute), Username: "ana", Action: "patch.entrega", Detail: caso.detalhe + " · ligada"}); err != nil {
			t.Fatal(err)
		}
		if err := a.tgDecisions(ctx, f.c, canalDaTI, st); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(f.textos[1], "🚚 Ligou a entrega de "+caso.quer) {
			t.Errorf("entrega de %q no canal:\n%s", caso.detalhe, f.textos[1])
		}
	}
}

// O resumo do dia é refeito depois de uma decisão, e só então.
func TestResumoDoCanalSeAtualiza(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	f := novoCanalVivo(t, "pedidos")
	agora := time.Date(2026, 12, 24, 8, 1, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return agora })
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }, timezone: "UTC", tg: f}
	pede := func(app string) int64 {
		id, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\bia`, AppID: app, Version: "1.0", Action: "instalar"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	um, dois := pede("7zip"), pede("vlc")
	if err := a.tgDigest(ctx, f.c, canalDaTI); err != nil || len(f.botoes[1]) != 2 {
		t.Fatal(err, f.botoes)
	}
	passada := func() {
		t.Helper()
		if err := a.tgRefreshPosts(ctx, f.c, &tgOnce{Store: st}, nil); err != nil {
			t.Fatal(err)
		}
	}
	agora = agora.Add(10 * time.Minute)
	pede("gimp") // pedido novo não refaz o resumo
	passada()
	if f.edicoes != 0 {
		t.Fatalf("refeito sem decisão:\n%s", f.textos[1])
	}
	if err := st.DecideSelfServiceRequest(ctx, um, store.RequestApproved, "ana.souza", "", 0, agora); err != nil {
		t.Fatal(err)
	}
	agora = agora.Add(time.Minute)
	passada()
	if txt := f.textos[1]; f.edicoes != 1 || !strings.HasPrefix(txt, "📋 <b>Resumo das pendências</b> · 24/12 08:00 <i>(atualizado às 08:12)</i>\n\n") || strings.Contains(txt, "7zip") || !strings.Contains(txt, "gimp") || len(f.botoes[1]) != 2 {
		t.Fatalf("%d edições, %v:\n%s", f.edicoes, f.botoes[1], txt)
	}
	for range 3 { // a mesma decisão não o refaz de novo
		agora = agora.Add(30 * time.Second)
		passada()
	}
	if f.edicoes != 1 {
		t.Errorf("%d edições", f.edicoes)
	}
	// Tudo decidido: diz isso, sem botão.
	_ = st.DecideSelfServiceRequest(ctx, dois, store.RequestApproved, "ana.souza", "", 0, agora)
	_ = st.DecideSelfServiceRequest(ctx, 3, store.RequestRefused, "ana.souza", "", 0, agora)
	agora = agora.Add(time.Minute)
	passada()
	if txt := f.textos[1]; !strings.Contains(txt, "Nada esperando aprovação") || !strings.Contains(txt, "24/12 08:00") || len(f.botoes[1]) != 0 {
		t.Errorf("tudo decidido: %v\n%s", f.botoes[1], txt)
	}
}

// A mensagem apagada no canal sai da lista; o Telegram que não responde, ou pede para esperar, fica para a próxima.
func TestMensagemDoCanalQueNaoSeEdita(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		codigo int
		texto  string
		fica   bool
		erro   bool
	}{{400, "Bad Request: message to edit not found", false, false}, {403, "Forbidden: bot is not a member of the channel chat", false, false}, {400, "Bad Request: message is not modified", true, false}, {429, "Too Many Requests: retry after 5", true, true}, {502, "Bad Gateway", true, true}} {
		st := store.NewMemory()
		f := novoCanalVivo(t, "pedidos")
		agora := time.Date(2026, 12, 24, 8, 1, 0, 0, time.UTC)
		a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }, timezone: "UTC", tg: f}
		id, _ := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\bia`, AppID: "vlc", Version: "1.0", Action: "instalar"})
		if err := a.tgChannelAlerts(ctx, f.c, canalDaTI); err != nil {
			t.Fatal(err)
		}
		_ = st.DecideSelfServiceRequest(ctx, id, store.RequestApproved, "ana.souza", "", 0, agora)
		f.codigo, f.recusa = c.codigo, c.texto
		err := a.tgRefreshPosts(ctx, f.c, &tgOnce{Store: st}, nil)
		l, _ := st.TelegramPosts(ctx)
		if (err != nil) != c.erro || (len(l) == 1) != c.fica {
			t.Errorf("%s: %v, %d guardadas", c.texto, err, len(l))
		}
		if c.erro {
			if err := a.tgRefreshPosts(ctx, f.c, &tgOnce{Store: st}, nil); err != nil || !strings.Contains(f.textos[1], "Sem pendências nesta lista") {
				t.Errorf("%s: a próxima passada: %v\n%s", c.texto, err, f.textos[1])
			}
		}
	}
}

// O nome de quem decidiu: o da sessão aberta; sem ela, o que o parque diz da conta, se todos dizem o mesmo.
func TestNomeDeQuemDecidiu(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: time.Now}
	for i, u := range [][2]string{{`EXEMPLO\ana.souza`, "Ana S."}, {`EXEMPLO\rui.lima`, "Rui Lima"}, {`EXEMPLO\bia`, "Bia Alves"}, {`OUTRO\bia`, "Beatriz Dias"}} {
		id := fmt.Sprintf("60ef97e4-000%d", i)
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{CollectedAt: time.Now(), Users: []protocol.LoggedUser{{Account: u[0], DisplayName: u[1]}}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.CreatePanelSession(ctx, []byte("x"), panel.Session{Username: "ana.souza", DisplayName: "Ana Souza", Role: "admin", Source: "ad", ExpiresAt: time.Now().Add(time.Hour), LastSeenAt: time.Now()})
	names, err := a.panelNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for conta, quer := range map[string]string{"ana.souza": "<b>Ana Souza</b> (ana.souza)", "Rui.Lima": "<b>Rui Lima</b> (Rui.Lima)", "bia": "<b>bia</b>", "root": "<b>root</b>", "": "<b>alguém da TI</b>"} {
		if got := string(tgWho(names, conta)); got != quer {
			t.Errorf("%q: %s", conta, got)
		}
	}
}
