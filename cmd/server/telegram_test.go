package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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
	if err != nil || !on || tok != tokenDeTeste || chat != "-1001234567890" || strings.Join(kinds, ",") != strings.Join(alerts.TelegramDefaultKinds, ",") {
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
	s, desc, kinds, err := l.channel()
	if s == nil || err != nil || desc != "canal @canal_da_ti" {
		t.Fatalf("com canal: %v %q %v", s, desc, err)
	}
	// Os pedidos saem pelo robô, com o botão: o aviso comum deles não vai ao canal.
	for _, k := range []string{alerts.KindRequests, alerts.KindApprovals, alerts.KindHelp, alerts.KindSystems} {
		if slices.Contains(kinds, k) || !slices.Contains(l.Kinds(), k) {
			t.Errorf("%s: avisos do canal: %v (ligados: %v)", k, kinds, l.Kinds())
		}
	}
	// Só com os que são do robô, o canal não manda nenhum dos outros: a lista fica vazia, e não a de fábrica.
	conf["PATCHD_TELEGRAM_EVENTS"] = "aprovacoes,ajuda"
	if _, _, k, err := l.channel(); err != nil || k == nil || len(k) != 0 {
		t.Errorf("só os do robô: %#v %v", k, err)
	}
	delete(conf, "PATCHD_TELEGRAM_EVENTS")
	if err := s.Send(context.Background(), "2 pedido(s) aguardando a TI", "EXEMPLO\\ana.souza pediu 7-Zip <beta>"); err != nil {
		t.Fatal(err)
	}
	if len(corpos) != 1 || corpos[0]["chat_id"] != "@canal_da_ti" || corpos[0]["parse_mode"] != "HTML" ||
		corpos[0]["text"] != "🔔 <b>patchd: 2 pedido(s) aguardando a TI</b>\n\nEXEMPLO\\ana.souza pediu 7-Zip &lt;beta&gt;" {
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

// TestComandoTelegram: patchd-server telegram status|test. Desligado, diz; com o token, mostra
// o robô; sem canal, o test recusa; com canal, publica; os erros do Telegram vêm com o que
// fazer; o token nunca aparece na saída.
func TestComandoTelegram(t *testing.T) {
	var mu sync.Mutex
	resposta := map[string]string{}
	var publicadas []map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		metodo := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		var b map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		if metodo == "sendMessage" {
			publicadas = append(publicadas, b)
		}
		if v, ok := resposta[metodo]; ok {
			_, _ = io.WriteString(w, v)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"id":42,"is_bot":true,"first_name":"patchd Aprovações","username":"ti_patchd_bot","message_id":7,"chat":{"id":-100,"type":"channel"}}}`)
	}))
	defer srv.Close()
	antes := telegramCLIOptions
	telegramCLIOptions = telegram.Options{HTTP: srv.Client(), BaseURL: srv.URL}
	defer func() { telegramCLIOptions = antes }()
	roda := func(env map[string]string, args ...string) (int, string, string) {
		var out, errb strings.Builder
		code := run(append([]string{"telegram"}, args...), lookDe(env), &out, &errb)
		if strings.Contains(out.String()+errb.String(), tokenDeTeste) {
			t.Errorf("token na saída de %v", args)
		}
		return code, out.String(), errb.String()
	}
	if code, _, e := roda(nil, "outro"); code != exitConfig || !strings.Contains(e, "uso: patchd-server telegram") {
		t.Errorf("uso: %d %s", code, e)
	}
	if code, o, _ := roda(nil, "status"); code != exitOK || !strings.Contains(o, "Telegram desligado") {
		t.Errorf("desligado: %d %s", code, o)
	}
	if code, _, _ := roda(nil, "test"); code != exitConfig {
		t.Errorf("test desligado: %d", code)
	}
	env := map[string]string{"PATCHD_TELEGRAM_TOKEN": tokenDeTeste}
	if code, o, _ := roda(env, "status"); code != exitOK || !strings.Contains(o, "robô: @ti_patchd_bot") || !strings.Contains(o, "canal dos avisos: nenhum") {
		t.Errorf("status sem canal: %d %s", code, o)
	}
	if code, _, e := roda(env, "test"); code != exitConfig || !strings.Contains(e, "sem canal") {
		t.Errorf("test sem canal: %d %s", code, e)
	}
	env["PATCHD_TELEGRAM_CHAT"] = "-1001234567890"
	if code, o, e := roda(env, "test"); code != exitOK || !strings.Contains(o, "mensagem de teste publicada") {
		t.Fatalf("test: %d %s %s", code, o, e)
	}
	if len(publicadas) != 1 || publicadas[0]["chat_id"] != "-1001234567890" || !strings.Contains(publicadas[0]["text"].(string), "patchd: mensagem de teste") {
		t.Errorf("mensagem: %+v", publicadas)
	}
	mu.Lock()
	resposta["sendMessage"] = `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`
	mu.Unlock()
	if code, _, e := roda(env, "test"); code != exitRuntime || !strings.Contains(e, "adicione o robô ao canal") {
		t.Errorf("canal inexistente: %d %s", code, e)
	}
	mu.Lock()
	resposta["sendMessage"] = `{"ok":false,"error_code":403,"description":"Forbidden: bot is not a member of the channel chat"}`
	mu.Unlock()
	if code, _, e := roda(env, "test"); code != exitRuntime || !strings.Contains(e, "torne-o administrador") {
		t.Errorf("sem permissão: %d %s", code, e)
	}
	mu.Lock()
	resposta["getMe"] = `{"ok":false,"error_code":401,"description":"Unauthorized"}`
	mu.Unlock()
	if code, _, e := roda(env, "status"); code != exitRuntime || !strings.Contains(e, "o token não vale") {
		t.Errorf("token inválido: %d %s", code, e)
	}
	// Sem conexão: a dica da rede.
	srv.Close()
	if code, _, e := roda(env, "status"); code != exitRuntime || !strings.Contains(e, "api.telegram.org:443") {
		t.Errorf("sem rede: %d %s", code, e)
	}
}
