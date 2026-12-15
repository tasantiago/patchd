package api_test

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/bundle"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// TestRoboCorrecaoEReinicio (docs/telegram.md, "Suporte pelo robô"): o painel libera um
// pacote de scripts para o plantão (exige o Run salvo); o robô lista só os liberados que
// servem ao sistema da máquina, pede confirmação e código e cria o job script com a
// configuração salva; tirado do plantão, some. O reinício só com reinício pendente, avisa
// das sessões ativas, cria o job reboot do painel e não repete o que está em aberto.
func TestRoboCorrecaoEReinicio(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("G", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("SUPSUPSUP2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("SUPSUPSUP2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	const id = "60ef97e4-0001"
	if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "sup",
		OS: protocol.OSInfo{ID: "windows", Family: "windows", Name: "Windows 11 Pro", Hostname: "nb-teste", Arch: "amd64"}}); err != nil {
		t.Fatal(err)
	}
	novo := func(nome, run string, sha string) int64 {
		t.Helper()
		b := store.ScriptBundle{Name: nome, SHA256: strings.Repeat(sha, 64), Size: 100, Note: "corrige a fila de impressão", UploadedBy: "ana",
			Files: []bundle.Entry{{Name: "corrigir.ps1", Size: 50}, {Name: "corrigir.sh", Size: 50}}, Entry: run}
		n, err := st.AddScriptBundle(ctx, b)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	fila := novo("corrige-fila", "corrigir.ps1", "a")
	semRun := novo("sem-run", "", "b")
	linux := novo("corrige-linux", "corrigir.sh", "c")
	_ = novo("nao-liberado", "corrigir.ps1", "d")
	libera := func(n int64, on string) string {
		return local(pagina(h, "POST", "/painel/scripts/"+strconv.FormatInt(n, 10)+"/plantao", sessaoAdmin, url.Values{"liberar": {on}}))
	}
	if l := libera(fila, "1"); !strings.HasSuffix(l, "plantao=1") {
		t.Fatalf("liberar: %s", l)
	}
	if l := libera(semRun, "1"); !strings.HasSuffix(l, "erro=plantao-sem-run") {
		t.Errorf("sem Run: %s", l)
	}
	if b, _, _ := st.ScriptBundle(ctx, semRun); b.OnCall {
		t.Error("liberou sem Run")
	}
	_ = libera(linux, "1")
	if r := pagina(h, "POST", "/painel/scripts/"+strconv.FormatInt(fila, 10)+"/plantao", sessaoTeste, url.Values{"liberar": {"1"}}); r.Code != 403 {
		t.Errorf("leitura liberando: %d", r.Code)
	}
	b := pagina(h, "GET", "/painel/scripts?bundle="+strconv.FormatInt(fila, 10), sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"liberado para o plantão", `action="/painel/scripts/` + strconv.FormatInt(fila, 10) + `/plantao"`, "Tirar do plantão"} {
		if !strings.Contains(b, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "script.plantao"}); len(ev) != 2 {
		t.Errorf("trilha do plantão: %+v", ev)
	}

	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	detalhe := func(upd int64) []string {
		t.Helper()
		bs := tgBotoes(f.passo(t, msgPriv(upd, upd, 81, "/maquina 60ef97e4")))
		if len(bs) != 3 {
			t.Fatalf("botões: %v", bs)
		}
		return bs
	}
	pede := func(upd int64, btn, quer string, delta int64) string {
		t.Helper()
		if cs := f.passo(t, botao(upd, 81, btn, 50, true)); !strings.Contains(tgTexto(cs), "Pedir como thyago?") || !strings.Contains(tgTexto(cs), quer) {
			t.Fatalf("confirmação:\n%s", tgTexto(cs))
		}
		f.passo(t, botao(upd+1, 81, "c:"+strings.TrimPrefix(btn, "a:"), 51, true))
		return tgTexto(f.passo(t, msgPriv(upd+2, upd+2, 81, codigoAgora(segredo, delta))))
	}

	// A correção: só o pacote liberado do Windows.
	bs := detalhe(1)
	cs := f.passo(t, botao(2, 81, bs[1], 40, true))
	lista := tgBotoes(cs)
	if txt := tgTexto(cs); !strings.Contains(txt, "Correções liberadas para nb-teste (1)") || len(lista) != 1 {
		t.Fatalf("lista de correções:\n%s %v", txt, lista)
	}
	if s := pede(3, lista[0], "Executar corrige-fila (corrigir.ps1) em nb-teste\ncorrige a fila de impressão", -1); !strings.Contains(s, "Pedido por thyago: job 1 (corrige-fila)") {
		t.Fatalf("correção:\n%s", s)
	}
	l, _ := st.Jobs(ctx, id, 10)
	if len(l) != 1 || l[0].Type != jobs.TypeScript || l[0].CreatedBy != "thyago" {
		t.Fatalf("job: %+v", l)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "script.executar"})
	if len(ev) != 1 || ev[0].Remote != "telegram" || ev[0].Target != "corrige-fila · corrigir.ps1" || !strings.Contains(ev[0].Detail, "job 1 · máquina "+id+" · via Telegram") {
		t.Errorf("trilha do script: %+v", ev)
	}
	// Tirado do plantão: some da lista.
	_ = libera(fila, "0")
	bs = detalhe(6)
	if s := tgTexto(f.passo(t, botao(7, 81, bs[1], 41, true))); !strings.Contains(s, "Nenhum pacote de correção liberado para o plantão serve a nb-teste") {
		t.Errorf("sem pacote:\n%s", s)
	}

	// O reinício: sem reinício pendente, nada.
	if s := tgTexto(f.passo(t, botao(8, 81, bs[2], 42, true))); !strings.Contains(s, "não mostra reinício pendente") {
		t.Errorf("sem pendência:\n%s", s)
	}
	sim := true
	_ = st.SaveScan(ctx, id, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, Reboot: &protocol.RebootStatus{Pending: &sim}})
	_ = st.SaveHostState(ctx, id, &protocol.MachineState{Users: []protocol.LoggedUser{{Account: `EXEMPLO\ana.souza`, Session: protocol.SessionConsole, Active: true}}}, "192.0.2.1")
	bs = detalhe(9)
	cs = f.passo(t, botao(10, 81, bs[2], 43, true))
	lista = tgBotoes(cs)
	if txt := tgTexto(cs); !strings.Contains(txt, "Reinício pendente em nb-teste") || !strings.Contains(txt, "Atenção: 1 sessão(ões) ativa(s)") || len(lista) != 2 {
		t.Fatalf("reinício:\n%s %v", txt, lista)
	}
	if s := pede(11, lista[1], "com aviso de 15 min\nAtenção: 1 sessão", 0); !strings.Contains(s, "Reinício pedido por thyago: job 2") {
		t.Fatalf("reiniciar:\n%s", s)
	}
	if s := pede(14, lista[0], "aviso de 5 min", 1); !strings.Contains(s, "Já existe um reinício em aberto para esta máquina (job 2)") {
		t.Errorf("segundo reinício:\n%s", s)
	}
	l, _ = st.Jobs(ctx, id, 10)
	if len(l) != 2 || l[0].Type != jobs.TypeReboot {
		t.Errorf("jobs: %+v", l)
	}
	ev, _ = st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "aviso 15 min · sessões ativas 1 · via Telegram") {
		t.Errorf("trilha do reinício: %+v", ev)
	}
}
