package api_test

import (
	"context"
	"encoding/base32"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/totp"
)

// loginFator: um servidor com o usuário local "thyago" e o parâmetro do segundo fator.
type loginFator struct {
	t   *testing.T
	h   http.Handler
	st  *store.Memory
	par parametrosFixos
	log *syncBuffer
	now time.Time // parado: o código de 30 segundos não vira no meio do teste
}

func novoLoginFator(t *testing.T, modo string, comChave bool) *loginFator {
	t.Helper()
	_, st, _ := ambientePainel(t)
	l := &loginFator{t: t, st: st, par: parametrosFixos{api.SecondFactorKey: modo}, log: &syncBuffer{}, now: time.Now()}
	opts := []api.Option{api.WithSettings(l.par), api.WithClock(func() time.Time { return l.now })}
	if comChave {
		opts = append(opts, api.WithTelegram(nil, chaveDeTeste(t), "", nil))
	}
	l.h = api.New(st, slog.New(slog.NewTextHandler(l.log, nil)), opts...)
	return l
}

// agora: o código do aplicativo no relógio do servidor; delta em passos de 30 segundos.
func (l *loginFator) agora(segredo []byte, delta int64) string {
	return totp.Code(segredo, totp.Step(l.now)+delta)
}

func (l *loginFator) manda(caminho, ip string, c *http.Cookie, f url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", caminho, strings.NewReader(f.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = ip + ":40000"
	if c != nil {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	l.h.ServeHTTP(w, req)
	return w
}

func (l *loginFator) codigo(bilhete, codigo, ip string) *httptest.ResponseRecorder {
	return l.manda("/painel/entrar/codigo", ip, nil, url.Values{"bilhete": {bilhete}, "codigo": {codigo}})
}

var (
	reBilhete = regexp.MustCompile(`name="bilhete" value="([^"]+)"`)
	reChave   = regexp.MustCompile(`<code>([A-Z2-7 ]{39})</code>`)
	reReserva = regexp.MustCompile(`[A-Z2-9]{5}-[A-Z2-9]{5}-[A-Z2-9]{5}`)
)

func acha(t *testing.T, re *regexp.Regexp, w *httptest.ResponseRecorder) string {
	t.Helper()
	m := re.FindStringSubmatch(w.Body.String())
	if m == nil {
		t.Fatalf("sem %s em %d %s", re, w.Code, w.Body)
	}
	return m[len(m)-1]
}

func sessaoDe(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == "patchd_sessao" && c.Value != "" {
			return c
		}
	}
	return nil
}

