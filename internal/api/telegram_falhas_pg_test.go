package api_test

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// arma faz a consulta k do próximo passo do robô falhar; desarma devolve a que falhou ("" se não
// houve tantas).
func (f *falhaNaConsulta) arma(k int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alvo, f.n, f.sql = k, 0, ""
}

func (f *falhaNaConsulta) desarma() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sql
	f.sql = "desarmada"
	return s
}

// novoRoboPG: o robô com o PostgreSQL de verdade e uma máquina, e a falha que ele carrega.
func novoRoboPG(t *testing.T, canal string, opts ...api.Option) (*roboTeste, *store.Postgres, *falhaNaConsulta, []byte) {
	t.Helper()
	st := postgresDeTeste(t)
	ctx := t.Context()
	agora := time.Now().UTC()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", agora.Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	_, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: maqWin, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, Hash: "sha256:" + strings.Repeat("0", 64), CollectedAt: agora,
		OS: protocol.OSInfo{Family: "windows", Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO TESTE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	f := novoTGServidor(t)
	c, err := telegram.New("123456789:"+strings.Repeat("R", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: agora, Counts: map[string]int{"faltando": 1},
		Machines: []protocol.ComplianceStatus{{MachineID: maqWin, Hostname: "PC900001", OS: "Windows 11 Pro", State: "faltando", Reasons: []string{"1 correção"}, Pending: 1, PendingUnit: "atualizações", LastSeenAt: agora, EvaluatedAt: agora}}}}
	h := api.New(st, slog.New(slog.DiscardHandler), append([]api.Option{api.WithJobKey(priv), api.WithCompliance(src), api.WithPublicURL("https://patchd.exemplo.local:8443"),
		api.WithTelegram(&tgFalso{c: c, chat: canal}, chave, "", func(r func(context.Context) error) { run = r })}, opts...)...)
	r := &roboTeste{tgServidor: f, h: h, delta: -1}
	r.segredo = autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	if err := st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("ROBOROBOR2"), agora.Add(time.Minute), agora); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("ROBOROBOR2"), 81, "Ana", agora); err != nil {
		t.Fatal(err)
	}
	falha := &falhaNaConsulta{sql: "desarmada"}
	rctx, cancel := context.WithCancel(context.WithValue(context.Background(), chaveFalha{}, falha))
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	t.Cleanup(func() { cancel(); <-fim })
	return r, st, falha, chave
}

// botoesDe: os botões das mensagens: texto e callback_data.
func botoesDe(cs []tgChamada) [][2]string {
	var out [][2]string
	for _, c := range cs {
		kb, _ := c.P["reply_markup"].(map[string]any)
		linhas, _ := kb["inline_keyboard"].([]any)
		for _, l := range linhas {
			for _, b := range l.([]any) {
				m := b.(map[string]any)
				texto, _ := m["text"].(string)
				if d, _ := m["callback_data"].(string); d != "" {
					out = append(out, [2]string{texto, d})
				}
			}
		}
	}
	return out
}

