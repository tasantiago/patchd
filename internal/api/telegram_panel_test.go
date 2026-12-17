package api_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/totp"
)

// tgFalso: o robô com um token de mentira (a aba não fala com o Telegram).
type tgFalso struct {
	c    *telegram.Client
	chat string
}

func (f *tgFalso) Client() *telegram.Client { return f.c }
func (f *tgFalso) Chat() string             { return f.chat }

func novoTGFalso(t *testing.T, chat string) *tgFalso {
	t.Helper()
	c, err := telegram.New("123456789:"+strings.Repeat("A", 35), telegram.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return &tgFalso{c: c, chat: chat}
}

// chaveDeTeste: a chave mestra das integrações dos testes.
func chaveDeTeste(t *testing.T) []byte {
	t.Helper()
	k, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// TestAbaTelegram (docs/telegram.md): o admin cadastra o autenticador pelo QR (confirmado com
// um código certo; o segredo fica selado), gera o código de uso único (só na resposta, nunca na
// URL nem no banco em claro), vê o vínculo e desfaz; leitura não mexe.
func TestAbaTelegram(t *testing.T) {
	ctx := context.Background()
	const cfg = "/painel/configuracao?aba=telegram"
	chave := chaveDeTeste(t)
	h, st, log := ambientePaginas(t, api.WithTelegram(novoTGFalso(t, "@alertas_exemplo"), chave, "", nil))

	b := pagina(h, "GET", cfg, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"Robô de aprovação", "ligado · alertas no canal", "Cadastrar o autenticador", "Mostrar o QR", "Nenhuma conta",
		`href="/painel/configuracao?aba=telegram"`} {
		if !strings.Contains(b, quer) {
			t.Fatalf("aba sem %q:\n%s", quer, b)
		}
	}
	if strings.Contains(b, "Gerar código") {
		t.Error("botão do código antes do autenticador")
	}
	if r := pagina(h, "GET", cfg, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura vê a aba: %d", r.Code)
	}
	if r := pagina(h, "POST", "/painel/configuracao/telegram/autenticador/novo", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura cadastra: %d", r.Code)
	}
	if r := local(pagina(h, "POST", "/painel/configuracao/telegram/codigo", sessaoAdmin, url.Values{})); r != cfg+"&telegram-erro=sem-autenticador" {
		t.Errorf("código sem autenticador: %s", r)
	}
	// O QR: SVG montado no servidor, sem style; a chave para digitar; o segredo selado no formulário.
	r := pagina(h, "POST", "/painel/configuracao/telegram/autenticador/novo", sessaoAdmin, url.Values{})
	body := r.Body.String()
	chaveTxt := regexp.MustCompile(`<code class="totp-chave">([A-Z2-7 ]+)</code>`).FindStringSubmatch(body)
	selado := regexp.MustCompile(`name="selado" value="([A-Za-z0-9_-]+)"`).FindStringSubmatch(body)
	if r.Code != http.StatusOK || r.Header().Get("Cache-Control") != "no-store" || chaveTxt == nil || selado == nil ||
		!strings.Contains(body, `<svg xmlns="http://www.w3.org/2000/svg"`) || strings.Contains(body, " style=") {
		t.Fatalf("QR: %d %v\n%s", r.Code, r.Header(), body)
	}
	segredo, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ReplaceAll(chaveTxt[1], " ", ""))
	if err != nil || len(segredo) != totp.SecretLen {
		t.Fatalf("chave: %v", err)
	}
	if links, _ := st.TelegramLinks(ctx); len(links) != 0 {
		t.Fatalf("gravou antes de confirmar: %+v", links)
	}
	confirma := func(sel, codigo string) *httptest.ResponseRecorder {
		return pagina(h, "POST", "/painel/configuracao/telegram/autenticador", sessaoAdmin, url.Values{"selado": {sel}, "codigo": {codigo}})
	}
	agora := totp.Step(time.Now())
	errado := totp.Code(segredo, agora+5)
	if r := confirma(selado[1], errado); r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), "O código não confere") ||
		!strings.Contains(r.Body.String(), selado[1]) {
		t.Fatalf("código errado: %d\n%s", r.Code, r.Body.String())
	}
	if r := local(confirma("lixo", totp.Code(segredo, agora))); r != cfg+"&telegram-erro=cadastro-vencido" {
		t.Errorf("selado inválido: %s", r)
	}
	if r := local(confirma(selado[1], totp.Code(segredo, agora))); r != cfg+"&telegram=autenticador" {
		t.Fatalf("confirmar: %s", r)
	}
	links, _ := st.TelegramLinks(ctx)
	if len(links) != 1 || links[0].Username != "thyago" || links[0].Source != panel.SourceAD || !links[0].HasTOTP ||
		bytes.Contains(links[0].TOTPSecret, segredo) || links[0].TOTPStep < agora {
		t.Fatalf("banco: %+v", links)
	}
	if b := pagina(h, "GET", cfg, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Cadastrado em") || !strings.Contains(b, "Cadastrar de novo") ||
		strings.Contains(b, chaveTxt[1]) {
		t.Errorf("depois do cadastro:\n%s", b)
	}

	r = pagina(h, "POST", "/painel/configuracao/telegram/codigo", sessaoAdmin, url.Values{})
	m := regexp.MustCompile(`/vincular ([A-Z2-9]{10})`).FindStringSubmatch(r.Body.String())
	if r.Code != http.StatusOK || m == nil || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("código: %d %v\n%s", r.Code, r.Header(), r.Body.String())
	}
	code := m[1]
	if strings.Contains(log.String(), code) || strings.Contains(log.String(), chaveTxt[1][:9]) {
		t.Error("código ou chave no log")
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{})
	for _, e := range ev {
		if strings.Contains(e.Detail+e.Target, code) || strings.Contains(e.Detail, chaveTxt[1][:9]) {
			t.Errorf("segredo na trilha: %+v", e)
		}
	}
	if b := pagina(h, "GET", cfg, sessaoAdmin, nil).Body.String(); strings.Contains(b, code) || !strings.Contains(b, "esperando o <code>/vincular</code>") {
		t.Errorf("código de novo na página ou sem a espera:\n%s", b)
	}
	// O robô consome o código (G4); aqui, direto no banco, com o hash em maiúsculas.
	if _, err := st.ConsumeTelegramCode(ctx, "x", 77, "Ana", time.Now()); err == nil {
		t.Error("código errado vinculou")
	}
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash(" "+strings.ToLower(code)+" "), 77, "Ana Souza", time.Now()); err != nil {
		t.Fatalf("consumir: %v", err)
	}
	if b := pagina(h, "GET", cfg, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Vinculada a <strong>Ana Souza</strong>") || !strings.Contains(b, "1 ativa(s)") {
		t.Errorf("vínculo na página:\n%s", b)
	}
	// Outro admin desfaz; a leitura não.
	des := url.Values{"source": {panel.SourceAD}, "usuario": {"thyago"}}
	if r := pagina(h, "POST", "/painel/configuracao/telegram/desvincular", sessaoTeste, des); r.Code != http.StatusForbidden {
		t.Errorf("leitura desvincula: %d", r.Code)
	}
	if r := local(pagina(h, "POST", "/painel/configuracao/telegram/desvincular", sessaoAdmin, des)); r != cfg+"&de=thyago&telegram=desvinculado" {
		t.Fatalf("desvincular: %s", r)
	}
	if _, ok, _ := st.TelegramLinkByID(ctx, 77); ok {
		t.Error("vínculo continua")
	}
	if r := local(pagina(h, "POST", "/painel/configuracao/telegram/desvincular", sessaoAdmin, des)); r != cfg+"&telegram-erro=inexistente" {
		t.Errorf("de novo: %s", r)
	}
	for _, acao := range []string{"telegram.autenticador", "telegram.codigo", "telegram.desvincular"} {
		if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: acao}); len(ev) != 1 {
			t.Errorf("trilha %s: %+v", acao, ev)
		}
	}
}