func segredoDe(t *testing.T, w *httptest.ResponseRecorder) []byte {
	t.Helper()
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ReplaceAll(acha(t, reChave, w), " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Exigido: a senha certa leva ao cadastro, sem sessão; o código abre e mostra a reserva; o próximo
// login pede o código; o código não vale duas vezes; a reserva entra uma vez.
func TestSegundoFatorNoLogin(t *testing.T) {
	ctx := context.Background()
	l := novoLoginFator(t, api.FactorAdmins, true)
	w := entra(l.h, "thyago", senhaAdmin, "198.51.100.1")
	if sessaoDe(w) != nil || !strings.Contains(w.Body.String(), "Cadastre o segundo fator") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	segredo, bilhete := segredoDe(t, w), acha(t, reBilhete, w)
	if w := l.codigo(bilhete, "000000", "198.51.100.1"); w.Code != http.StatusUnprocessableEntity || sessaoDe(w) != nil {
		t.Errorf("código errado no cadastro: %d", w.Code)
	}
	w = l.codigo(bilhete, l.agora(segredo, -1), "198.51.100.1")
	reserva := reReserva.FindAllString(w.Body.String(), -1)
	if w.Code != http.StatusOK || sessaoDe(w) == nil || len(reserva) != 10 {
		t.Fatalf("cadastro: %d, %d códigos de reserva", w.Code, len(reserva))
	}
	if w := comCookie(l.h, "GET", "/painel/autenticador", sessaoDe(w)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ligado") {
		t.Errorf("a sessão do cadastro não abre o painel: %d", w.Code)
	}
	f, _, _ := l.st.PanelFactor(ctx, panel.SourceLocal, "thyago")
	if strings.Contains(string(f.Secret), string(segredo)) || strings.Contains(strings.Join(f.Codes, ""), reserva[0]) {
		t.Error("o segredo ou a reserva ficou em claro no banco")
	}
	// O bilhete do cadastro não troca o autenticador depois.
	if w := l.codigo(bilhete, l.agora(segredo, 1), "198.51.100.1"); w.Code != http.StatusConflict || sessaoDe(w) != nil {
		t.Errorf("bilhete do cadastro de novo: %d", w.Code)
	}
	w = entra(l.h, "thyago", senhaAdmin, "198.51.100.1")
	if sessaoDe(w) != nil || !strings.Contains(w.Body.String(), "Digite o código") || strings.Contains(w.Body.String(), "<svg class=\"qr") {
		t.Fatalf("login com o fator: %d %s", w.Code, w.Body)
	}
	bilhete = acha(t, reBilhete, w)
	if w := l.codigo(bilhete, l.agora(segredo, -1), "198.51.100.1"); sessaoDe(w) != nil || !strings.Contains(w.Body.String(), "já foi usado") {
		t.Errorf("o código do cadastro valeu de novo: %d", w.Code)
	}
	if w := l.codigo(bilhete, l.agora(segredo, 0), "198.51.100.1"); w.Code != http.StatusSeeOther || sessaoDe(w) == nil {
		t.Fatalf("código certo: %d %s", w.Code, w.Body)
	}
	if w := l.codigo(bilhete, l.agora(segredo, 0), "198.51.100.1"); sessaoDe(w) != nil {
		t.Error("o mesmo código abriu duas sessões")
	}
	// A reserva, em minúsculas e sem os traços, uma vez.
	r := strings.ToLower(strings.ReplaceAll(reserva[3], "-", " "))
	if w := l.codigo(bilhete, r, "198.51.100.1"); sessaoDe(w) == nil || w.Header().Get("Location") != "/painel/autenticador?reserva=9" {
		t.Errorf("reserva: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := l.codigo(bilhete, r, "198.51.100.1"); sessaoDe(w) != nil {
		t.Error("o código de reserva entrou duas vezes")
	}
	for _, a := range []string{"fator.cadastrar", "login.codigo_reserva", "login.codigo_recusado"} {
		if ev, _ := l.st.AuditEvents(ctx, store.AuditFilter{Action: a}); len(ev) == 0 || ev[0].Username != "thyago" {
			t.Errorf("trilha de %s: %+v", a, ev)
		}
	}
	if s := l.log.String(); strings.Contains(s, reserva[3]) || strings.Contains(s, l.agora(segredo, 0)) {
		t.Error("código no log")
	}
}

// Quem tem a senha e chuta o código trava, neste endereço e na conta inteira; a senha certa de novo
// não zera a conta dos códigos; e a trava vai para a auditoria, que avisa.
func TestSegundoFatorForcaBruta(t *testing.T) {
	ctx := context.Background()
	l := novoLoginFator(t, api.FactorAdmins, true)
	w := entra(l.h, "thyago", senhaAdmin, "198.51.100.1")
	segredo := segredoDe(t, w)
	_ = l.codigo(acha(t, reBilhete, w), l.agora(segredo, -1), "198.51.100.1")
	for range 5 {
		w := entra(l.h, "thyago", senhaAdmin, "203.0.113.9")
		if w := l.codigo(acha(t, reBilhete, w), "123", "203.0.113.9"); sessaoDe(w) != nil {
			t.Fatal("entrou com 123")
		}
	}
	bilhete := acha(t, reBilhete, entra(l.h, "thyago", senhaAdmin, "203.0.113.9"))
	if w := l.codigo(bilhete, l.agora(segredo, 0), "203.0.113.9"); sessaoDe(w) != nil || !strings.Contains(w.Body.String(), "Aguarde 15 minutos") {
		t.Errorf("não travou: %d", w.Code)
	}
	if ev, _ := l.st.AuditEvents(ctx, store.AuditFilter{Action: "login.codigo_bloqueado"}); len(ev) != 1 || ev[0].Remote != "203.0.113.9" {
		t.Errorf("trilha: %+v", ev)
	}
	// Quem é da conta, noutro endereço, ainda entra: a trava de um não derruba o outro.
	if w := l.codigo(bilhete, l.agora(segredo, 0), "198.51.100.1"); sessaoDe(w) == nil {
		t.Errorf("travou a pessoa certa junto: %s", w.Body)
	}
	// Espalhado por muitos endereços, a conta trava inteira.
	for i := range 16 {
		l.codigo(bilhete, "000", "203.0.113."+string(rune('1'+i%9))+string(rune('0'+i%7)))
	}
	if w := l.codigo(bilhete, l.agora(segredo, 1), "198.51.100.200"); sessaoDe(w) != nil {
		t.Error("vinte códigos errados de vários endereços e a conta continua aberta")
	}
}

// O bilhete é do servidor: mexido, vencido, de outro servidor ou da página da conta, não abre sessão.
func TestBilheteDoSegundoFator(t *testing.T) {
	l := novoLoginFator(t, api.FactorAll, true)
	w := entra(l.h, "thyago", senhaAdmin, "198.51.100.1")
	segredo, bilhete := segredoDe(t, w), acha(t, reBilhete, w)
	outro := novoLoginFator(t, api.FactorAll, true)
	outraLetra := "x"
	if bilhete[20] == 'x' { // 1 em 64: trocar x por x não mexe em nada
		outraLetra = "y"
	}
	for nome, b := range map[string]string{"vazio": "", "lixo": "%%%", "curto": "AAAA", "mexido": bilhete[:20] + outraLetra + bilhete[21:],
		"de outro servidor": acha(t, reBilhete, entra(outro.h, "thyago", senhaAdmin, "198.51.100.1"))} {
		if w := l.codigo(b, l.agora(segredo, 0), "198.51.100.1"); w.Code != http.StatusUnauthorized || sessaoDe(w) != nil {
			t.Errorf("bilhete %s: %d", nome, w.Code)
		}
	}
	// O bilhete do login não serve de cadastro na página da conta de outra pessoa.
	agora := time.Now().UTC()
	abreSessao(t, l.st, sessaoTeste, agora)
	if w := l.manda("/painel/autenticador/confirmar", "198.51.100.1", &http.Cookie{Name: "patchd_sessao", Value: sessaoTeste}, url.Values{"bilhete": {bilhete}, "codigo": {l.agora(segredo, 0)}}); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "QR+venceu") {
		t.Errorf("bilhete do login de outra conta: %d %s", w.Code, w.Header().Get("Location"))
	}
	if x, _ := l.st.PanelFactors(context.Background()); len(x) != 0 {
		t.Errorf("cadastrou: %+v", x)
	}
}

// Opcional: o login segue como era. Sem a chave mestra, exigir não tranca ninguém do lado de fora.
func TestSegundoFatorOpcionalESemChave(t *testing.T) {
	if w := entra(novoLoginFator(t, api.FactorOptional, true).h, "thyago", senhaAdmin, "198.51.100.1"); sessaoDe(w) == nil {
		t.Errorf("opcional: %d", w.Code)
	}
	l := novoLoginFator(t, api.FactorAll, false)
	if w := entra(l.h, "thyago", senhaAdmin, "198.51.100.1"); sessaoDe(w) == nil || !strings.Contains(l.log.String(), "seguiu só com a senha") {
		t.Errorf("sem a chave: %d", w.Code)
	}
	// Já quem tem o segundo fator não entra só com a senha porque a chave sumiu: usa a reserva.
	h := api.ReserveHash("ABCDE-FGHJK-LMNPQ")
	_ = l.st.SavePanelFactor(context.Background(), store.PanelFactor{Source: panel.SourceLocal, Username: "thyago", Secret: []byte("x"), Codes: []string{h}, EnabledAt: time.Now()})
	w := entra(l.h, "thyago", senhaAdmin, "198.51.100.1")
	b := acha(t, reBilhete, w)
	if w := l.codigo(b, "123456", "198.51.100.1"); sessaoDe(w) != nil || !strings.Contains(w.Body.String(), "chave mestra mudou") {
		t.Errorf("código sem a chave: %d", w.Code)
	}
	if w := l.codigo(b, "ABCDE-FGHJK-LMNPQ", "198.51.100.1"); sessaoDe(w) == nil {
		t.Errorf("reserva sem a chave: %d", w.Code)
	}
}

// A página da conta: cadastrar, trocar e desligar pedem o código; quem é exigido não desliga; o admin
// tira o de outro, nunca o próprio.
func TestMeuSegundoFator(t *testing.T) {
	ctx := context.Background()
	l := novoLoginFator(t, api.FactorOptional, true)
	agora := time.Now().UTC()
	abreSessao(t, l.st, sessaoTeste, agora)
	ana := &http.Cookie{Name: "patchd_sessao", Value: sessaoTeste}
	s, _, _ := l.st.PanelSession(ctx, identity.Hash(sessaoTeste))
	w := l.manda("/painel/autenticador/novo", "198.51.100.1", ana, nil)
	segredo := segredoDe(t, w)
	w = l.manda("/painel/autenticador/confirmar", "198.51.100.1", ana, url.Values{"bilhete": {acha(t, reBilhete, w)}, "codigo": {l.agora(segredo, -1)}})
	reserva := reReserva.FindAllString(w.Body.String(), -1)
	if len(reserva) != 10 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	tem := func() bool { _, ok, _ := l.st.PanelFactor(ctx, s.Source, s.Username); return ok }
	for _, onde := range []string{"novo", "reserva", "remover"} { // uma sessão esquecida aberta não basta
		if w := l.manda("/painel/autenticador/"+onde, "198.51.100.1", ana, url.Values{"codigo": {"1"}}); w.Code != http.StatusSeeOther || !tem() {
			t.Errorf("%s sem o código: %d", onde, w.Code)
		}
	}
	w = l.manda("/painel/autenticador/reserva", "198.51.100.1", ana, url.Values{"codigo": {reserva[0]}})
	novos := reReserva.FindAllString(w.Body.String(), -1)
	if len(novos) != 10 || strings.Contains(w.Body.String(), reserva[1]) {
		t.Fatalf("códigos novos: %d", w.Code)
	}
	l.par[api.SecondFactorKey] = api.FactorAll
	if w := l.manda("/painel/autenticador/remover", "198.51.100.1", ana, url.Values{"codigo": {novos[0]}}); !tem() || !strings.Contains(w.Header().Get("Location"), "exigido") {
		t.Errorf("desligou o exigido: %s", w.Header().Get("Location"))
	}
	l.par[api.SecondFactorKey] = api.FactorOptional
	if w := l.manda("/painel/autenticador/remover", "198.51.100.1", ana, url.Values{"codigo": {novos[0]}}); tem() {
		t.Errorf("não desligou: %s", w.Header().Get("Location"))
	}
	// O admin zera o de outra conta; o próprio, não.
	admin := sessaoDe(entra(l.h, "thyago", senhaAdmin, "198.51.100.1"))
	for _, u := range []string{s.Username, "thyago"} {
		_ = l.st.SavePanelFactor(ctx, store.PanelFactor{Source: s.Source, Username: u, Secret: []byte("x"), EnabledAt: agora})
	}
	_ = l.st.SavePanelFactor(ctx, store.PanelFactor{Source: panel.SourceLocal, Username: "thyago", Secret: []byte("x"), EnabledAt: agora})
	_ = l.manda("/painel/autenticador/zerar", "198.51.100.1", admin, url.Values{"source": {s.Source}, "usuario": {s.Username}})
	_ = l.manda("/painel/autenticador/zerar", "198.51.100.1", admin, url.Values{"source": {panel.SourceLocal}, "usuario": {"thyago"}})
	if _, ok, _ := l.st.PanelFactor(ctx, panel.SourceLocal, "thyago"); tem() || !ok {
		t.Errorf("zerar: da outra conta ficou=%v, o próprio ficou=%v", tem(), ok)
	}
	if ev, _ := l.st.AuditEvents(ctx, store.AuditFilter{Action: "fator.zerar"}); len(ev) != 1 || ev[0].Target != s.Username {
		t.Errorf("trilha: %+v", ev)
	}
}

// Trocar o autenticador tira quem estava com outra sessão da conta; e um QR aberto antes não troca o
// autenticador cadastrado depois dele sem pedir o código.
func TestTrocarOSegundoFatorEncerraAsOutrasSessoes(t *testing.T) {
	ctx := context.Background()
	l := novoLoginFator(t, api.FactorOptional, true)
	roubada := sessaoDe(entra(l.h, "thyago", senhaAdmin, "198.51.100.66"))
	dona := sessaoDe(entra(l.h, "thyago", senhaAdmin, "198.51.100.1"))
	velho := l.manda("/painel/autenticador/novo", "198.51.100.66", roubada, nil) // o QR de quem roubou
	w := l.manda("/painel/autenticador/novo", "198.51.100.1", dona, nil)
	segredo := segredoDe(t, w)
	w = l.manda("/painel/autenticador/confirmar", "198.51.100.1", dona, url.Values{"bilhete": {acha(t, reBilhete, w)}, "codigo": {l.agora(segredo, 0)}})
	if !strings.Contains(w.Body.String(), "outras sessões abertas desta conta (1) foram encerradas") {
		t.Errorf("a tela não diz: %d", w.Code)
	}
	if _, ok, _ := l.st.PanelSession(ctx, identity.Hash(roubada.Value)); ok {
		t.Error("a sessão roubada continua")
	}
	if _, ok, _ := l.st.PanelSession(ctx, identity.Hash(dona.Value)); !ok {
		t.Error("a sessão de quem trocou caiu")
	}
	f, _, _ := l.st.PanelFactor(ctx, panel.SourceLocal, "thyago")
	l.now = l.now.Add(time.Minute)
	w = l.manda("/painel/autenticador/confirmar", "198.51.100.1", dona, url.Values{"bilhete": {acha(t, reBilhete, velho)}, "codigo": {l.agora(segredoDe(t, velho), 0)}})
	if g, _, _ := l.st.PanelFactor(ctx, panel.SourceLocal, "thyago"); !g.EnabledAt.Equal(f.EnabledAt) || !strings.Contains(w.Header().Get("Location"), "mudou+depois") {
		t.Errorf("o QR antigo trocou o autenticador: %d %s", w.Code, w.Header().Get("Location"))
	}
}
