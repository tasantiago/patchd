package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Do inventário à API simulada do Telegram. Só o envio aceito marca a chave
// do aviso, e a marca do Telegram não suprime o e-mail.
func TestTelegramBuscaDeAtualizacoes(t *testing.T) {
	ctx := context.Background()
	type request struct {
		Text        string `json:"text"`
		Mode        string `json:"parse_mode"`
		Quiet       bool   `json:"disable_notification"`
		HidePreview bool   `json:"disable_web_page_preview"`
	}
	sent := make(chan request, 8)
	var received atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		sent <- req
		if !received.Swap(true) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"ok":false,"error_code":403,"description":"forbidden"}`)
			return
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":-100,"type":"channel"}}}`)
	}))
	defer srv.Close()
	live := newLiveTelegram(lookDe(map[string]string{
		"PATCHD_TELEGRAM_TOKEN": tokenDeTeste, "PATCHD_TELEGRAM_CHAT": "@canal_teste",
		"PATCHD_TIMEZONE": "America/Porto_Velho",
	}))
	live.opts = telegram.Options{HTTP: srv.Client(), BaseURL: srv.URL}
	sender, _, _, err := live.channel()
	if err != nil || sender == nil {
		t.Fatal(err)
	}
	ch := sender.(channelSender)
	ch.hush = true
	st := store.NewMemory()
	now := time.Date(2026, 12, 24, 21, 30, 0, 0, time.UTC)
	const id = "computador-01"
	if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "PC-01 <TI>"}}); err != nil {
		t.Fatal(err)
	}
	for i, scan := range []protocol.ScanResult{
		{Source: "wua-default", Missing: []protocol.MissingUpdate{}},
		{Source: "wua-default", Error: "WUA\n0x80072EFE & <a>"},
	} {
		if err := st.SaveScan(ctx, id, protocol.PatchScanReport{
			SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: now.Add(time.Duration(i) * time.Minute),
			Scans: []protocol.ScanResult{scan, {Source: "wua-offline", Error: "ignorar"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	const base = "https://patchd.example:8443/"
	watcher := alerts.Watcher{Store: alerts.Prefixed{Store: st, Prefix: "telegram:"}, Mail: ch, Kinds: []string{alerts.KindSources}, PublicURL: base, Now: func() time.Time { return now.Add(2 * time.Minute) }}
	if n, err := watcher.Step(ctx); n != 0 || err == nil {
		t.Fatalf("erro de envio ignorado: %d, %v", n, err)
	}
	for _, want := range []int{1, 0} {
		if n, err := watcher.Step(ctx); n != want || err != nil {
			t.Fatalf("envios %d, queria %d: %v", n, want, err)
		}
	}
	if len(sent) != 2 {
		t.Fatalf("pedidos %d", len(sent))
	}
	first, second := <-sent, <-sent
	if first != second || !second.Quiet || !second.HidePreview || second.Mode != "HTML" {
		t.Fatalf("envios diferentes ou configuração incorreta: %+v, %+v", first, second)
	}
	for _, want := range []string{
		"⚠️ <b>Falha na busca de atualizações</b>\n1 nova falha",
		"💻 <b>PC-01 &lt;TI&gt;</b> · <code>wua-default</code>",
		"Última resposta em 24/12 17:30", "<code>WUA 0x80072EFE &amp; &lt;a&gt;</code>",
		"💡 <i>", `🔗 <a href="https://patchd.example:8443/painel/patch?aba=geral">Ver no painel</a>`,
	} {
		if !strings.Contains(second.Text, want) {
			t.Errorf("faltou %q em %q", want, second.Text)
		}
	}
	for _, bad := range []string{"docs/", "patchd:", "máquina(s)", " UTC", "ignorar", "https://"} {
		if strings.Contains(telegram.StripHTML(telegram.HTML(second.Text)), bad) {
			t.Errorf("sobrou %q em %q", bad, second.Text)
		}
	}
	watcher.Store = st
	mail, err := watcher.Preview(ctx)
	if err != nil || len(mail) != 1 || !strings.Contains(mail[0].Body, "21:30 UTC") || !strings.Contains(mail[0].Body, "docs/operacao.md") {
		t.Fatalf("e-mail: %v, %v", mail, err)
	}

	for _, urgent := range []bool{true, false} {
		if err := ch.SendCard(ctx, alerts.Card{Title: "Teste", Icon: "🔔"}, base, urgent); err != nil {
			t.Fatal(err)
		}
		if len(sent) != 1 || (<-sent).Quiet == urgent {
			t.Fatalf("silêncio incorreto para urgente=%v", urgent)
		}
	}
}

func TestTelegramAlertaLongo(t *testing.T) {
	const base = "https://patchd.example"
	c := alerts.Card{Title: "Entrega <pausada>", Icon: "⏸️", Path: "/painel/patch/item?fix=KB1&id=CVE-1", Hint: "Confira A & B.", More: 3}
	for i := range 20 {
		c.Lines = append(c.Lines,
			alerts.Line{Label: fmt.Sprintf("PC-%02d", i), Code: strings.Repeat("ç<&", 90)},
			alerts.Line{Continuation: true, Text: "fim do bloco", Detail: strings.Repeat("☀ ", 350)},
		)
	}
	h := formatAlert(c, base, time.UTC)
	visible := telegram.StripHTML(h)
	count := strings.Count(visible, "PC-")
	if count == 0 || count >= 20 || count != strings.Count(visible, "fim do bloco") || !strings.Contains(visible, fmt.Sprintf("… e mais %d", 23-count)) {
		t.Fatalf("ocorrências incompletas ou contagem incorreta: %s", visible)
	}
	if utf8.RuneCountInString(visible) > telegram.MaxText || !utf8.ValidString(visible) || telegram.ClipHTML(h) != h ||
		!strings.Contains(string(h), "💡 <i>Confira A &amp; B.</i>") ||
		!strings.HasSuffix(string(h), `🔗 <a href="https://patchd.example/painel/patch/item?fix=KB1&amp;id=CVE-1">Ver no painel</a>`) {
		t.Fatalf("rodapé ou limite incorreto: %s", h)
	}
	for _, url := range []string{"", "https://usuario:senha@exemplo", "javascript:alert(1)", "https://exemplo?x=ab"} {
		if strings.Contains(string(formatAlert(c, url, nil)), "<a href") {
			t.Errorf("aceitou base %q", url)
		}
	}
	c.Path = "//outro.example"
	if strings.Contains(string(formatAlert(c, base, nil)), "<a href") {
		t.Fatal("aceitou destino fora do painel")
	}
}

// O aviso de campanha leva o botão que a abre no robô; os outros, nenhum.
func TestTelegramAvisoDeCampanhaTemBotao(t *testing.T) {
	corpo := make(chan string, 2)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		corpo <- string(b)
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer srv.Close()
	c, err := telegram.New("123456789:"+strings.Repeat("R", 35), telegram.Options{HTTP: srv.Client(), BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	s := channelSender{c: c, chat: "@canal_exemplo", loc: time.UTC}
	for id, quer := range map[int64]bool{0: false, 12: true} {
		if err := s.SendCard(t.Context(), alerts.Card{Title: "Teste", Icon: "🔔", Campaign: id}, "", true); err != nil {
			t.Fatal(err)
		}
		if b := <-corpo; strings.Contains(b, `"callback_data":"k:12"`) != quer {
			t.Errorf("campanha %d: %s", id, b)
		}
	}
}
