package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// TestRoboRecusaPedido (docs/telegram.md): o pedido do autoatendimento na confirmação tem
// Recusar; o robô pede o motivo, depois o código, e recusa como o painel (o usuário vê o
// motivo em Meus pedidos), com a trilha "via Telegram". /cancelar no meio desiste; do canal,
// não; um código sem o motivo não recusa nada.
func TestRoboRecusaPedido(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("J", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, st, _ := ambientePaginas(t, api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("RECRECREC2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("RECRECREC2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, app := range []string{"7zip", "notepad-plus-plus"} {
		id, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\ana.souza`,
			AppID: app, Action: "instalar", Version: "1.0"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	cs := f.passo(t, msgPriv(1, 1, 81, "/pendencias"))
	bs := tgBotoes(cs)
	if !strings.Contains(tgTexto(cs), "Pedidos do autoatendimento esperando a TI: 2") || len(bs) != 3 {
		t.Fatalf("pendências:\n%s %v", tgTexto(cs), bs)
	}
	// A correção do sistema vem antes; os pedidos, do mais novo para o mais antigo.
	sete, npp := bs[2], bs[1]
	tok := func(b string) string { return b[strings.Index(b, ":")+1:] }
	// A confirmação do pedido tem Recusar.
	conf := tgBotoes(f.passo(t, botao(2, 81, sete, 40, true)))
	if len(conf) != 3 || conf[1] != "r:"+tok(sete) {
		t.Fatalf("confirmação: %v", conf)
	}
	// Do canal, não.
	if cs := f.passo(t, botao(3, 81, conf[1], 41, false)); !strings.Contains(tgTexto(cs), "Recuse na conversa privada") {
		t.Errorf("canal:\n%s", tgTexto(cs))
	}
	if s := tgTexto(f.passo(t, botao(4, 81, conf[1], 42, true))); !strings.Contains(s, "escreva o motivo") {
		t.Fatalf("pede o motivo:\n%s", s)
	}
	// Um código no lugar do motivo vira o motivo (texto livre); o pedido ainda não é recusado.
	if s := tgTexto(f.passo(t, msgPriv(5, 5, 81, "o 7-Zip já vem na imagem padrão"))); !strings.Contains(s, "Motivo da recusa: o 7-Zip já vem na imagem padrão") ||
		!strings.Contains(s, "código de 6 dígitos do autenticador para recusar") {
		t.Fatalf("depois do motivo:\n%s", s)
	}
	if q, _, _ := st.SelfServiceRequestByID(ctx, ids[0]); q.State != store.RequestWaiting {
		t.Fatalf("recusado antes do código: %+v", q)
	}
	if s := tgTexto(f.passo(t, msgPriv(6, 6, 81, codigoAgora(segredo, 0)))); !strings.Contains(s, "Recusado por thyago") {
		t.Fatalf("recusa:\n%s", s)
	}
	q, _, _ := st.SelfServiceRequestByID(ctx, ids[0])
	if q.State != store.RequestRefused || q.Note != "o 7-Zip já vem na imagem padrão" || q.DecidedBy != "thyago" {
		t.Errorf("pedido: %+v", q)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "autoatendimento.reprovar"})
	if len(ev) != 1 || ev[0].Remote != "telegram" || !strings.Contains(ev[0].Detail, "motivo: o 7-Zip já vem na imagem padrão · via Telegram") {
		t.Errorf("trilha: %+v", ev)
	}

	// O segundo: Recusar e /cancelar; o motivo seguinte não vira nada, e o código também não.
	conf = tgBotoes(f.passo(t, botao(7, 81, npp, 43, true)))
	f.passo(t, botao(8, 81, conf[1], 44, true))
	if s := tgTexto(f.passo(t, msgPriv(9, 9, 81, "/cancelar"))); !strings.Contains(s, "Nada em andamento") {
		t.Errorf("cancelar:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(10, 10, 81, "outro motivo"))); !strings.Contains(s, "Não entendi") {
		t.Errorf("texto solto:\n%s", s)
	}
	if s := tgTexto(f.passo(t, msgPriv(11, 11, 81, codigoAgora(segredo, 1)))); !strings.Contains(s, "Nada esperando o código") {
		t.Errorf("código solto:\n%s", s)
	}
	if q, _, _ := st.SelfServiceRequestByID(ctx, ids[1]); q.State != store.RequestWaiting {
		t.Errorf("o segundo mudou: %+v", q)
	}
	// Recusar e mandar só dígitos (o código cedo demais): apagado, e o robô pede o motivo.
	f.passo(t, botao(12, 81, conf[1], 45, true))
	cs = f.passo(t, msgPriv(13, 13, 81, codigoAgora(segredo, 1)))
	if s := tgTexto(cs); !strings.Contains(s, "deleteMessage") || !strings.Contains(s, "Isso parece o código do autenticador") {
		t.Errorf("dígitos como motivo:\n%s", s)
	}
	if q, _, _ := st.SelfServiceRequestByID(ctx, ids[1]); q.State != store.RequestWaiting {
		t.Errorf("recusado sem motivo: %+v", q)
	}
}
