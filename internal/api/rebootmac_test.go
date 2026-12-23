package api_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// macParaReiniciar põe um Mac no parque; caps é o que o agente dele anuncia.
func macParaReiniciar(t *testing.T, st *store.Memory, id string, cifrado bool, caps ...string) {
	t.Helper()
	ctx, agora := context.Background(), time.Now().UTC()
	if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "mac", OS: protocol.OSInfo{ID: "macos", Family: "darwin", Name: "macOS", Version: "26.7.3", Hostname: "mac-ana"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CheckInAll(ctx, id, store.Checkin{AgentVersion: "v0.90.0", Capabilities: caps, At: agora, State: &protocol.MachineState{CollectedAt: agora,
		Users: []protocol.LoggedUser{{Account: "ana.souza", Session: protocol.SessionConsole, Active: true}}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePosture(ctx, store.MachinePosture{MachineID: id, Data: protocol.Posture{OS: "macos", Volumes: []protocol.PostureVolume{{Mount: "/", System: true, Encrypted: &cifrado}}}, SeenAt: agora}, nil); err != nil {
		t.Fatal(err)
	}
}

// docs/macos.md: num Mac, o reinício vai quando a TI pede, sem o sinal de pendente; a página diz o que acontece com o que
// está aberto e com o FileVault.
func TestReiniciarOMacPeloPainel(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const id = "60ef97e4-0001"
	const maq = "/painel/maquinas/" + id
	tela := func() string { return pagina(h, "GET", maq+"?aba=pendencias", sessaoAdmin, nil).Body.String() }
	pede := func(form url.Values) string {
		return local(pagina(h, "POST", maq+"/reiniciar", sessaoAdmin, form))
	}

	// O agente anterior não reinicia: sem botão, e o pedido é recusado.
	macParaReiniciar(t, st, id, true)
	if b := tela(); strings.Contains(b, "Reiniciar com aviso") {
		t.Error("agente anterior, com botão")
	}
	if l := pede(url.Values{"aviso": {"15"}, "quando": {"agora"}, "ciente": {"1"}}); l != maq+"?erro=sem-reinicio" {
		t.Errorf("agente anterior: %s", l)
	}

	macParaReiniciar(t, st, id, true, protocol.CapabilityMacRestart)
	b := tela()
	for _, x := range []string{"Reiniciar com aviso", "o reinício é cancelado, e o resultado diz qual foi", "O FileVault está ligado:", `name="forcar" value="1"> reiniciar mesmo com algo por salvar, e mesmo sem ninguém para digitar a senha`} {
		if !strings.Contains(b, x) {
			t.Errorf("faltou %q", x)
		}
	}
	if strings.Contains(b, "A última busca mostra reinício pendente") {
		t.Error("disse que há um reinício pendente, e o macOS não diz")
	}
	macParaReiniciar(t, st, id, false, protocol.CapabilityMacRestart)
	if b := tela(); strings.Contains(b, "FileVault está ligado") || !strings.Contains(b, "reiniciar mesmo com algo por salvar</label>") {
		t.Error("com o FileVault desligado, falou dele")
	}

	// Com gente na tela, pede a confirmação, como nos outros sistemas.
	if l := pede(url.Values{"aviso": {"15"}, "quando": {"agora"}}); l != maq+"?erro=reinicio-usuarios&n=1" {
		t.Errorf("sem confirmar: %s", l)
	}
	confere := func(want jobs.RebootParams, detalhe string) {
		t.Helper()
		env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
		if len(env) != 1 {
			t.Fatalf("jobs: %d", len(env))
		}
		j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
		if p, _ := jobs.ParseRebootParams(j.Params); err != nil || j.Type != jobs.TypeReboot || p != want {
			t.Errorf("job: %s %v, quero %+v", j.Params, err, want)
		}
		if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar", Limit: 1}); len(ev) == 0 || !strings.HasSuffix(ev[0].Detail, detalhe) {
			t.Errorf("trilha: %+v", ev)
		}
		_, _ = st.FinishJob(ctx, j.ID, jobs.StateDone, "ok", time.Now().UTC())
	}
	if l := pede(url.Values{"aviso": {"15"}, "quando": {"agora"}, "ciente": {"1"}}); !strings.HasPrefix(l, maq+"?criado=1&job=") {
		t.Fatalf("pedir: %s", l)
	}
	confere(jobs.RebootParams{DelayMinutes: 15, Asked: true}, "sessões ativas 1")
	if l := pede(url.Values{"aviso": {"5"}, "quando": {"agora"}, "ciente": {"1"}, "forcar": {"1"}}); !strings.HasPrefix(l, maq+"?criado=1&job=") {
		t.Fatalf("forçar: %s", l)
	}
	confere(jobs.RebootParams{DelayMinutes: 5, Asked: true, Force: true}, "sessões ativas 1 · mesmo com algo por salvar")
}

// Nos outros sistemas, "forçar" não existe: o job sai como sempre saiu, para os agentes que recusam campos novos.
func TestForcarSoExisteNoMac(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx, sim := context.Background(), true
	const id = "60ef97e4-0001"
	_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "h2", OS: protocol.OSInfo{Family: "linux", Hostname: "vm"}})
	_ = st.SaveScan(ctx, id, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, Reboot: &protocol.RebootStatus{Pending: &sim}})
	pagina(h, "POST", "/painel/maquinas/"+id+"/reiniciar", sessaoAdmin, url.Values{"aviso": {"15"}, "quando": {"agora"}, "forcar": {"1"}})
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs: %d", len(env))
	}
	j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
	if err != nil || string(j.Params) != `{"delay_minutes":15}` {
		t.Errorf("job: %s %v", j.Params, err)
	}
}

