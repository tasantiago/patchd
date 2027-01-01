package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/totp"
)

// tgChamada: um pedido do robô ao Telegram de mentira.
type tgChamada struct {
	Metodo string
	P      map[string]any
}

// tgServidor: o Telegram de mentira. O getUpdates entrega uma novidade por vez (passo); as
// outras chamadas ficam gravadas.
type tgServidor struct {
	srv     *httptest.Server
	novas   chan telegram.Update
	polls   atomic.Int64
	passos  int64
	mu      sync.Mutex
	chamads []tgChamada
	msgID   int64
}

func novoTGServidor(t *testing.T) *tgServidor {
	f := &tgServidor{novas: make(chan telegram.Update), msgID: 100}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		metodo := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		b, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(b, &p)
		w.Header().Set("Content-Type", "application/json")
		if metodo == "getUpdates" {
			f.polls.Add(1)
			select {
			case u := <-f.novas:
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []telegram.Update{u}})
			case <-r.Context().Done():
			}
			return
		}
		// O HTML de cada mensagem tem de ser válido para o Telegram; os testes conferem o texto
		// visível (sem as tags), e o HTML fica em "html".
		if txt, ok := p["text"].(string); ok && p["parse_mode"] == "HTML" {
			if err := htmlTelegramValido(txt); err != nil {
				t.Errorf("%s com HTML inválido (%v): %q", metodo, err, txt)
			}
			p["html"], p["text"] = txt, telegram.StripHTML(telegram.HTML(txt))
		}
		f.mu.Lock()
		f.chamads = append(f.chamads, tgChamada{metodo, p})
		f.msgID++
		id := f.msgID
		f.mu.Unlock()
		if metodo == "sendMessage" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": id, "chat": map[string]any{"id": 1, "type": "private"}}})
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// passo entrega a novidade e espera o robô terminar de tratá-la (o próximo getUpdates); devolve
// as chamadas feitas nesse meio tempo.
func (f *tgServidor) passo(t *testing.T, u telegram.Update) []tgChamada {
	t.Helper()
	f.mu.Lock()
	antes := len(f.chamads)
	f.mu.Unlock()
	// Cada passo gasta um getUpdates: espera o robô estar pedindo, entrega e espera o próximo
	// pedido (a novidade foi tratada).
	espera := func(n int64) {
		limite := time.Now().Add(15 * time.Second)
		for f.polls.Load() <= n {
			if time.Now().After(limite) {
				t.Fatal("o robô não pediu novidades")
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	espera(f.passos)
	f.novas <- u
	f.passos++
	espera(f.passos)
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tgChamada(nil), f.chamads[antes:]...)
}

func (f *tgServidor) todas() []tgChamada {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tgChamada(nil), f.chamads...)
}

// tgHTML: o HTML das mensagens (os links ficam nele).
func tgHTML(cs []tgChamada) string {
	var b strings.Builder
	for _, c := range cs {
		if s, ok := c.P["html"].(string); ok {
			b.WriteString(s + "\n")
		}
	}
	return b.String()
}

func tgTexto(cs []tgChamada) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(c.Metodo + ": ")
		if s, ok := c.P["text"].(string); ok {
			b.WriteString(s)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// botoes: os callback_data dos botões das chamadas.
func tgBotoes(cs []tgChamada) []string {
	var out []string
	for _, c := range cs {
		kb, _ := c.P["reply_markup"].(map[string]any)
		linhas, _ := kb["inline_keyboard"].([]any)
		for _, l := range linhas {
			for _, b := range l.([]any) {
				out = append(out, b.(map[string]any)["callback_data"].(string))
			}
		}
	}
	return out
}

func tgTem(cs []tgChamada, metodo string) bool {
	for _, c := range cs {
		if c.Metodo == metodo {
			return true
		}
	}
	return false
}

// autenticadorDeTeste cadastra o autenticador da conta (selado como o painel grava) e devolve o segredo.
func autenticadorDeTeste(t *testing.T, st interface {
	SetTelegramTOTP(ctx context.Context, source, username string, box []byte, step int64, now time.Time) error
}, chave []byte, source, user string) []byte {
	t.Helper()
	segredo := totp.NewSecret()
	box, err := api.SealTOTP(chave, source, user, segredo)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetTelegramTOTP(context.Background(), source, user, box, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	return segredo
}

// codigoAgora: o código do passo de agora mais delta (±1 vale; mais que isso, errado).
func codigoAgora(segredo []byte, delta int64) string {
	return totp.Code(segredo, totp.Step(time.Now())+delta)
}

func msgPriv(id, updateID int64, from int64, text string) telegram.Update {
	return telegram.Update{UpdateID: updateID, Message: &telegram.Message{MessageID: id, From: &telegram.User{ID: from, FirstName: "Ana"},
		Chat: telegram.Chat{ID: from, Type: "private"}, Date: time.Now().Unix(), Text: text}}
}

func botao(updateID, from int64, data string, msgID int64, privado bool) telegram.Update {
	chat := telegram.Chat{ID: from, Type: "private"}
	if !privado {
		chat = telegram.Chat{ID: -1001234567890, Type: "channel"}
	}
	return telegram.Update{UpdateID: updateID, CallbackQuery: &telegram.CallbackQuery{ID: "cb", From: telegram.User{ID: from, FirstName: "Ana"},
		Message: &telegram.Message{MessageID: msgID, Chat: chat}, Data: data}}
}

// TestRoboDeAprovacao (docs/telegram.md): vincular com o código (apagado do chat), listar,
// confirmar, código do autenticador errado (apagado, nada aprovado), certo: a aprovação do painel, na trilha
// como da conta, "via Telegram". Grupo é ignorado; quem não é vinculado não aprova; o canal
// recebe a correção explorada com o botão, uma vez.
func TestRoboDeAprovacao(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, err := telegram.New("123456789:"+strings.Repeat("A", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	// Sem parâmetros, o resumo das pendências e o relatório da semana ficam desligados: perto das 8h, ou
	// na segunda, eles contariam como avisos do canal.
	h, st, log := ambientePaginas(t, api.WithSettings(parametrosFixos{}), api.WithTelegram(&tgFalso{c: c, chat: "@alertas_exemplo"}, chave, "", func(r func(context.Context) error) { run = r }))
	_ = h
	if run == nil {
		t.Fatal("o robô não foi entregue para rodar")
	}
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	const code = "ABCDEFGH23"
	if err := st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash(code), time.Now().Add(10*time.Minute), time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() {
		cancel()
		if err := <-fim; err != nil {
			t.Errorf("robô: %v", err)
		}
	}()
	const ana, intruso = 4242, 777

	// O canal recebeu a correção explorada (o curl do ambiente), com o botão, antes de tudo.
	f.passo(t, msgPriv(1, 1, intruso, "/ajuda"))
	cs := f.todas() // o aviso do canal pode sair antes de o primeiro passo começar a contar
	canal := tgTexto(cs)
	if !strings.Contains(canal, "1 aprovação pendente") || !strings.Contains(canal, "curl → 8.18.0-1ubuntu2.10") || !strings.Contains(canal, "EXPLORADA") {
		t.Fatalf("canal:\n%s", canal)
	}
	if !strings.Contains(canal, "/vincular código") {
		t.Errorf("ajuda:\n%s", canal)
	}
	doCanal := tgBotoes(cs)
	if len(doCanal) == 0 || !strings.HasPrefix(doCanal[0], "a:") || len(doCanal[0]) > telegram.MaxButtonData {
		t.Fatalf("botões do canal: %v", doCanal)
	}
	// Quem não é vinculado não lista nem aprova.
	if cs := f.passo(t, msgPriv(2, 2, intruso, "/pendencias")); !strings.Contains(tgTexto(cs), "não está vinculado") {
		t.Errorf("intruso lista:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, botao(3, intruso, doCanal[0], 50, false)); tgTem(cs, "sendMessage") {
		t.Errorf("intruso aprova pelo canal:\n%s", tgTexto(cs))
	}
	// Grupo: ignorado.
	g := msgPriv(4, 4, ana, "/vincular "+code)
	g.Message.Chat = telegram.Chat{ID: -100555, Type: "group"}
	if cs := f.passo(t, g); len(cs) != 0 {
		t.Errorf("grupo atendido:\n%s", tgTexto(cs))
	}
	// Código errado, depois o certo (em minúsculas): a mensagem é apagada nos dois.
	if cs := f.passo(t, msgPriv(5, 5, ana, "/vincular ERRADO1234")); !tgTem(cs, "deleteMessage") || !strings.Contains(tgTexto(cs), "Código inválido") {
		t.Errorf("código errado:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, msgPriv(6, 6, ana, "/vincular "+strings.ToLower(code))); !tgTem(cs, "deleteMessage") || !strings.Contains(tgTexto(cs), "Vinculado à conta thyago") {
		t.Fatalf("vincular:\n%s", tgTexto(cs))
	}
	// A lista, com o botão do curl.
	cs = f.passo(t, msgPriv(7, 7, ana, "/pendencias"))
	lista := tgTexto(cs)
	if !strings.Contains(lista, "Correções do sistema sem aprovação (1)") || !strings.Contains(lista, "curl → 8.18.0-1ubuntu2.10") {
		t.Fatalf("lista:\n%s", lista)
	}
	bs := tgBotoes(cs)
	if len(bs) != 1 {
		t.Fatalf("botões: %v", bs)
	}
	tok := strings.TrimPrefix(bs[0], "a:")
	// Aprovar → confirmação → Confirmar → código errado: apagado, nada aprovado.
	pedeCodigo := func(upd int64) {
		t.Helper()
		cs := f.passo(t, botao(upd, ana, "a:"+tok, 60, true))
		if !strings.Contains(tgTexto(cs), "Aprovar como thyago?") || len(tgBotoes(cs)) != 2 {
			t.Fatalf("confirmação:\n%s %v", tgTexto(cs), tgBotoes(cs))
		}
		if cs := f.passo(t, botao(upd+1, ana, "c:"+tok, 61, true)); !strings.Contains(tgTexto(cs), "Envie o código de 6 dígitos") {
			t.Fatalf("pedir o código:\n%s", tgTexto(cs))
		}
	}
	pedeCodigo(8)
	cs = f.passo(t, msgPriv(10, 10, ana, codigoAgora(segredo, 7)))
	if !tgTem(cs, "deleteMessage") || !strings.Contains(tgTexto(cs), "Código errado") {
		t.Fatalf("código errado:\n%s", tgTexto(cs))
	}
	if ap, _ := st.PatchApprovals(ctx); len(ap) != 0 {
		t.Fatalf("aprovado com código errado: %+v", ap)
	}
	// Código sem nada esperando (desistiu): apagado mesmo assim.
	if cs := f.passo(t, msgPriv(41, 41, ana, "/cancelar")); !strings.Contains(tgTexto(cs), "ancelad") {
		t.Errorf("cancelar depois do código errado:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, msgPriv(11, 11, ana, codigoAgora(segredo, 0))); !tgTem(cs, "deleteMessage") || !strings.Contains(tgTexto(cs), "Nada esperando o código") {
		t.Errorf("código solto:\n%s", tgTexto(cs))
	}
	pedeCodigo(12)
	usado := codigoAgora(segredo, 0)
	cs = f.passo(t, msgPriv(14, 14, ana, usado))
	if !tgTem(cs, "deleteMessage") || !strings.Contains(tgTexto(cs), "Aprovado por thyago.") {
		t.Fatalf("código certo:\n%s", tgTexto(cs))
	}
	ap, _ := st.PatchApprovals(ctx)
	if len(ap) != 1 || ap[0].Item != "curl" || ap[0].FixedIn != "8.18.0-1ubuntu2.10" || ap[0].ApprovedBy != "thyago" || ap[0].Note != "via Telegram" {
		t.Fatalf("aprovação: %+v", ap)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "patch.aprovar"})
	if len(ev) != 1 || ev[0].Username != "thyago" || ev[0].Remote != "telegram" || !strings.Contains(ev[0].Detail, "via Telegram") {
		t.Errorf("trilha: %+v", ev)
	}
	for _, acao := range []string{"telegram.vincular", "telegram.codigo_errado"} {
		if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: acao}); len(ev) != 1 {
			t.Errorf("trilha %s: %+v", acao, ev)
		}
	}
	// O mesmo código não vale de novo (nem dentro dos 30 s).
	pedeCodigo(30)
	if cs := f.passo(t, msgPriv(32, 32, ana, usado)); !strings.Contains(tgTexto(cs), "Este código já foi usado") {
		t.Errorf("código reusado:\n%s", tgTexto(cs))
	}
	// De novo pelo botão do canal: já aprovado, sem segunda aprovação.
	if cs := f.passo(t, botao(15, ana, doCanal[0], 50, false)); !strings.Contains(tgTexto(cs), "Aprovar como thyago?") {
		t.Fatalf("canal → privado:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, botao(16, ana, "c:"+strings.TrimPrefix(doCanal[0], "a:"), 70, true)); !strings.Contains(tgTexto(cs), "Envie o código de 6 dígitos") {
		t.Fatalf("pedir o código:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, msgPriv(17, 17, ana, codigoAgora(segredo, 1))); !strings.Contains(tgTexto(cs), "Já estava aprovado") {
		t.Errorf("de novo:\n%s", tgTexto(cs))
	}
	// Desvincular pelo robô corta na hora.
	if cs := f.passo(t, msgPriv(18, 18, ana, "/desvincular")); !strings.Contains(tgTexto(cs), "Vínculo desfeito") {
		t.Errorf("desvincular:\n%s", tgTexto(cs))
	}
	if cs := f.passo(t, msgPriv(19, 19, ana, "/pendencias")); !strings.Contains(tgTexto(cs), "não está vinculado") {
		t.Errorf("depois de desvincular:\n%s", tgTexto(cs))
	}
	// Nem o código de vínculo nem o do autenticador vão para o log; o canal recebeu um aviso só.
	if l := log.String(); strings.Contains(l, usado) || strings.Contains(l, code) || strings.Contains(l, strings.Repeat("A", 35)) {
		t.Error("segredo no log")
	}
	n := 0
	for _, c := range f.todas() {
		if c.Metodo == "sendMessage" && c.P["chat_id"] == "@alertas_exemplo" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("avisos no canal: %d", n)
	}
}

// TestRoboTravaComCodigoErrado: cinco códigos errados travam o vínculo; nem o certo passa.
func TestRoboTravaComCodigoErrado(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("B", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, st, _ := ambientePaginas(t, api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("ZZZZZZZZ22"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("ZZZZZZZZ22"), 99, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()
	tok := strings.TrimPrefix(tgBotoes(f.passo(t, msgPriv(1, 1, 99, "/pendencias")))[0], "a:")
	var u int64 = 2
	tenta := func(pin string) string {
		f.passo(t, botao(u, 99, "a:"+tok, 10, true))
		f.passo(t, botao(u+1, 99, "c:"+tok, 11, true))
		cs := f.passo(t, msgPriv(u+2, u+2, 99, pin))
		u += 3
		return tgTexto(cs)
	}
	for i := 0; i < 4; i++ {
		if s := tenta(codigoAgora(segredo, 7)); !strings.Contains(s, "Código errado. Nada foi aprovado") {
			t.Fatalf("erro %d:\n%s", i+1, s)
		}
	}
	if s := tenta(codigoAgora(segredo, 7)); !strings.Contains(s, "travado por 15 minutos") {
		t.Fatalf("quinto erro:\n%s", s)
	}
	if s := tenta(codigoAgora(segredo, 0)); !strings.Contains(s, "Travado por código errado") {
		t.Fatalf("certo travado:\n%s", s)
	}
	if ap, _ := st.PatchApprovals(ctx); len(ap) != 0 {
		t.Fatalf("aprovado travado: %+v", ap)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "telegram.bloqueado"}); len(ev) != 1 {
		t.Errorf("trilha: %+v", ev)
	}
}

// htmlTelegramValido: só as tags que o Telegram aceita, todas fechadas na ordem, e nenhum "<"
// ou "&" solto (o que veio de fora tem de chegar escapado).
func htmlTelegramValido(s string) error {
	aceitas := map[string]bool{"b": true, "i": true, "u": true, "s": true, "code": true, "pre": true, "a": true, "blockquote": true, "tg-spoiler": true}
	var abertas []string
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			end := strings.IndexByte(s[i:], ';')
			if end < 0 || !regexp.MustCompile(`^&(amp|lt|gt|quot|#\d+);$`).MatchString(s[i:i+end+1]) {
				return fmt.Errorf("& solto na posição %d", i)
			}
		case '>':
			return fmt.Errorf("> solto na posição %d", i)
		case '<':
			end := strings.IndexByte(s[i:], '>')
			if end < 0 {
				return fmt.Errorf("< sem fim na posição %d", i)
			}
			tag := s[i+1 : i+end]
			fecha := strings.HasPrefix(tag, "/")
			nome := strings.Fields(strings.TrimPrefix(tag, "/"))
			if len(nome) == 0 || !aceitas[nome[0]] {
				return fmt.Errorf("tag %q", tag)
			}
			if fecha {
				if len(abertas) == 0 || abertas[len(abertas)-1] != nome[0] {
					return fmt.Errorf("fecha %q fora de ordem", nome[0])
				}
				abertas = abertas[:len(abertas)-1]
			} else {
				abertas = append(abertas, nome[0])
			}
			i += end
		}
	}
	if len(abertas) > 0 {
		return fmt.Errorf("tags abertas: %v", abertas)
	}
	return nil
}
