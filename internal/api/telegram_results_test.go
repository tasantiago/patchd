package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/telegram"
)

// envios: as mensagens mandadas a uma conversa.
func envios(cs []tgChamada, chat string) []string {
	var out []string
	for _, c := range cs {
		if c.Metodo == "sendMessage" && c.P["chat_id"] == chat {
			out = append(out, c.P["text"].(string))
			if h, ok := c.P["html"].(string); ok {
				out[len(out)-1] += "\n" + h // o link do painel fica no HTML
			}
		}
	}
	return out
}

// TestRoboResultadoNoPrivado (docs/telegram.md, "Suporte pelo robô"): o job pedido pelo
// robô avisa o resultado na conversa privada de quem pediu, uma vez, quando chega a um
// estado final; com o vínculo desfeito, nada vai e a espera some.
func TestRoboResultadoNoPrivado(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("H", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	_, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithPublicURL("https://patchd.exemplo.local:8443"),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("RESRESRES2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("RESRESRES2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	busca := func(upd, delta int64) string {
		t.Helper()
		bs := tgBotoes(f.passo(t, msgPriv(upd, upd, 81, "/maquina 60ef97e4")))
		f.passo(t, botao(upd+1, 81, bs[0], 50, true))
		f.passo(t, botao(upd+2, 81, "c:"+strings.TrimPrefix(bs[0], "a:"), 51, true))
		return tgTexto(f.passo(t, msgPriv(upd+3, upd+3, 81, codigoAgora(segredo, delta))))
	}
	if s := busca(1, -1); !strings.Contains(s, "job 1") || !strings.Contains(s, "aviso aqui quando terminar") {
		t.Fatalf("busca:\n%s", s)
	}
	// Em aberto: nada.
	if m := envios(f.passo(t, msgPriv(5, 5, 81, "/ajuda")), "81"); len(m) != 1 {
		t.Errorf("só a ajuda: %q", m)
	}
	if ok, err := st.FinishJob(ctx, 1, jobs.StateDone, "busca feita: 3 pendências", time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	m := envios(f.passo(t, msgPriv(6, 6, 81, "/ajuda")), "81")
	var res string
	for _, x := range m {
		if strings.Contains(x, "Job 1") {
			res = x
		}
	}
	for _, quer := range []string{"✅ Job 1 · buscar atualizações", "🖥 vm: concluído", "busca feita: 3 pendências",
		`<a href="https://patchd.exemplo.local:8443/painel/maquinas/60ef97e4-0001?aba=tarefas">Ver no painel</a>`} {
		if !strings.Contains(res, quer) {
			t.Errorf("resultado sem %q:\n%q", quer, m)
		}
	}
	// Uma vez só.
	if m := envios(f.passo(t, msgPriv(7, 7, 81, "/ajuda")), "81"); len(m) != 1 {
		t.Errorf("resultado repetido: %q", m)
	}

	// Adiado: o aviso de atenção, com o que o agente vai fazer.
	if s := busca(20, 0); !strings.Contains(s, "job 2") {
		t.Fatalf("segunda busca:\n%s", s)
	}
	_, _ = st.FinishJob(ctx, 2, jobs.StatePostponed, "", time.Now())
	m = envios(f.passo(t, msgPriv(24, 24, 81, "/ajuda")), "81")
	if len(m) != 2 || !strings.Contains(strings.Join(m, "\n"), "⚠️ Job 2 · buscar atualizações\n🖥 vm: adiado\nO agente vai tentar de novo") {
		t.Errorf("adiado: %q", m)
	}

	// Vínculo desfeito antes do fim: nada vai, e a espera some.
	if s := busca(8, 1); !strings.Contains(s, "job 3") {
		t.Fatalf("terceira busca:\n%s", s)
	}
	if ok, err := st.DeleteTelegramLink(ctx, panel.SourceAD, "thyago"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	_, _ = st.FinishJob(ctx, 3, jobs.StateFailed, "erro", time.Now())
	if m := envios(f.passo(t, msgPriv(12, 12, 81, "/ajuda")), "81"); len(m) != 1 || strings.Contains(m[0], "Job 3") {
		t.Errorf("sem vínculo: %q", m)
	}
	if l, _ := st.TelegramJobWatches(ctx, 10); len(l) != 0 {
		t.Errorf("esperas: %+v", l)
	}
}