func TestRoboReiniciaOMac(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("G", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	pub, priv, _ := jobs.GenerateKey()
	_, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("SUPSUPSUP2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("SUPSUPSUP2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	const id = "60ef97e4-0001"
	macParaReiniciar(t, st, id, false, protocol.CapabilityMacRestart)
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	cs := f.passo(t, msgPriv(1, 1, 81, "/maquina 60ef97e4"))
	reiniciar := ""
	for _, c := range cs {
		kb, _ := c.P["reply_markup"].(map[string]any)
		linhas, _ := kb["inline_keyboard"].([]any)
		for _, l := range linhas {
			for _, b := range l.([]any) {
				if m := b.(map[string]any); strings.Contains(m["text"].(string), "Reiniciar") {
					reiniciar = m["callback_data"].(string)
				}
			}
		}
	}
	if reiniciar == "" {
		t.Fatalf("sem o botão de reiniciar:\n%s", tgTexto(cs))
	}
	cs = f.passo(t, botao(2, 81, reiniciar, 40, true))
	lista := tgBotoes(cs)
	if txt := tgTexto(cs); !strings.Contains(txt, "Reiniciar o Mac mac-ana") || !strings.Contains(txt, "se algo ficar por salvar, o Mac não reinicia") || len(lista) != 2 {
		t.Fatalf("reinício:\n%s %v", txt, lista)
	}
	f.passo(t, botao(3, 81, lista[1], 50, true))
	f.passo(t, botao(4, 81, "c:"+strings.TrimPrefix(lista[1], "a:"), 51, true))
	if s := tgTexto(f.passo(t, msgPriv(5, 5, 81, codigoAgora(segredo, 0)))); !strings.Contains(s, "Reinício pedido por thyago: job 1") {
		t.Fatalf("reiniciar:\n%s", s)
	}
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
	if p, _ := jobs.ParseRebootParams(j.Params); err != nil || p != (jobs.RebootParams{DelayMinutes: 15, Asked: true}) {
		t.Errorf("job: %s %v", j.Params, err)
	}
}