// TestAbaTelegramSemRobo: sem token e sem a chave mestra, a aba explica; o código e o
// cadastro do autenticador são recusados.
func TestAbaTelegramSemRobo(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	b := pagina(h, "GET", "/painel/configuracao?aba=telegram", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Robô desligado") || !strings.Contains(b, "PATCHD_TELEGRAM_TOKEN") || !strings.Contains(b, "PATCHD_INTEGRATIONS_KEY_FILE") {
		t.Fatalf("aba:\n%s", b)
	}
	if r := local(pagina(h, "POST", "/painel/configuracao/telegram/autenticador/novo", sessaoAdmin, url.Values{})); r != "/painel/configuracao?aba=telegram&telegram-erro=sem-chave" {
		t.Errorf("cadastro sem chave: %s", r)
	}
	if r := local(pagina(h, "POST", "/painel/configuracao/telegram/codigo", sessaoAdmin, url.Values{})); r != "/painel/configuracao?aba=telegram&telegram-erro=sem-robo" {
		t.Errorf("código sem robô: %s", r)
	}
}

// O quadro do canal na aba e o botão Mandar mensagem de teste: só admin; sem canal, avisa; com
// canal, publica, mostra a entrega e fica na auditoria.
func TestCanalNaAbaTelegram(t *testing.T) {
	const cfg = "/painel/configuracao?aba=telegram"
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("E", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	sem, _, _ := ambientePaginas(t, api.WithTelegram(&tgFalso{c: c}, chaveDeTeste(t), "", nil))
	if b := pagina(sem, "GET", cfg, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Sem canal, as aprovações novas, o resumo das pendências e os alertas não saem") {
		t.Errorf("aba sem o aviso de canal vazio:\n%s", b)
	}
	if r := local(pagina(sem, "POST", "/painel/configuracao/telegram/canal-teste", sessaoAdmin, url.Values{})); !strings.Contains(r, "telegram-erro=sem-canal") {
		t.Errorf("teste sem canal: %s", r)
	}
	h, st, _ := ambientePaginas(t, api.WithTelegram(&tgFalso{c: c, chat: "@alertas_exemplo"}, chaveDeTeste(t), "", nil))
	b := pagina(h, "GET", cfg, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"Canal dos avisos", "<code>@alertas_exemplo</code>", "Mandar mensagem de teste", "às 08:00", "Nenhuma mensagem mandada ao canal"} {
		if !strings.Contains(b, quer) {
			t.Errorf("quadro sem %q", quer)
		}
	}
	if r := pagina(h, "POST", "/painel/configuracao/telegram/canal-teste", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura mandou o teste: %d", r.Code)
	}
	if r := local(pagina(h, "POST", "/painel/configuracao/telegram/canal-teste", sessaoAdmin, url.Values{})); !strings.Contains(r, "telegram=canal-ok") {
		t.Fatalf("teste: %s", r)
	}
	var achou bool
	for _, ch := range f.todas() {
		if ch.Metodo == "sendMessage" && ch.P["chat_id"] == "@alertas_exemplo" && strings.Contains(ch.P["text"].(string), "mensagem de teste") {
			achou = true
		}
	}
	if !achou {
		t.Errorf("a mensagem de teste não saiu: %+v", f.todas())
	}
	ev, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "telegram.canal_teste"})
	if len(ev) != 1 || ev[0].Target != "@alertas_exemplo" || ev[0].Detail != "publicada" {
		t.Errorf("auditoria: %+v", ev)
	}
}
