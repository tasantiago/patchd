package api_test

import (
	"context"
	"encoding/base32"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O atendimento no robô: só com o parâmetro ligado; faz o que faz no painel; o que é do admin é
// recusado no toque, na confirmação e no código, mesmo com o botão de outra pessoa; quem perde o
// perfil perde o robô.
func TestAtendimentoNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{api.HelpKey: api.HelpNoDiag}}
	r := novoRobo(t, api.WithSettings(par))
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	checkinCom(t, r.h, cred, posturaWin(func(p *protocol.Posture) { p.Firewall.Enabled = bp(false) }))
	_ = r.st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix, protocol.CapabilityMessage})
	pedeAjuda(t, r.h, cred, contaAna, "impressora", "não imprime")
	perfil := func(p string) {
		t.Helper()
		if err := r.st.SetTelegramRole(ctx, panel.SourceAD, "thyago", p); err != nil {
			t.Fatal(err)
		}
	}
	// Os botões que o admin deixou na conversa (a conta mudou de perfil).
	reiniciar := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Reiniciar")
	seguranca := tgBotao(r.toca(t, tgBotao(r.diz(t, "/maquina 92fc3b93"), "Segurança")), "Ligar o firewall")
	if reiniciar == "" || seguranca == "" {
		t.Fatal("o admin vê tudo", reiniciar, seguranca)
	}
	perfil(panel.RoleSupport)
	if s := tgTexto(r.diz(t, "/maquina 92fc3b93")); !strings.Contains(s, "ainda não atende o perfil atendimento") || strings.Contains(s, "Windows") {
		t.Errorf("parâmetro desligado:\n%s", s)
	}
	par.muda(api.TelegramSupportKey, "1")
	cs := r.diz(t, "/maquina 92fc3b93")
	for _, tem := range []string{"Diagnóstico", "Correções rápidas", "Recado na tela", "Segurança", "Anotar"} {
		if tgBotao(cs, tem) == "" {
			t.Errorf("falta %q", tem)
		}
	}
	for _, nao := range []string{"Reiniciar", "Instalar", "Executar", "Terminal"} {
		if tgBotao(cs, nao) != "" {
			t.Errorf("%q é do admin", nao)
		}
	}
	if b := tgBotao(r.toca(t, tgBotao(cs, "Segurança")), "Ligar o firewall"); b != "" {
		t.Error("a correção de segurança é do admin")
	}
	for _, op := range []string{"m:", "a:", "c:"} {
		for _, b := range []string{reiniciar, seguranca} {
			if s := tgTexto(r.toca(t, op+b[2:])); !strings.Contains(s, "Só um administrador") {
				t.Errorf("%s%s:\n%s", op, b, s)
			}
		}
	}
	for _, cmd := range []string{"/pendencias", "/avisos", "/ps dir", "/cmd dir", "/sh ls", "/fim"} {
		if s := tgTexto(r.diz(t, cmd)); !strings.Contains(s, "Só um administrador") {
			t.Errorf("%s:\n%s", cmd, s)
		}
	}
	if s := tgTexto(r.diz(t, "/ajuda")); strings.Contains(s, "/pendencias") || !strings.Contains(s, "/atendimentos") {
		t.Errorf("a ajuda do perfil:\n%s", s)
	}
	// Atende de verdade: assume, responde com o código.
	um := r.toca(t, tgBotao(r.diz(t, "/atendimentos"), "nº 1"))
	dois := r.toca(t, tgBotao(um, "Assumir"))
	r.toca(t, tgBotao(dois, "Responder"))
	r.diz(t, "Já olhei a fila")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "respondeu o pedido nº 1") {
		t.Errorf("%s", s)
	}
	// O perfil cai com a ação esperando o código: nada acontece.
	r.toca(t, tgBotao(r.diz(t, "/maquina 92fc3b93"), "Anotar"))
	r.diz(t, "nota")
	perfil(panel.RoleRead)
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 1))); !strings.Contains(s, "não é admin") {
		t.Errorf("%s", s)
	}
	if n, _ := r.st.MachineNotes(ctx, maqWin); len(n) != 0 {
		t.Errorf("%+v", n)
	}
}

