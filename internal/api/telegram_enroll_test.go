package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O canal diz quem não consegue se registrar, com o botão que renova o token: na conversa privada, com o código do autenticador. O computador que
// esperava entra com o mesmo token. O /registros mostra a mesma coisa a quem pergunta.
func TestRoboRenovaOToken(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("K", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	h, st, log := ambientePaginas(t, api.WithSettings(parametrosFixos{}), api.WithPublicURL("https://patchd.exemplo.local:8443"),
		api.WithTelegram(&tgFalso{c: c, chat: "@alertas_exemplo"}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("RENRENREN2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("RENRENREN2"), 91, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	tok, id := criaToken(t, st, "GPO dos laboratórios", time.Now().Add(-time.Hour), 30)
	for _, antes := range []time.Duration{20 * time.Minute, 0} { // tenta de 5 em 5 minutos
		if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "so:guid-lab-1", TokenID: id, Reason: identity.RefusedExpired, Hostname: "LAB-01",
			OSFamily: "windows", Address: "192.0.2.10", LastAt: time.Now().Add(-antes)}); err != nil {
			t.Fatal(err)
		}
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	f.passo(t, msgPriv(1, 1, 91, "/ajuda"))
	var aviso *tgChamada
	for _, x := range f.todas() {
		if s := tgTexto([]tgChamada{x}); strings.Contains(s, "não consegue se registrar") && x.P["chat_id"] == "@alertas_exemplo" {
			aviso = &x
		}
	}
	if aviso == nil {
		t.Fatalf("o canal não avisou:\n%s", tgTexto(f.todas()))
	}
	s := tgTexto([]tgChamada{*aviso})
	for _, tr := range []string{"🔑 1 computador não consegue se registrar", "O token 1 (GPO dos laboratórios) venceu em ", "1 computador tenta se registrar com ele", "- LAB-01 · Windows · 192.0.2.10", "Renove o token em Configuração › Agente"} {
		if !strings.Contains(s, tr) {
			t.Errorf("o aviso: faltou %q em\n%s", tr, s)
		}
	}
	if !strings.Contains(tgHTML([]tgChamada{*aviso}), `https://patchd.exemplo.local:8443/painel/configuracao?aba=agente#recusados`) {
		t.Error("o link do painel")
	}
	bs := tgBotoes([]tgChamada{*aviso})
	if len(bs) != 1 || !strings.HasPrefix(bs[0], "a:") {
		t.Fatalf("o botão: %v", bs)
	}

	// Do canal, a confirmação vai para a conversa privada; nada muda antes do código.
	cs := f.passo(t, botao(2, 91, bs[0], 50, false))
	conf := tgBotoes(cs)
	if s := tgTexto(cs); len(conf) != 2 || !strings.Contains(s, "Token 1 · GPO dos laboratórios") || !strings.Contains(s, "Vale por mais 30 dias, para mais 30 computadores. O instalador continua o mesmo.") ||
		!strings.Contains(s, "Renovar como thyago?") {
		t.Fatalf("a confirmação: %v\n%s", conf, s)
	}
	if rc := tentaRegistrar(t, h, tok, "LAB-01", "guid-lab-1"); rc != http.StatusUnauthorized {
		t.Fatalf("antes do código: %d", rc)
	}
	f.passo(t, botao(3, 91, conf[0], 51, true))
	if s := tgTexto(f.passo(t, msgPriv(4, 4, 91, "000000"))); !strings.Contains(s, "Código errado. Nada foi renovado") {
		t.Errorf("código errado:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(5, 5, 91, codigoAgora(segredo, 0)))); !strings.Contains(s, "✅ Renovado por thyago. Vale até ") || !strings.Contains(s, "entra sozinho em até 5 minutos") {
		t.Fatalf("renovado:\n%s", s)
	}
	if rc := tentaRegistrar(t, h, tok, "LAB-01", "guid-lab-1"); rc != http.StatusCreated {
		t.Fatalf("o mesmo token, renovado: %d", rc)
	}
	ev, err := st.AuditEvents(ctx, store.AuditFilter{Action: "token.renovar"})
	if err != nil || len(ev) != 1 || ev[0].Remote != "telegram" || ev[0].Target != "token 1" || !strings.HasPrefix(ev[0].Detail, "mais 30 computador(es), validade: ") || !strings.HasSuffix(ev[0].Detail, " · via Telegram") {
		t.Errorf("a trilha: %+v %v", ev, err)
	}
	if strings.Contains(log.String(), tok) {
		t.Error("o token no log")
	}

	// /registros: ninguém esperando; depois, um token revogado, sem botão, e um desconhecido.
	if s := tgTexto(f.passo(t, msgPriv(6, 6, 91, "/registros"))); !strings.Contains(s, "Todo computador que tentou se registrar conseguiu") {
		t.Errorf("sem ninguém:\n%s", s)
	}
	rev, revID := criaToken(t, st, "", time.Now().Add(time.Hour), 5)
	if _, err := st.RevokeEnrollmentToken(ctx, revID); err != nil {
		t.Fatal(err)
	}
	tentaRegistrar(t, h, rev, "SEDE-02", "guid-sede-2")
	venc, _ := criaToken(t, st, "piloto <b>", time.Now().Add(-time.Hour), 0)
	tentaRegistrar(t, h, venc, "SEDE-03", "guid-sede-3")
	cs = f.passo(t, msgPriv(7, 7, 91, "/registros"))
	s = tgTexto(cs)
	for _, tr := range []string{"Token 3 · piloto <b> · venceu em ", "1 computador: SEDE-03", "Token 2 · revogado em ", "Um token revogado não volta", "Abrir no painel"} {
		if !strings.Contains(s, tr) {
			t.Errorf("/registros: faltou %q em\n%s", tr, s)
		}
	}
	bs = tgBotoes(cs)
	if len(bs) != 1 {
		t.Fatalf("só o que venceu se renova: %v", bs)
	}
	if s := tgTexto(f.passo(t, botao(8, 91, bs[0], 52, true))); !strings.Contains(s, "Vale por mais 30 dias. O instalador continua o mesmo.") {
		t.Errorf("sem limite, continua sem limite:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(9, 9, 91, "/resumo"))); !strings.Contains(s, "🔑 2 sem conseguir se registrar: /registros") {
		t.Errorf("/resumo:\n%s", s)
	}
}

// Quem só atende (N1) não vê os registros nem renova.
func TestRoboRenovarEDoAdministrador(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("L", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.TelegramSupportKey: "1"}), api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	autenticadorDeTeste(t, st, chave, panel.SourceLocal, "rui.lima")
	if err := st.SetTelegramRole(ctx, panel.SourceLocal, "rui.lima", panel.RoleSupport); err != nil {
		t.Fatal(err)
	}
	_ = st.NewTelegramCode(ctx, panel.SourceLocal, "rui.lima", api.TelegramCodeHash("ATEATEATE2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("ATEATEATE2"), 92, "Rui", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()
	if s := tgTexto(f.passo(t, msgPriv(1, 1, 92, "/registros"))); strings.Contains(s, "se registrar") || !strings.Contains(s, "não é admin no painel") {
		t.Errorf("atendimento:\n%s", s)
	}
}
