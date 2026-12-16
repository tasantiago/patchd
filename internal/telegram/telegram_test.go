package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const tokenTeste = "123456789:AAH-tokenDeTesteNuncaReal_0123456789ab"

// falso: a Bot API de mentira, que guarda os pedidos.
type falso struct {
	mu       sync.Mutex
	pedidos  []string
	corpos   []map[string]any
	resposta func(method string) (int, string)
}

func (f *falso) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pedidos = append(f.pedidos, r.URL.Path)
	var b map[string]any
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &b)
	f.corpos = append(f.corpos, b)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	code, body := 200, `{"ok":true,"result":true}`
	if f.resposta != nil {
		code, body = f.resposta(method)
	}
	w.WriteHeader(code)
	_, _ = io.WriteString(w, body)
}

func clienteTeste(t *testing.T, f *falso) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	c, err := New(tokenTeste, Options{HTTP: srv.Client(), BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTokenEEnderecos(t *testing.T) {
	for _, ruim := range []string{"", "abc", "123:curto", "123456789:" + strings.Repeat("a", 80), "12345678:tem espaço no meio do token aqui!!"} {
		if _, err := New(ruim, Options{}); err == nil {
			t.Errorf("token %q aceito", ruim)
		}
	}
	if _, err := New(tokenTeste, Options{BaseURL: "https://evil.exemplo.local"}); err == nil {
		t.Error("endereço alternativo fora do loopback aceito")
	}
	if _, err := New(tokenTeste, Options{BaseURL: "http://127.0.0.1:1"}); err == nil {
		t.Error("endereço alternativo sem https aceito")
	}
	for _, ok := range []string{"-1001234567890", "@canal_da_ti"} {
		if _, err := ChatTarget(ok); err != nil {
			t.Errorf("canal %q recusado: %v", ok, err)
		}
	}
	for _, ruim := range []string{"", "0", "@ab", "canal", "@com espaço"} {
		if _, err := ChatTarget(ruim); err == nil {
			t.Errorf("canal %q aceito", ruim)
		}
	}
}

// O pedido vai para /bot<token>/<método> com JSON; a mensagem sai em HTML e cortada.
func TestMandaMensagemComBotoes(t *testing.T) {
	f := &falso{resposta: func(string) (int, string) {
		return 200, `{"ok":true,"result":{"message_id":42,"chat":{"id":-100,"type":"channel"},"text":"x"}}`
	}}
	c := clienteTeste(t, f)
	longo := Plain(strings.Repeat("é", MaxText+50))
	m, err := c.SendMessage(context.Background(), "-100", longo, Keyboard{{{Text: "Aprovar", Data: "a:1"}}})
	if err != nil || m.MessageID != 42 {
		t.Fatalf("%+v %v", m, err)
	}
	if f.pedidos[0] != "/bot"+tokenTeste+"/sendMessage" {
		t.Errorf("caminho: %s", f.pedidos[0])
	}
	b := f.corpos[0]
	if b["parse_mode"] != "HTML" {
		t.Error("mensagem sem o HTML")
	}
	if txt, _ := b["text"].(string); len([]rune(txt)) != MaxText || !strings.HasSuffix(txt, "…") {
		t.Errorf("texto não cortado: %d caracteres", len([]rune(txt)))
	}
	if _, ok := b["reply_markup"]; !ok {
		t.Error("sem os botões")
	}
}

// Se o Telegram recusar a marcação, a mesma mensagem vai sem formatação.
func TestMarcacaoRecusadaVaiSemFormatacao(t *testing.T) {
	n := 0
	f := &falso{resposta: func(string) (int, string) {
		n++
		if n == 1 {
			return 400, `{"ok":false,"error_code":400,"description":"Bad Request: can't parse entities: unsupported start tag"}`
		}
		return 200, `{"ok":true,"result":{"message_id":7,"chat":{"id":1,"type":"private"},"text":"x"}}`
	}}
	c := clienteTeste(t, f)
	if _, err := c.SendMessage(context.Background(), "1", Fmt("<b>Máquina</b> %s", "nb<01> & cia"), nil); err != nil {
		t.Fatal(err)
	}
	if len(f.corpos) != 2 || f.corpos[1]["text"] != "Máquina nb<01> & cia" {
		t.Fatalf("segunda tentativa: %v", f.corpos)
	}
	if _, tem := f.corpos[1]["parse_mode"]; tem {
		t.Error("a segunda tentativa ainda com HTML")
	}
}

// O erro da API vira APIError (com o retry_after do 429); nenhum erro traz o token.
func TestErrosSemOToken(t *testing.T) {
	f := &falso{resposta: func(string) (int, string) {
		return 429, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 7 (` + tokenTeste + `)","parameters":{"retry_after":7}}`
	}}
	c := clienteTeste(t, f)
	_, err := c.SendMessage(context.Background(), "-100", Plain("oi"), nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != 429 || ae.RetryAfter != 7 {
		t.Fatalf("erro: %v", err)
	}
	if strings.Contains(err.Error(), tokenTeste) {
		t.Errorf("token no erro da API: %v", err)
	}
	// Erro de rede: o net/http põe a URL (com o token) no erro.
	morto, _ := New(tokenTeste, Options{HTTP: &http.Client{Timeout: time.Second}, BaseURL: "https://127.0.0.1:1"})
	_, err = morto.GetMe(context.Background())
	if err == nil || strings.Contains(err.Error(), tokenTeste) || strings.Contains(err.Error(), "/bot") {
		t.Errorf("erro de rede com o token ou a URL: %v", err)
	}
	// Resposta que não é JSON (um proxy no caminho).
	f.resposta = func(string) (int, string) { return 502, "<html>gateway</html>" }
	if _, err := c.GetMe(context.Background()); err == nil || !strings.Contains(err.Error(), "ilegível") {
		t.Errorf("resposta HTML: %v", err)
	}
}

// Redirecionamento não é seguido (o token iria junto).
func TestNaoSegueRedirecionamento(t *testing.T) {
	outro := 0
	destino := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { outro++ }))
	defer destino.Close()
	f := &falso{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destino.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_ = f
	c, _ := New(tokenTeste, Options{HTTP: srv.Client(), BaseURL: srv.URL})
	if _, err := c.GetMe(context.Background()); err == nil {
		t.Error("redirecionamento tratado como sucesso")
	}
	if outro != 0 {
		t.Error("o pedido (com o token) foi parar no outro servidor")
	}
}

// getUpdates pede só mensagens e botões, com o offset e a espera.
func TestBuscaNovidades(t *testing.T) {
	f := &falso{resposta: func(string) (int, string) {
		return 200, `{"ok":true,"result":[{"update_id":10,"message":{"message_id":1,"from":{"id":77,"first_name":"Ana"},"chat":{"id":77,"type":"private"},"text":"/pendencias"}},
		{"update_id":11,"callback_query":{"id":"cb1","from":{"id":77},"message":{"message_id":2,"chat":{"id":77,"type":"private"}},"data":"a:p:1"}}]}`
	}}
	c := clienteTeste(t, f)
	us, err := c.GetUpdates(context.Background(), 10, 30*time.Second)
	if err != nil || len(us) != 2 || us[0].Message.Text != "/pendencias" || us[1].CallbackQuery.Data != "a:p:1" || us[1].CallbackQuery.From.ID != 77 {
		t.Fatalf("%+v %v", us, err)
	}
	b := f.corpos[0]
	if b["offset"].(float64) != 10 || b["timeout"].(float64) != 30 {
		t.Errorf("parâmetros: %v", b)
	}
}

func TestClip(t *testing.T) {
	if Clip("curto") != "curto" {
		t.Error("texto curto mudou")
	}
	s := strings.Repeat("😀", MaxText+1)
	if c := Clip(s); len([]rune(c)) != MaxText {
		t.Errorf("corte: %d", len([]rune(c)))
	}
}