// Meu Telegram: o atendimento cadastra e vincula a própria conta; não desfaz a de outro; a leitura
// e o parâmetro desligado não têm como. O login atualiza o perfil do vínculo.
func TestMeuTelegram(t *testing.T) {
	ctx := context.Background()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{}}
	r := novoRobo(t, api.WithSettings(par))
	abreSessaoDe(t, r.st, sessaoN1, "bia.lima", panel.RoleSupport)
	ver := func(sessao string) string {
		return pagina(r.h, "GET", "/painel/telegram", sessao, nil).Body.String()
	}
	manda := func(sessao, acao string, v url.Values) (int, string, string) {
		x := pagina(r.h, "POST", "/painel/telegram/"+acao, sessao, v)
		loc, _ := url.QueryUnescape(x.Header().Get("Location"))
		return x.Code, loc, x.Body.String()
	}
	if b := ver(sessaoN1); !strings.Contains(b, "ainda não atende o perfil atendimento") || strings.Contains(b, "Mostrar o QR") || strings.Contains(b, `href="/painel/telegram"`) {
		t.Error("desligado")
	}
	if _, loc, _ := manda(sessaoN1, "autenticador/novo", nil); !strings.HasPrefix(loc, "/painel/telegram?telegram-erro=n1-desligado") {
		t.Error(loc)
	}
	par.muda(api.TelegramSupportKey, "1")
	if b := ver(sessaoTeste); !strings.Contains(b, "O perfil leitura não usa") {
		t.Error("leitura")
	}
	if c, _, _ := manda(sessaoTeste, "autenticador/novo", nil); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	if loc := pagina(r.h, "GET", "/painel/telegram", sessaoAdmin, nil).Header().Get("Location"); loc != "/painel/configuracao?aba=telegram" {
		t.Errorf("admin: %q", loc)
	}
	if b := ver(sessaoN1); !strings.Contains(b, "Mostrar o QR") || !strings.Contains(b, `href="/painel/telegram"`) || strings.Contains(b, "thyago") {
		t.Error("ligado: a própria conta, e só ela")
	}
	_, _, b := manda(sessaoN1, "autenticador/novo", nil)
	selado := regexp.MustCompile(`name="selado" value="([^"]+)"`).FindStringSubmatch(b)
	chave := regexp.MustCompile(`totp-chave">([^<]+)<`).FindStringSubmatch(b)
	if selado == nil || chave == nil || !strings.Contains(b, "Meu Telegram") {
		t.Fatal("o QR sai na página da pessoa")
	}
	cod := codigoAgora(segredoDoTexto(t, chave[1]), 0)
	if _, loc, _ := manda(sessaoN1, "autenticador", url.Values{"selado": {selado[1]}, "codigo": {cod}}); loc != "/painel/telegram?telegram=autenticador" {
		t.Fatal(loc)
	}
	if _, _, b := manda(sessaoN1, "codigo", nil); !strings.Contains(b, "/vincular") {
		t.Error("o código")
	}
	papel := func(user string) string {
		l, _ := r.st.TelegramLinks(ctx)
		for _, x := range l {
			if x.Username == user {
				return x.Role
			}
		}
		return "?"
	}
	if papel("bia.lima") != panel.RoleSupport || papel("thyago") != panel.RoleAdmin {
		t.Error(papel("bia.lima"), papel("thyago"))
	}
	if c, _, _ := manda(sessaoN1, "desvincular", url.Values{"source": {panel.SourceAD}, "usuario": {"thyago"}}); c != http.StatusForbidden || papel("thyago") == "?" {
		t.Errorf("a conta de outro: %d", c)
	}
	if ev, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "acesso.negado"}); len(ev) == 0 {
		t.Error("trilha")
	}
	if _, loc, _ := manda(sessaoN1, "desvincular", url.Values{"source": {panel.SourceLocal}, "usuario": {"bia.lima"}}); !strings.HasPrefix(loc, "/painel/telegram?") || papel("bia.lima") != "?" {
		t.Error(loc)
	}
}

// segredoDoTexto lê a chave como a pessoa a digita no aplicativo.
func segredoDoTexto(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// parametrosVivos: parâmetros que mudam com o robô rodando ao lado.
type parametrosVivos struct {
	parametrosFixos
	mu sync.RWMutex
}

func (p *parametrosVivos) Value(k string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.parametrosFixos.Value(k)
}

func (p *parametrosVivos) muda(k, v string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.parametrosFixos[k] = v
}