// O robô com o banco falhando: cada comando, cada botão e cada confirmação, com cada consulta do
// caminho falhando uma vez. O robô sempre responde, nunca com o erro do banco, e nunca diz "não
// existe" ou "nada" por causa dele.
func TestRoboComOBancoFalhando(t *testing.T) {
	r, st, falha, chave := novoRoboPG(t, "", api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))
	ctx := t.Context()
	agora := time.Now().UTC()
	if err := st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityJobs, protocol.CapabilityTerminal, protocol.CapabilityTerminalAsk, protocol.CapabilityMessage,
		protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilityLockScreen, protocol.CapabilitySecurityFix, protocol.CapabilityShutdown}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Person: "Ana Souza", Account: `EXEMPLO\ana.souza`, Category: "outro", Text: "texto", CreatedAt: agora}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: maqWin, Account: `EXEMPLO\ana.souza`, AppID: "7zip", Action: "instalar", Version: "24.08"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddUserNotice(ctx, store.UserNotice{Text: "rede em manutenção", Level: "info", CreatedBy: "t", CreatedAt: agora, Until: agora.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	type passo struct {
		nome string
		faz  func() []tgChamada
	}
	var passos []passo
	vistos := map[string]bool{}
	var acoes [][2]string
	var visita func(cs []tgChamada, nivel int)
	visita = func(cs []tgChamada, nivel int) {
		for _, b := range botoesDe(cs) {
			if vistos[b[0]] {
				continue
			}
			vistos[b[0]] = true
			switch {
			case strings.HasPrefix(b[1], "m:"):
				passos = append(passos, passo{"[" + b[0] + "]", func() []tgChamada { return r.toca(t, b[1]) }})
				if nivel < 4 {
					visita(r.toca(t, b[1]), nivel+1)
				}
			case strings.HasPrefix(b[1], "a:"):
				acoes = append(acoes, b)
			}
		}
	}
	for _, c := range []string{"/resumo", "/pendencias", "/atendimentos", "/meus", "/pedido PC900001", "/maquina PC900001", "/maquina naoexiste", "/avisos", "/avisos anexo", "/seguranca", "/seguranca PC900001", "/diagnostico PC900001", "/ps Get-Date", "/fim", "/fichas", "/fichas PC900001", "/ajuda"} {
		passos = append(passos, passo{c, func() []tgChamada { return r.diz(t, c) }})
		visita(r.diz(t, c), 0)
	}
	total := 0
	confere := func(nome, sql string, cs []tgChamada) {
		t.Helper()
		total++
		txt := tgTexto(cs)
		if txt = strings.ReplaceAll(txt, "answerCallbackQuery: \n", ""); len(txt) < 40 { // o toque sem texto não é resposta
			t.Errorf("%s: ficou sem resposta (%q) quando falha %.90s", nome, txt, sql)
		}
		for _, ruim := range []string{"context canceled", "SQLSTATE", "failed to connect", "não está mais", "não existe", "Nenhum", "Nada esperando", "Nada em andamento"} {
			if strings.Contains(txt, ruim) {
				t.Errorf("%s: diz %q quando falha %.90s\n%s", nome, ruim, sql, txt)
			}
		}
		if strings.Contains(sql, "INSERT INTO telegram_job_watch") && (!strings.Contains(txt, "Não deu para guardar o aviso") || strings.Contains(txt, "viso aqui") || strings.Contains(txt, "chega aqui") || strings.Contains(txt, "resultado aqui")) {
			t.Errorf("%s: promete um aviso que não ficou guardado\n%s", nome, txt)
		}
	}
	for _, p := range passos {
		for k := 1; k < 60; k++ {
			falha.arma(k)
			cs := p.faz()
			sql := falha.desarma()
			if sql == "" {
				break
			}
			confere(p.nome, sql, cs)
		}
	}
	for _, b := range acoes {
		for k := 1; k < 60; k++ {
			r.segredo = autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
			cs := r.toca(t, b[1])
			if d := tgBotao(cs, "Confirmar"); d != "" {
				cs = r.toca(t, d)
			}
			if strings.Contains(tgTexto(cs), "escreva") {
				r.diz(t, "texto do teste, com o motivo")
			}
			falha.arma(k)
			cs = r.diz(t, codigoAgora(r.segredo, 0))
			sql := falha.desarma()
			if sql == "" {
				break
			}
			confere("{"+b[0]+"}", sql, cs)
			if k == 1 { // a conta não pôde ser conferida: a ação (e o texto) seguem esperando o código
				if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); strings.Contains(s, "Nada esperando") {
					t.Errorf("{%s}: a falha do banco perdeu a ação: %s", b[0], s)
				}
			}
		}
	}
	t.Logf("%d passos, %d ações, %d falhas", len(passos), len(acoes), total)
	if len(passos) < 18 || len(acoes) < 8 || total < 120 {
		t.Errorf("pouca coisa provada: %d passos, %d ações, %d falhas", len(passos), len(acoes), total)
	}
}

