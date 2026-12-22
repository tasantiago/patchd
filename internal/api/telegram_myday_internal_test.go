package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

func TestMeuDiaNoPrivado(t *testing.T) {
	ctx := context.Background()
	agora := time.Date(2026, 12, 22, 7, 59, 0, 0, time.UTC) // terça
	f, st := novoCanalFalso(t), store.NewMemory()
	st.SetClock(func() time.Time { return agora })
	par := map[string]string{"PATCHD_TIMEZONE": "UTC", TelegramMyDayKey: "08:00,14:00", TelegramSupportKey: "1", HelpKey: HelpNoDiag}
	a := &api{store: st, tg: f, tgKey: make([]byte, 32), params: paramsFalsos{v: par}, now: func() time.Time { return agora }, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for i, n := range []string{"bia", "caio", "dora"} {
		if err := st.NewTelegramCode(ctx, panel.SourceAD, n, n, agora.Add(time.Hour), agora); err != nil {
			t.Fatal(err)
		}
		if _, err := st.ConsumeTelegramCode(ctx, n, int64(777+i), n, agora); err != nil {
			t.Fatal(err)
		}
		if err := st.SetTelegramTOTP(ctx, panel.SourceAD, n, []byte("x"), 1, agora); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetTelegramRole(ctx, panel.SourceAD, "dora", panel.RoleRead); err != nil { // não atende mais
		t.Fatal(err)
	}
	grava := func(x helpdesk.Ticket, ev helpdesk.Event, err error) {
		t.Helper()
		if err != nil || st.SaveHelpTicket(ctx, x, ev) != nil {
			t.Fatal(err)
		}
	}
	abre := func(quem, texto string) helpdesk.Ticket {
		t.Helper()
		id, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: `EXEMPLO\ana`, Person: texto, Category: "impressora", Text: texto, CreatedAt: agora})
		if err != nil {
			t.Fatal(err)
		}
		x, _, _, _ := st.HelpTicket(ctx, id)
		if quem != "" {
			grava(helpdesk.Apply(x, helpdesk.Take, quem, "", agora))
		}
		x, _, _, _ = st.HelpTicket(ctx, id)
		return x
	}
	passa := func() string {
		t.Helper()
		antes := len(f.enviadas())
		if err := a.tgMyDay(ctx, f.c); err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, m := range f.enviadas()[antes:] {
			s = append(s, fmt.Sprintf("%v|%v|%v", m["chat_id"], m["text"], m["reply_markup"] != nil))
		}
		return strings.Join(s, "\n--\n")
	}
	abre("BIA", "comum <1>")
	hoje, outro, respondeu := abre("bia", "hoje"), abre("bia", "outro"), abre("bia", "respondeu")
	grava(helpdesk.Schedule(hoje, "bia", agora.Add(3*time.Hour), "x", "", agora))
	grava(helpdesk.Schedule(outro, "bia", agora.Add(72*time.Hour), "x", "", agora))
	grava(helpdesk.AnswerByUser(respondeu, "ainda não", agora))
	abre("dora", "da dora")
	abre("", "sem ninguém")
	if s := passa(); s != "" {
		t.Fatalf("antes da hora: %s", s)
	}
	agora = agora.Add(time.Minute)
	s := passa()
	if !strings.HasPrefix(s, "777|☀️ <b>Bom dia, bia. Com você: 4</b>") || strings.Count(s, "☀️") != 1 || !strings.HasSuffix(s, "|true") {
		t.Fatalf("só quem atende e tem pedido: %s", s)
	}
	ordem := []string{"💬 <b>A pessoa respondeu</b>", "respondeu", "📅 <b>Retornos de hoje</b>", "hoje às 10:59", "🔧 <b>Em andamento</b>", "comum &lt;1&gt;", "🗓 1 com retorno marcado", "🙋 <b>1</b> na fila"}
	for i, pos := 0, 0; i < len(ordem); i++ {
		n := strings.Index(s[pos:], ordem[i])
		if n < 0 {
			t.Fatalf("falta %q na ordem: %s", ordem[i], s)
		}
		pos += n
	}
	if s := passa(); s != "" {
		t.Errorf("repetiu: %s", s)
	}
	// À tarde, de novo; o Telegram fora do ar não perde o aviso; atrasado demais, não sai.
	agora = time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)
	f.mu.Lock()
	f.fora = true
	f.mu.Unlock()
	if a.tgMyDay(ctx, f.c) == nil {
		t.Error("fora do ar: tinha de tentar de novo")
	}
	f.mu.Lock()
	f.fora = false
	f.mu.Unlock()
	if s := passa(); !strings.HasPrefix(s, "777|☀️ <b>Boa tarde, bia. Com você: 4</b>") || !strings.Contains(s, "⏰ <b>Hora do retorno combinado</b>") {
		t.Errorf("à tarde: %s", s)
	}
	agora = time.Date(2026, 12, 23, 10, 1, 0, 0, time.UTC)
	if s := passa(); s != "" {
		t.Errorf("atrasado: %s", s)
	}
	agora = time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC) // sábado
	if s := passa(); s != "" {
		t.Errorf("no fim de semana: %s", s)
	}
	agora, par[TelegramMyDayKey] = time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC), tgOff
	if s := passa(); s != "" {
		t.Errorf("desligado: %s", s)
	}
	// /meus: a qualquer hora; e muitos pedidos não passam do limite da mensagem.
	for i := range 14 {
		abre("caio", fmt.Sprintf("caso %d", i))
	}
	antes := len(f.enviadas())
	a.tgMineCommand(ctx, f.c, 778, "caio")
	a.tgMineCommand(ctx, f.c, 779, "eva")
	e := f.enviadas()[antes:]
	if s := fmt.Sprint(e[0]["text"]); !strings.HasPrefix(s, "📌 <b>Com você: 14</b>") || strings.Count(s, "\n• ") != tgHelpList || !strings.Contains(s, "e mais 4") {
		t.Errorf("/meus: %s", s)
	}
	if s := fmt.Sprint(e[1]["text"]); !strings.HasPrefix(s, "✨ <b>Nenhum pedido com você</b>") || !strings.Contains(s, "1</b> na fila") {
		t.Errorf("sem pedidos: %s", s)
	}
}
