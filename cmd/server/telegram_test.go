package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/telegram"
)

const tokenDeTeste = "123456789:AAH-tokenDeTesteNuncaReal_0123456789ab"

func lookDe(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestConfiguracaoDoTelegram(t *testing.T) {
	if _, _, _, on, err := telegramConfig(lookDe(nil)); on || err != nil {
		t.Errorf("sem token: ligado=%v %v", on, err)
	}
	if _, _, _, on, err := telegramConfig(lookDe(map[string]string{"PATCHD_TELEGRAM_TOKEN": "abc"})); !on || err == nil {
		t.Error("token fora do formato aceito")
	}
	if _, _, _, _, err := telegramConfig(lookDe(map[string]string{"PATCHD_TELEGRAM_TOKEN": tokenDeTeste, "PATCHD_TELEGRAM_CHAT": "canal"})); err == nil {
		t.Error("canal fora do formato aceito")
	}
	if _, _, _, _, err := telegramConfig(lookDe(map[string]string{"PATCHD_TELEGRAM_TOKEN": tokenDeTeste, "PATCHD_TELEGRAM_EVENTS": "nada"})); err == nil ||
		!strings.Contains(err.Error(), "PATCHD_TELEGRAM_EVENTS") {
		t.Errorf("aviso desconhecido: %v", err)
	}
	// O token pelo arquivo (o segredo do compose).
	f := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(f, []byte(tokenDeTeste+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tok, chat, kinds, on, err := telegramConfig(lookDe(map[string]string{"PATCHD_TELEGRAM_TOKEN_FILE": f, "PATCHD_TELEGRAM_CHAT": "-1001234567890"}))
	if err != nil || !on || tok != tokenDeTeste || chat != "-1001234567890" || strings.Join(kinds, ",") != strings.Join(alerts.DefaultKinds, ",") {
		t.Errorf("pelo arquivo: %q %q %v %v %v", tok, chat, kinds, on, err)
	}
	if err != nil && strings.Contains(err.Error(), tokenDeTeste) {
		t.Error("token no erro")
	}
	// O arquivo vazio (o compose monta deploy/secrets/telegram_token sempre): desligado, sem erro.
	vazio := filepath.Join(t.TempDir(), "telegram_token")
	if err := os.WriteFile(vazio, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, on, err := telegramConfig(lookDe(map[string]string{"PATCHD_TELEGRAM_TOKEN_FILE": vazio})); on || err != nil {
		t.Errorf("arquivo vazio: ligado=%v %v", on, err)
	}
	// Arquivo que não abre continua erro (montagem ou permissão).
	if _, _, _, _, err := telegramConfig(lookDe(map[string]string{"PATCHD_TELEGRAM_TOKEN_FILE": vazio + ".falta"})); err == nil {
		t.Error("arquivo ausente aceito")
	}
}

// O canal manda o aviso (assunto e corpo, sem formatação) para o chat configurado; sem canal,
// só o robô (channel nil); o token muda pela configuração sem reiniciar.
func TestCanalDoTelegram(t *testing.T) {
	var mu sync.Mutex
	var corpos []map[string]any
	var caminhos []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var b map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		corpos = append(corpos, b)
		caminhos = append(caminhos, r.URL.Path)
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":-100,"type":"channel"}}}`)
	}))
	defer srv.Close()
	conf := map[string]string{"PATCHD_TELEGRAM_TOKEN": tokenDeTeste}
	l := newLiveTelegram(lookDe(conf))
	l.opts = telegram.Options{HTTP: srv.Client(), BaseURL: srv.URL}
	if s, _, _, err := l.channel(); s != nil || err != nil {
		t.Fatalf("sem canal: %v %v", s, err)
	}
	if l.Client() == nil {
		t.Fatal("o robô sem canal deveria funcionar")
	}
	conf["PATCHD_TELEGRAM_CHAT"] = "@canal_da_ti"
	s, desc, _, err := l.channel()
	if s == nil || err != nil || desc != "canal @canal_da_ti" {
		t.Fatalf("com canal: %v %q %v", s, desc, err)
	}
	if err := s.Send(context.Background(), "2 pedido(s) aguardando a TI", "EXEMPLO\\ana.souza pediu 7-Zip"); err != nil {
		t.Fatal(err)
	}
	if len(corpos) != 1 || corpos[0]["chat_id"] != "@canal_da_ti" || corpos[0]["text"] != "patchd: 2 pedido(s) aguardando a TI\n\nEXEMPLO\\ana.souza pediu 7-Zip" {
		t.Errorf("mensagem: %v", corpos)
	}
	// Token novo: o cliente é refeito (o caminho do pedido leva o token novo).
	novo := "987654321:BBH-outroTokenDeTesteNuncaReal_98765"
	conf["PATCHD_TELEGRAM_TOKEN"] = novo
	s, _, _, _ = l.channel()
	_ = s.Send(context.Background(), "x", "y")
	if !strings.Contains(caminhos[len(caminhos)-1], novo) {
		t.Errorf("token novo não valeu: %s", caminhos[len(caminhos)-1])
	}
}
