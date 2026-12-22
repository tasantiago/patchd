package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As novidades do pedido: a resposta da pessoa vai ao privado de quem atende; sem o Telegram
// dele, ao canal; o encaminhado ao N2 e o esquecido há uma hora, ao canal. Uma vez cada, e o
// que o Telegram não recebeu tenta de novo.
func TestNovidadesDosPedidosDeAjuda(t *testing.T) {
	ctx := context.Background()
	agora := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	f, st := novoCanalFalso(t, alerts.KindHelp), store.NewMemory()
	st.SetClock(func() time.Time { return agora })
	a := &api{store: st, tg: f, tgKey: make([]byte, 32), params: paramsFalsos{v: map[string]string{"PATCHD_TIMEZONE": "UTC"}}, now: func() time.Time { return agora },
		logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := st.NewTelegramCode(ctx, panel.SourceAD, "bia", "h", agora.Add(time.Hour), agora); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConsumeTelegramCode(ctx, "h", 777, "Bia", agora); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTelegramTOTP(ctx, panel.SourceAD, "bia", []byte("x"), 1, agora); err != nil {
		t.Fatal(err)
	}
	abre := func() int64 {
		id, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: `EXEMPLO\\ana`, Person: "Ana <Souza>", Category: "impressora", Text: "não imprime", CreatedAt: agora})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ti := func(id int64, acao, quem, texto string) {
		t.Helper()
		x, _, _, _ := st.HelpTicket(ctx, id)
		n, ev, err := helpdesk.Apply(x, acao, quem, texto, agora)
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(acao, err)
		}
	}
	pessoa := func(id int64, texto string) {
		t.Helper()
		x, _, _, _ := st.HelpTicket(ctx, id)
		n, ev, err := helpdesk.AnswerByUser(x, texto, agora)
		if texto == "" {
			n, ev, err = helpdesk.CancelByUser(x, agora)
		}
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(err)
		}
	}
	// passa: uma passada; as mensagens novas como "destino|texto".
	passa := func() string {
		t.Helper()
		antes := len(f.enviadas())
		if err := a.tgHelpNews(ctx, f.c, f.Chat()); err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, m := range f.enviadas()[antes:] {
			s = append(s, fmt.Sprintf("%v|%v|%v", m["chat_id"], m["text"], m["reply_markup"] != nil))
		}
		return strings.Join(s, "\n--\n")
	}
	um, dois := abre(), abre()
	ti(um, helpdesk.Take, "BIA", "")
	ti(dois, helpdesk.Take, "caio", "") // sem Telegram
	if s := passa(); s != "" {
		t.Fatalf("assumir não é novidade: %s", s)
	}
	pessoa(um, "é a do <corredor>")
	s := passa()
	if !strings.HasPrefix(s, "777|💬 <b>A pessoa respondeu</b>") || !strings.Contains(s, "Ana &lt;Souza&gt;") || !strings.Contains(s, "é a do &lt;corredor&gt;") || !strings.HasSuffix(s, "|true") {
		t.Errorf("no privado: %s", s)
	}
	if s := passa(); s != "" {
		t.Errorf("repetiu: %s", s)
	}
	x, _, _, _ := st.HelpTicket(ctx, um)
	n, ev, err := helpdesk.PhotoByUser(x, 0, agora)
	if err != nil || st.SaveHelpPhoto(ctx, n, ev, helpdesk.Screenshot{W: 1, H: 1, JPEG: []byte{1}}) != nil {
		t.Fatal(err)
	}
	if s := passa(); !strings.HasPrefix(s, "777|🖼 <b>A pessoa mandou uma foto da tela</b>") || !strings.Contains(s, "Veja no painel") {
		t.Errorf("a foto: %s", s)
	}
	pessoa(dois, "ainda não")
	if s := passa(); !strings.HasPrefix(s, "@canal_da_ti|💬") || !strings.Contains(s, "com caio") {
		t.Errorf("sem Telegram, no canal: %s", s)
	}
	ti(um, helpdesk.Resolve, "bia", "Troquei o cabo")
	pessoa(um, "não resolveu")
	if s := passa(); !strings.HasPrefix(s, "777|↩️ <b>Não resolveu: o pedido voltou</b>") {
		t.Errorf("voltou: %s", s)
	}
	pessoa(um, "")
	pessoa(dois, "")
	if s := passa(); !strings.HasPrefix(s, "777|✅ <b>A pessoa encerrou") || strings.Contains(s, "canal") {
		t.Errorf("encerrou: só para quem atende: %s", s)
	}

	// A avaliação: o 👎 chega a quem atendeu; o 👍 fica nos números.
	for nota, quer := range map[string]string{protocol.HelpBad: "777|👎 <b>A pessoa não gostou do atendimento</b>", protocol.HelpGood: ""} {
		id := abre()
		ti(id, helpdesk.Resolve, "bia", "feito")
		x, _, _, _ := st.HelpTicket(ctx, id)
		n, ev, err := helpdesk.RateByUser(x, nota, "demorou", agora)
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(err)
		}
		if s := passa(); quer == "" && s != "" || !strings.HasPrefix(s, quer) || strings.Contains(s, "canal") {
			t.Errorf("%s: %s", nota, s)
		}
	}

	// Passados a um colega: os que foram juntos, numa mensagem; o que já mudou de mãos, nada. Sem o
	// Telegram de quem recebeu, no canal.
	entrega := func(id int64, de, para, texto string) {
		t.Helper()
		x, _, _, _ := st.HelpTicket(ctx, id)
		n, ev, err := helpdesk.Pass(x, de, para, texto, agora)
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(err)
		}
	}
	x1, x2, x3 := abre(), abre(), abre()
	entrega(x1, "caio", "bia", "saio às <17h>")
	entrega(x2, "caio", "bia", "saio às <17h>")
	entrega(x3, "caio", "bia", "outro caso")
	ti(x3, helpdesk.Resolve, "bia", "feito")
	if s := passa(); strings.Count(s, "🤝") != 2 || strings.Contains(s, "canal") || !strings.Contains(s, "<b>caio passou 2 pedidos para você</b>") || !strings.Contains(s, "saio às &lt;17h&gt;") {
		t.Errorf("passados: %s", s)
	}
	entrega(x1, "bia", "eva", "")
	entrega(x2, "bia", "eva", "")
	ti(x2, helpdesk.Release, "eva", "")
	if s := passa(); !strings.HasPrefix(s, "@canal_da_ti|🤝 <b>bia passou um pedido para eva</b>") {
		t.Errorf("sem o Telegram de quem recebeu: %s", s)
	}
	ti(x1, helpdesk.Resolve, "eva", "feito")
	ti(x2, helpdesk.Resolve, "eva", "feito")

	// N2: com o que já foi feito; assumido antes da passada, não interessa mais.
	tres, quatro := abre(), abre()
	ti(tres, helpdesk.Escalate, "caio", "já troquei o <toner>")
	ti(quatro, helpdesk.Escalate, "caio", "nada feito")
	ti(quatro, helpdesk.Take, "bia", "")
	if s := passa(); !strings.HasPrefix(s, "@canal_da_ti|⬆️ <b>Encaminhado ao N2</b>") || !strings.Contains(s, "já troquei o &lt;toner&gt;") || strings.Contains(s, "nada feito") {
		t.Errorf("N2: %s", s)
	}
	// Esquecido: uma hora sem ninguém, num aviso só; o Telegram fora do ar não perde o aviso.
	cinco := abre()
	agora = agora.Add(helpLate - time.Second)
	if s := passa(); s != "" {
		t.Errorf("antes da hora: %s", s)
	}
	agora = agora.Add(time.Second)
	f.mu.Lock()
	f.fora = true
	f.mu.Unlock()
	if a.tgHelpNews(ctx, f.c, f.Chat()) == nil {
		t.Error("o erro volta para tentar de novo")
	}
	f.mu.Lock()
	f.fora = false
	f.mu.Unlock()
	if s := passa(); strings.Count(s, "Ninguém assumiu em uma hora") != 1 || !strings.Contains(s, fmt.Sprintf("nº %d", tres)) || !strings.Contains(s, fmt.Sprintf("nº %d", cinco)) || strings.Contains(s, fmt.Sprintf("nº %d<", quatro)) {
		t.Errorf("esquecidos: %s", s)
	}
	if s := passa(); s != "" {
		t.Errorf("lembrete repetido: %s", s)
	}
	// Cinco pessoas com o mesmo assunto: parece um problema só, uma vez a cada 4 horas.
	agora = agora.Add(3 * time.Hour)
	for i := range 5 {
		if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: fmt.Sprint("p", i), Category: "suspeito", Text: "mensagem <estranha>", CreatedAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	if s := passa(); strings.Count(s, "Parece um problema só") != 1 || !strings.Contains(s, "5 pedidos de “Algo suspeito") || !strings.HasSuffix(s, "|true") {
		t.Errorf("parecidos: %s", s)
	}
	if s := passa(); s != "" {
		t.Errorf("parecidos de novo: %s", s)
	}
	// O retorno combinado: na hora, uma vez, no privado de quem combinou; remarcado, avisa de novo.
	seis := abre()
	combina := func(em time.Duration) {
		t.Helper()
		x, _, _, _ := st.HelpTicket(ctx, seis)
		n, ev, err := helpdesk.Schedule(x, "bia", agora.Add(em), "hoje", "", agora)
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(err)
		}
	}
	combina(time.Hour)
	if s := passa(); strings.Contains(s, "retorno combinado") {
		t.Errorf("antes da hora: %s", s)
	}
	for range 2 {
		agora = agora.Add(time.Hour)
		if s := passa(); strings.Count(s, "777|⏰ <b>Hora do retorno combinado</b>") != 1 || !strings.Contains(s, fmt.Sprintf("nº %d", seis)) {
			t.Errorf("na hora: %s", s)
		}
		if s := passa(); s != "" {
			t.Errorf("retorno repetido: %s", s)
		}
		combina(time.Hour)
	}
	ti(seis, helpdesk.Resolve, "bia", "feito")
	agora = agora.Add(time.Hour)
	if s := passa(); strings.Contains(s, "retorno combinado") {
		t.Errorf("resolvido não tem retorno: %s", s)
	}
	// Canal sem os pedidos de ajuda: só o privado continua.
	f.kinds = []string{alerts.KindPerf}
	pessoa(quatro, "e então?")
	ti(cinco, helpdesk.Escalate, "caio", "sem peça")
	if s := passa(); !strings.HasPrefix(s, "777|") || strings.Contains(s, "canal") {
		t.Errorf("canal desligado para ajuda: %s", s)
	}
}

