package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// TestRoboTerminalComPermissao (docs/terminal.md, "Pelo Telegram, com a permissão do
// usuário"): o detalhe da máquina com o agente que pergunta tem o botão Terminal; o motivo
// (curto é recusado) e o código pedem a permissão (job terminal-pergunta, auditado antes);
// com o sim de quem está na máquina, o robô avisa no privado; /ps vira o job comando com a
// permissão dentro, a saída volta no privado; /fim encerra. Com o não, o aviso é de recusa e
// nenhum comando sai. Máquina com o agente anterior: sem o botão.
// terminalRobo: o servidor com o terminal ligado, o robô vinculado e uma máquina (familia:
// windows ou linux) cujo agente anuncia o terminal e a pergunta.
type terminalRobo struct {
	f        *tgServidor
	st       *store.Memory
	segredo  []byte
	maq      protocol.EnrollResponse
	pega     func() []jobs.Job
	responde func(id int64, r protocol.JobResult)
	espera   func(quer string) string
	run      func(context.Context) error
}

func novoTerminalRobo(t *testing.T, familia, host string) *terminalRobo {
	t.Helper()
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("L", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.TerminalKey, Group: "Agentes", Label: "Terminal", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.TerminalKey: "1"}, "admin")
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithSettings(params),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("TERTERTER2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("TERTERTER2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	// A máquina: um agente do Windows que anuncia o terminal e a pergunta.
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	if _, err := st.SaveInventory(ctx, maq.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "term",
		OS: protocol.OSInfo{ID: familia, Family: familia, Name: familia, Hostname: host, Arch: "amd64"}}); err != nil {
		t.Fatal(err)
	}
	cli := agent.NewClient(srv.URL, maq.Credential, "v-teste")
	cli.Capabilities = append(cli.Capabilities, protocol.CapabilityTerminal, protocol.CapabilityTerminalAsk)
	if _, err := cli.CheckIn(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	pega := func() []jobs.Job { // o agente pega os jobs no check-in
		t.Helper()
		resp, err := cli.CheckIn(ctx, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []jobs.Job
		for _, env := range resp.Jobs {
			var j jobs.Job
			if err := json.Unmarshal([]byte(env.Payload), &j); err != nil {
				t.Fatal(err)
			}
			out = append(out, j)
		}
		return out
	}
	responde := func(id int64, r protocol.JobResult) {
		t.Helper()
		r.FinishedAt = time.Now().UTC()
		if _, err := cli.SendJobResult(ctx, id, r); err != nil {
			t.Fatal(err)
		}
	}
	// A mensagem que o robô mandou (pela passada acordada pelo servidor, fora dos passos).
	espera := func(quer string) string {
		t.Helper()
		for range 500 {
			for _, ch := range f.todas() {
				if s, _ := ch.P["text"].(string); ch.Metodo == "sendMessage" && strings.Contains(s, quer) {
					return s
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("o robô não mandou %q:\n%s", quer, tgTexto(f.todas()))
		return ""
	}

	return &terminalRobo{f: f, st: st, segredo: segredo, maq: maq, pega: pega, responde: responde, espera: espera, run: run}
}

func TestRoboTerminalComPermissao(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	tr := novoTerminalRobo(t, "windows", "nb-teste")
	f, st, segredo, maq, pega, responde, espera, run := tr.f, tr.st, tr.segredo, tr.maq, tr.pega, tr.responde, tr.espera, tr.run
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	// A máquina do ambiente (sem o agente que pergunta): sem o botão.
	if bs := tgBotoes(f.passo(t, msgPriv(1, 1, 81, "/maquina 60ef97e4"))); len(bs) != 3 {
		t.Errorf("máquina sem a pergunta com botão de terminal: %v", bs)
	}
	// Antes de pedir: nenhum terminal.
	if s := tgTexto(f.passo(t, msgPriv(2, 2, 81, "/ps Get-Service"))); !strings.Contains(s, "Nenhum terminal aberto") {
		t.Errorf("sem terminal:\n%s", s)
	}
	pede := func(upd int64, delta int64) string {
		t.Helper()
		bs := tgBotoes(f.passo(t, msgPriv(upd, upd, 81, "/maquina "+maq.MachineID[:8])))
		if len(bs) != 4 {
			t.Fatalf("botões: %v", bs)
		}
		if s := tgTexto(f.passo(t, botao(upd+1, 81, bs[3], 60, true))); !strings.Contains(s, "Terminal em nb-teste") || !strings.Contains(s, "Escreva o motivo") {
			t.Fatalf("pede o motivo:\n%s", s)
		}
		if s := tgTexto(f.passo(t, msgPriv(upd+2, upd+2, 81, "curto"))); !strings.Contains(s, "O motivo tem de 10 a 200 caracteres") {
			t.Fatalf("motivo curto:\n%s", s)
		}
		if s := tgTexto(f.passo(t, msgPriv(upd+3, upd+3, 81, "impressora parou, chamado 1234"))); !strings.Contains(s, "Motivo: impressora parou, chamado 1234") {
			t.Fatalf("depois do motivo:\n%s", s)
		}
		return tgTexto(f.passo(t, msgPriv(upd+4, upd+4, 81, codigoAgora(segredo, delta))))
	}

	// 1. Pedir: o job terminal-pergunta sai, com quem e o motivo; a trilha grava antes.
	if s := pede(3, -1); !strings.Contains(s, "Pedido enviado (job 1)") {
		t.Fatalf("pedido:\n%s", s)
	}
	js := pega()
	if len(js) != 1 || js[0].Type != jobs.TypeTerminalAsk {
		t.Fatalf("jobs: %+v", js)
	}
	ask, err := jobs.ParseTerminalAskParams(js[0].Params)
	if err != nil || ask.By != "thyago" || ask.Reason != "impressora parou, chamado 1234" || time.Until(ask.Until) > jobs.TerminalAskFor {
		t.Fatalf("pedido: %+v %v", ask, err)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "terminal.pedir"}); len(ev) != 1 || ev[0].Remote != "telegram" {
		t.Errorf("trilha do pedido: %+v", ev)
	}
	// 2. Quem está na máquina permite: o robô avisa e a sessão abre.
	responde(js[0].ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: `permitido por EXEMPLO\ana.souza até ` + ask.Until.Format(time.RFC3339)})
	if s := espera("🔓 Terminal em nb-teste"); !strings.Contains(s, "aberto até") || !strings.Contains(s, `(permitido por EXEMPLO\ana.souza).`) || !strings.Contains(s, "/ps COMANDO") {
		t.Errorf("aviso de permitido:\n%s", s)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "terminal.abrir"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "via Telegram") {
		t.Errorf("trilha da abertura: %+v", ev)
	}
	// 3. /ps: o job comando com a permissão dentro; a saída volta no privado.
	if s := tgTexto(f.passo(t, msgPriv(10, 10, 81, "/ps Get-Service spooler"))); !strings.Contains(s, "▶️ Job 2 enviado (PowerShell") {
		t.Fatalf("/ps:\n%s", s)
	}
	js = pega()
	if len(js) != 1 || js[0].Type != jobs.TypeCommand {
		t.Fatalf("jobs: %+v", js)
	}
	cp, err := jobs.ParseCommandParams(js[0].Params)
	if err != nil || cp.Consent != ask.Session || cp.Shell != jobs.ShellPowerShell || cp.Command != "Get-Service spooler" {
		t.Fatalf("comando: %+v %v", cp, err)
	}
	zero := 0
	responde(js[0].ID, protocol.JobResult{Status: protocol.JobResultOK, ExitCode: &zero, Output: "Status   Name\nRunning  Spooler\n", Detail: "código de saída 0 em 1s"})
	if s := espera("Job 2 em nb-teste"); !strings.Contains(s, "✅ Job 2 em nb-teste (127.0.0.1) · código de saída 0") || !strings.Contains(s, "PowerShell> Get-Service spooler") ||
		!strings.Contains(s, "Running  Spooler") {
		t.Errorf("saída:\n%s", s)
	}
	if l, _ := st.TerminalCommands(ctx, store.TerminalFilter{MachineID: maq.MachineID}); len(l) != 1 || l[0].Remote != "telegram" || l[0].Output == "" {
		t.Errorf("registro do terminal: %+v", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "terminal.comando"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "via Telegram · Get-Service spooler") {
		t.Errorf("trilha do comando: %+v", ev)
	}
	// 4. /fim: encerra; o comando seguinte não sai.
	if s := tgTexto(f.passo(t, msgPriv(11, 11, 81, "/fim"))); !strings.Contains(s, "Terminal encerrado") {
		t.Errorf("/fim:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(12, 12, 81, "/cmd dir"))); !strings.Contains(s, "Nenhum terminal aberto") {
		t.Errorf("depois do /fim:\n%s", s)
	}

	// 5. Pedir de novo: quem está na máquina não permite. Nada abre.
	if s := pede(13, 0); !strings.Contains(s, "Pedido enviado (job 3)") {
		t.Fatalf("segundo pedido:\n%s", s)
	}
	js = pega()
	responde(js[0].ID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: `não permitido por EXEMPLO\ana.souza (recusou ou não respondeu)`})
	if s := espera("🔒 Terminal em nb-teste"); !strings.Contains(s, `não permitido: não permitido por EXEMPLO\ana.souza`) {
		t.Errorf("aviso de recusa:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(20, 20, 81, "/ps whoami"))); !strings.Contains(s, "Nenhum terminal aberto") {
		t.Errorf("depois do não:\n%s", s)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "terminal.negado"}); len(ev) != 1 {
		t.Errorf("trilha da recusa: %+v", ev)
	}
}

// No Linux (e no macOS): o mesmo pedido, e o bash pelo /sh; /ps é recusado (a máquina não tem
// PowerShell) sem criar job.
func TestRoboTerminalNoLinux(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	tr := novoTerminalRobo(t, "linux", "srv-teste")
	f := tr.f
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- tr.run(rctx) }()
	defer func() { cancel(); <-fim }()

	bs := tgBotoes(f.passo(t, msgPriv(1, 1, 81, "/maquina "+tr.maq.MachineID[:8])))
	if len(bs) != 4 {
		t.Fatalf("botões: %v", bs)
	}
	f.passo(t, botao(2, 81, bs[3], 60, true))
	f.passo(t, msgPriv(3, 3, 81, "o disco encheu, chamado 4321"))
	if s := tgTexto(f.passo(t, msgPriv(4, 4, 81, codigoAgora(tr.segredo, 0)))); !strings.Contains(s, "Pedido enviado (job 1)") {
		t.Fatalf("pedido:\n%s", s)
	}
	js := tr.pega()
	tr.responde(js[0].ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "permitido por ana.souza até 2026-12-16T03:00:00Z"})
	if s := tr.espera("🔓 Terminal em srv-teste"); !strings.Contains(s, "/sh COMANDO roda no bash") || strings.Contains(s, "/ps") ||
		!strings.Contains(s, "(permitido por ana.souza).") {
		t.Errorf("aviso:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(5, 5, 81, "/ps Get-Service"))); !strings.Contains(s, "Esta máquina não tem esse interpretador. /sh COMANDO roda no bash.") {
		t.Errorf("/ps no Linux:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(6, 6, 81, "/sh df -h /"))); !strings.Contains(s, "▶️ Job 2 enviado (bash") {
		t.Fatalf("/sh:\n%s", s)
	}
	js = tr.pega()
	cp, err := jobs.ParseCommandParams(js[0].Params)
	if err != nil || cp.Shell != jobs.ShellBash || cp.Command != "df -h /" || cp.Consent == "" {
		t.Fatalf("comando: %+v %v", cp, err)
	}
	if l, _ := tr.st.Jobs(ctx, tr.maq.MachineID, 10); len(l) != 2 {
		t.Errorf("o /ps recusado criou job: %d", len(l))
	}
}
