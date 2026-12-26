package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// TestRoboMaquina (docs/telegram.md, "Suporte pelo robô"): /maquina acha pelo começo do ID
// e mostra a situação; com vários resultados, a lista com os botões; a busca de atualizações
// pede confirmação e o código, cria o job rescan como o painel (uma vez só) e vai para a trilha;
// sem vínculo, nada.
func TestRoboMaquina(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("E", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	_, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithPublicURL("https://patchd.exemplo.local:8443"),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("MAQMAQMAQ2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("MAQMAQMAQ2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	// Sem vínculo: nada.
	if cs := f.passo(t, msgPriv(1, 1, 999, "/maquina vm")); !strings.Contains(tgTexto(cs), "não está vinculado") {
		t.Errorf("sem vínculo:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, msgPriv(2, 2, 81, "/maquina")); !strings.Contains(tgTexto(cs), "Use /maquina nome") {
		t.Errorf("sem texto:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, msgPriv(3, 3, 81, "/maquina inexistente-xyz")); !strings.Contains(tgTexto(cs), "Nenhuma máquina com inexistente-xyz") {
		t.Errorf("nenhuma:\n%s", tgTexto(cs))
	}
	// As duas "vm": a lista; o botão mostra o detalhe.
	cs := f.passo(t, msgPriv(4, 4, 81, "/maquina vm"))
	bs := tgBotoes(cs)
	if !strings.Contains(tgTexto(cs), "2 máquina(s) com vm") || len(bs) != 2 || !strings.HasPrefix(bs[0], "m:") {
		t.Fatalf("lista:\n%s %v", tgTexto(cs), bs)
	}
	if cs := f.passo(t, botao(5, 81, bs[0], 40, true)); !strings.Contains(tgTexto(cs), "🖥 vm") {
		t.Errorf("detalhe pelo botão:\n%s", tgTexto(cs))
	}
	// Pelo começo do ID: o detalhe direto, com a situação e o link do painel.
	cs = f.passo(t, msgPriv(6, 6, 81, "/maquina 60ef97e4"))
	txt := tgTexto(cs)
	if !strings.Contains(tgHTML(cs), `🔗 <a href="https://patchd.exemplo.local:8443/painel/maquinas/60ef97e4-0001">Abrir no painel</a>`) {
		t.Errorf("sem o link do painel:\n%s", tgHTML(cs))
	}
	for _, quer := range []string{"🖥 vm", "60ef97e4", "Situação: faltando atualizações · 1 pacotes, 1 com exploração conhecida", "⚠️ Outro computador também tem este nome: "} {
		if !strings.Contains(txt, quer) {
			t.Errorf("detalhe sem %q:\n%s", quer, txt)
		}
	}
	bs = tgBotoes(cs)
	if len(bs) != 6 || !strings.HasPrefix(bs[0], "a:") {
		t.Fatalf("botões (busca, correção, reinício, anotar, perdido, resumo): %v", bs)
	}
	tok := strings.TrimPrefix(bs[0], "a:")
	pede := func(upd int64, delta int64) string {
		t.Helper()
		if cs := f.passo(t, botao(upd, 81, "a:"+tok, 50, true)); !strings.Contains(tgTexto(cs), "Buscar atualizações agora em vm") {
			t.Fatalf("confirmação:\n%s", tgTexto(cs))
		}
		f.passo(t, botao(upd+1, 81, "c:"+tok, 51, true))
		return tgTexto(f.passo(t, msgPriv(upd+2, upd+2, 81, codigoAgora(segredo, delta))))
	}
	if s := pede(7, 0); !strings.Contains(s, "Busca pedida por thyago: job 1") {
		t.Fatalf("busca:\n%s", s)
	}
	l, _ := st.Jobs(ctx, "60ef97e4-0001", 10)
	if len(l) != 1 || l[0].Type != jobs.TypeRescan || l[0].CreatedBy != "thyago" {
		t.Fatalf("job: %+v", l)
	}
	if s := pede(10, 1); !strings.Contains(s, "Já existe uma busca em aberto para esta máquina (job 1)") {
		t.Errorf("segunda busca:\n%s", s)
	}
	if l, _ := st.Jobs(ctx, "60ef97e4-0001", 10); len(l) != 1 {
		t.Errorf("job repetido: %d", len(l))
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar"})
	if len(ev) != 1 || ev[0].Remote != "telegram" || !strings.Contains(ev[0].Detail, "via Telegram") || ev[0].Target != "60ef97e4-0001" {
		t.Errorf("trilha: %+v", ev)
	}
	// Código errado e cancelar num pedido de job: o texto fala em pedir, não em aprovar.
	if s := pede(13, 7); !strings.Contains(s, "Código errado. Nada foi pedido; envie o código de novo") {
		t.Errorf("código errado:\n%s", s)
	}
	// O erro foi só no código: a ação continua esperando, sem tocar no botão de novo.
	if s := tgTexto(f.passo(t, msgPriv(40, 40, 81, codigoAgora(segredo, 1)))); !strings.Contains(s, "já foi usado") {
		t.Errorf("código repetido depois do errado:\n%s", s)
	}
	f.passo(t, botao(16, 81, "a:"+tok, 52, true))
	if s := tgTexto(f.passo(t, botao(17, 81, "x:"+tok, 53, true))); !strings.Contains(s, "Cancelado: nada foi pedido.") {
		t.Errorf("cancelar:\n%s", s)
	}
}