// Muitos pedidos de uma vez (uma pane): uma mensagem só no canal, com os suspeitos na frente e
// tocando; sem Telegram, tenta de novo com todos; os seguintes, poucos, voltam a sair um a um.
func TestRajadaDePedidosNoCanal(t *testing.T) {
	ctx := context.Background()
	agora := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	f, st := novoCanalFalso(t, alerts.KindHelp), store.NewMemory()
	a := &api{store: st, tg: f, tgKey: make([]byte, 32), params: paramsFalsos{v: map[string]string{"PATCHD_TIMEZONE": "UTC"}}, now: func() time.Time { return agora },
		logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	abre := func(n int, assunto string) {
		for range n {
			if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: "ana", Person: "Ana", Category: assunto, Text: "caiu <tudo>", CreatedAt: agora}); err != nil {
				t.Fatal(err)
			}
		}
	}
	passa := func() []map[string]any {
		antes := len(f.enviadas())
		_ = a.tgHelpChannel(ctx, f.c, f.Chat())
		return f.enviadas()[antes:]
	}
	abre(tgHelpBurst, "internet")
	if m := passa(); len(m) != tgHelpBurst || !strings.Contains(m[0]["text"].(string), "caiu &lt;tudo&gt;") {
		t.Fatalf("poucos: um por mensagem: %v", m)
	}
	abre(30, "internet")
	abre(1, helpdesk.Suspicious)
	f.fora = true
	if m := passa(); len(m) != 0 {
		t.Fatal(m)
	}
	f.fora = false
	m := passa()
	if len(m) != 1 {
		t.Fatalf("a rajada: %d mensagens", len(m))
	}
	s := m[0]["text"].(string)
	if !strings.HasPrefix(s, "🚨 <b>31 pedidos de ajuda novos, com algo suspeito</b>\n<i>Internet ou rede: 30 · Algo suspeito") || !strings.Contains(s, "e mais 2") ||
		strings.Index(s, "nº 35") > strings.Index(s, "nº 5<") || len(s) > 4096 || m[0]["reply_markup"] == nil || m[0]["disable_notification"] == true {
		t.Errorf("%v", m[0])
	}
	if m := passa(); len(m) != 0 {
		t.Errorf("repetiu: %v", m)
	}
	abre(1, "lento")
	if m := passa(); len(m) != 1 || !strings.Contains(m[0]["text"].(string), "<b>Pedido de ajuda</b>") {
		t.Errorf("%v", m)
	}
}