// Com o banco só de leitura (o disco cheio), o que o robô manda sozinho sai uma vez, e não a cada
// passada: o pedido de ajuda no canal, o resultado do job e o "ligou" no privado.
func TestRoboNaoRepeteComOBancoSoLeitura(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	r, st, falha, _ := novoRoboPG(t, "-1001234567890", api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))
	ctx := t.Context()
	agora := time.Now().UTC()
	falha.mu.Lock()
	falha.sempre = []string{"INSERT INTO notifications_sent", "DELETE FROM telegram_job_watch", "DELETE FROM telegram_return_watch"}
	falha.mu.Unlock()
	if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Person: "Ana Souza", Account: `EXEMPLO\ana.souza`, Category: "outro", Text: "texto", CreatedAt: agora}); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := jobs.GenerateKey()
	rec, err := jobs.Issue(ctx, st, priv, jobs.Request{MachineID: maqWin, Type: jobs.TypeRescan, TTL: time.Hour, By: "thyago"}, agora)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WatchTelegramJob(ctx, store.TelegramJobWatch{JobID: rec.ID, MachineID: maqWin, TelegramID: 81, CreatedAt: agora}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.CancelJob(ctx, rec.ID, "t"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := st.WatchReturn(ctx, store.TelegramReturnWatch{MachineID: maqWin, TelegramID: 81, CreatedAt: agora.Add(-time.Hour), ExpiresAt: agora.Add(time.Hour)}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	conta := func() map[string]int {
		s := tgTexto(r.todas())
		return map[string]int{"o pedido no canal": strings.Count(s, "Pedido de ajuda"), "o resultado do job": strings.Count(s, fmt.Sprintf("Job %d ·", rec.ID)), "o ligou": strings.Count(s, "ligou: fez contato")}
	}
	passa := func(n int) {
		for range n {
			r.diz(t, "/cancelar")
		}
	}
	passa(8)
	for o, n := range conta() {
		if n != 1 {
			t.Errorf("banco só de leitura: %s saiu %d vezes", o, n)
		}
	}
	falha.mu.Lock()
	falha.sempre = nil
	falha.mu.Unlock()
	passa(4)
	for o, n := range conta() {
		if n != 1 {
			t.Errorf("o banco voltou: %s saiu %d vezes", o, n)
		}
	}
	ws, err := st.TelegramJobWatches(ctx, 10)
	rs, err2 := st.ReturnWatches(ctx)
	if err != nil || err2 != nil || len(ws) != 0 || len(rs) != 0 {
		t.Errorf("os pedidos de aviso ficaram no banco: %v %v %v %v", ws, rs, err, err2)
	}
}

// O detalhe do computador e o resumo, com cada consulta falhando: ou saem inteiros, ou dizem o que faltou. A linha que some calada
// parece "está tudo certo", e uma delas é a que pede para conferir o serial porque outro computador tem o mesmo nome.
func TestRoboDizOQueNaoLeu(t *testing.T) {
	r, st, falha, _ := novoRoboPG(t, "")
	ctx := t.Context()
	agora := time.Now().UTC()
	const outro = "71ab20c4-0009"
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	_, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t2", agora.Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: outro, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, outro, protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, Hash: "sha256:" + strings.Repeat("1", 64), CollectedAt: agora,
		OS: protocol.OSInfo{Family: "windows", Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddMachineNote(ctx, store.MachineNote{MachineID: maqWin, Text: "fonte trocada", By: "ana.souza", At: agora}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SaveIsolation(ctx, store.Isolation{MachineID: maqWin, Reason: "suspeita", RequestedAt: agora, RequestedBy: "ana.souza", JobID: 1, Until: agora.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	total := 0
	for cmd, quer := range map[string][]string{"/maquina 92fc3b93-0003": {"Outro computador também tem este nome", "fonte trocada", "Isolamento da rede", "Situação: faltando"}, "/resumo": {"com pendências"}, "/seguranca": nil, "/seguranca 92fc3b93-0003": nil, "/pendencias": nil, "/avisos": nil, "/fichas": nil, "/registros": nil, "/diagnostico 92fc3b93-0003": nil, "/campanhas": nil, "/atendimentos": nil, "/meus": nil, "/quem ana": nil, "/pessoa ana": nil, "/sistemas": nil, "/erro 0x80070005": nil, "/ajuda": nil} {
		_ = r.diz(t, cmd) // o primeiro contato também grava o menu de comandos
		inteiro := tgTexto(r.diz(t, cmd))
		for _, q := range quer {
			if !strings.Contains(inteiro, q) {
				t.Fatalf("%s: sem %q\n%s", cmd, q, inteiro)
			}
		}
		for k := 1; k < 80; k++ {
			falha.arma(k)
			s := tgTexto(r.diz(t, cmd))
			sql := falha.desarma()
			if sql == "" {
				break
			}
			total++
			if s != inteiro && !strings.Contains(s, "Não deu para") && !strings.Contains(s, "Não consegui") && !strings.Contains(s, "Erro ao") {
				t.Errorf("%s: incompleto e calado quando falha %.90s\n%s", cmd, sql, s)
			}
		}
	}
	if total < 30 {
		t.Errorf("só %d falhas provadas", total)
	}
	t.Logf("%d falhas", total)
}
