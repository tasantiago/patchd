package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/uptime"
)

// O cadastro é do admin; todos veem; o que está errado não grava e volta escrito; a queda aparece na
// faixa das páginas, no aviso da Central (também o da versão anterior), na loja e no resumo do chamado.
func TestSistemasNoPainel(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(parametrosFixos{}))...)
	cred := credencialDe(t, st, maqWin)
	ver := func(sessao, p string) string { return pagina(h, "GET", p, sessao, nil).Body.String() }
	grava := func(sessao string, f url.Values) (int, string) {
		r := pagina(h, "POST", "/painel/sistemas/gravar", sessao, f)
		return r.Code, r.Body.String() + r.Header().Get("Location")
	}
	if b := ver(sessaoTeste, "/painel/sistemas"); !strings.Contains(b, "Nenhum sistema cadastrado ainda") || strings.Contains(b, "/gravar") {
		t.Error("a leitura vê a lista, sem o formulário")
	}
	bom := url.Values{"nome": {" Processo  <eletrônico> "}, "endereco": {"https://processo.exemplo.local/login"}, "enquanto": {"Use o plantão."}, "central": {"1"}}
	if c, _ := grava(sessaoTeste, bom); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	for quer, muda := range map[string][2]string{"o nome": {"nome", "x"}, "https://pje (a página) ou pje:443": {"endereco", "pje"}, "usuário nem senha": {"endereco", "https://a:b@processo.exemplo.local"},
		"do próprio servidor": {"endereco", "http://127.0.0.1:8080/"}, "o que fazer enquanto isso": {"enquanto", strings.Repeat("a", 161)}} {
		f := url.Values{}
		for k, v := range bom {
			f[k] = v
		}
		f.Set(muda[0], muda[1])
		if c, b := grava(sessaoAdmin, f); c != http.StatusUnprocessableEntity || !strings.Contains(b, quer) || !strings.Contains(b, "Nada foi gravado") {
			t.Errorf("%s: %d", quer, c)
		}
	}
	if c, b := grava(sessaoAdmin, bom); c != http.StatusSeeOther || !strings.Contains(b, "feito=gravado") {
		t.Fatalf("gravar: %d %s", c, b)
	}
	if c, b := grava(sessaoAdmin, bom); c != http.StatusUnprocessableEntity || !strings.Contains(b, "já há um sistema com esse nome") || !strings.Contains(b, `value="Processo &lt;eletrônico&gt;"`) {
		t.Errorf("repetido: %d", c)
	}
	l, _ := st.Systems(ctx)
	if len(l) != 1 || l[0].Name != "Processo <eletrônico>" || !l[0].Shown || l[0].Balloon || l[0].UpdatedBy != "thyago" {
		t.Fatalf("%+v", l)
	}
	if b := ver(sessaoTeste, "/painel/sistemas"); !strings.Contains(b, "conferindo") || !strings.Contains(b, `http-equiv="refresh" content="10"`) || strings.Contains(b, "Alterar") {
		t.Error("a primeira conferência a caminho")
	}
	if b := ver(sessaoAdmin, "/painel/sistemas?editar=1"); !strings.Contains(b, `name="id" value="1"`) || !strings.Contains(b, `value="Use o plantão."`) || strings.Contains(b, `http-equiv="refresh"`) || !strings.Contains(b, `action="/painel/sistemas/1/apagar"`) {
		t.Error("alterar: preenchido, e a página não recarrega por cima do que se digita")
	}
	if strings.Contains(ver(sessaoAdmin, "/painel/sistemas"), "/apagar") || strings.Contains(ver(sessaoTeste, "/painel/sistemas?editar=1"), "/apagar") {
		t.Error("apagar fica dentro de Alterar, e só para o admin")
	}
	agora := time.Now().UTC()
	muda := func(s uptime.State, c uptime.Change) {
		t.Helper()
		if err := st.SaveSystemChecks(ctx, []store.SystemCheck{{ID: 1, Address: "https://processo.exemplo.local/login", State: s, Change: c}}); err != nil {
			t.Fatal(err)
		}
	}
	muda(uptime.State{Status: uptime.Up, Since: agora.Add(-48 * time.Hour), CheckedAt: agora, Took: 340 * time.Millisecond, CertUntil: agora.Add(5 * 24 * time.Hour)}, uptime.None)
	if b := ver(sessaoTeste, "/painel/sistemas"); !strings.Contains(b, ">no ar<") || !strings.Contains(b, "340 ms") || !strings.Contains(b, `<span class="job falhou">vence em `) {
		t.Error("no ar, com o certificado por vencer")
	}
	if b := ver(sessaoTeste, "/painel/"); strings.Contains(b, "fora do ar") {
		t.Error("sem queda, sem faixa")
	}
	muda(uptime.State{Status: uptime.Down, Since: agora.Add(-30 * time.Minute), CheckedAt: agora, Reason: "respondeu com o erro 503"}, uptime.Fell)
	if c, _ := grava(sessaoAdmin, url.Values{"id": {"1"}, "nome": {"Processo"}, "endereco": {"https://processo.exemplo.local/login"}, "enquanto": {"Use o plantão."}, "central": {"1"}, "balao": {"1"}}); c != http.StatusSeeOther {
		t.Fatal("alterar")
	}
	for _, p := range []string{"/painel/", "/painel/maquinas/" + maqWin} {
		if b := ver(sessaoTeste, p); !strings.Contains(b, "<b>Processo está fora do ar</b>") || !strings.Contains(b, "respondeu com o erro 503") || !strings.Contains(b, `title="sistemas fora do ar agora">1<`) {
			t.Errorf("%s sem a faixa", p)
		}
	}
	if s := avisosDaMaquina(t, h, cred); !strings.HasPrefix(s, "Processo está fora do ar desde ") || !strings.HasSuffix(s, "A equipe de TI já sabe. Use o plantão.") {
		t.Errorf("balão: %s", s)
	}
	var cat protocol.SelfServiceCatalog
	body, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
	_ = json.Unmarshal(envia(h, "POST", protocol.SelfServiceCatalogPath, cred, body).Body.Bytes(), &cat)
	if len(cat.Systems) != 1 || cat.Systems[0].State != protocol.SystemDown || cat.Systems[0].Hint != "Use o plantão." || len(cat.Notices) != 1 {
		t.Errorf("loja: %+v %+v", cat.Systems, cat.Notices)
	}
	if b := ver(sessaoAdmin, "/painel/maquinas/"+maqWin+"/resumo"); !strings.Contains(b, "Sistemas fora do ar agora: Processo (desde ") {
		t.Error("o resumo para o chamado diz")
	}
	if b := ver(sessaoTeste, "/painel/sistemas"); !strings.Contains(b, "Quedas nos últimos 30 dias") || !strings.Contains(b, "há 30 min") {
		t.Error("histórico")
	}
	if r := pagina(h, "POST", "/painel/sistemas/1/apagar", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura apaga: %d", r.Code)
	}
	for _, p := range []string{"/painel/sistemas/x/apagar", "/painel/sistemas/0/apagar"} {
		if r := pagina(h, "POST", p, sessaoAdmin, url.Values{}); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, r.Code)
		}
	}
	if r := pagina(h, "POST", "/painel/sistemas/1/apagar", sessaoAdmin, url.Values{}); r.Code != http.StatusSeeOther {
		t.Errorf("apagar: %d", r.Code)
	}
	if avisosDaMaquina(t, h, cred) != "" || strings.Contains(ver(sessaoTeste, "/painel/"), "fora do ar") {
		t.Error("apagado, some de tudo")
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "sistema.cadastro"}); len(ev) != 3 {
		t.Errorf("trilha: %d", len(ev))
	}
}

// Marcar, remarcar e cancelar a manutenção: só o admin; o que está errado volta escrito, com o que foi digitado; a hora
// é a do fuso do painel.
func TestManutencaoNoPainel(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(parametrosFixos{"PATCHD_TIMEZONE": "America/Sao_Paulo"}))...)
	credencialDe(t, st, maqWin)
	agora := time.Now().UTC()
	id, err := st.SaveSystem(ctx, store.System{Name: "Processo", Address: "https://processo.exemplo.local/", Shown: true, UpdatedAt: agora, UpdatedBy: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	campo := func(d time.Duration) string { return agora.Add(d).In(loc).Format("2006-01-02T15:04") }
	manda := func(sessao, sistema string, f url.Values) (int, string) {
		r := pagina(h, "POST", "/painel/sistemas/"+sistema+"/manutencao", sessao, f)
		return r.Code, r.Body.String() + r.Header().Get("Location")
	}
	ver := func(sessao, p string) string { return pagina(h, "GET", p, sessao, nil).Body.String() }
	bom := url.Values{"inicio": {campo(2 * time.Hour)}, "fim": {campo(4 * time.Hour)}, "recado": {" Volta  com a <versão> nova. "}}
	for _, sessao := range []string{sessaoTeste, ""} {
		if c, _ := manda(sessao, "1", bom); c == http.StatusSeeOther && sessao != "" || c == http.StatusOK {
			t.Errorf("%q: %d", sessao, c)
		}
	}
	for _, sistema := range []string{"99", "x", "0"} {
		if c, _ := manda(sessaoAdmin, sistema, bom); c != http.StatusNotFound {
			t.Errorf("sistema %s: %d", sistema, c)
		}
	}
	for quer, f := range map[string]url.Values{
		"diga o dia e a hora":                    {"inicio": {"amanhã"}, "fim": {campo(time.Hour)}},
		"o fim tem de ser depois do começo":      {"inicio": {campo(2 * time.Hour)}, "fim": {campo(2 * time.Hour)}},
		"essa hora já passou":                    {"inicio": {campo(-3 * time.Hour)}, "fim": {campo(-time.Hour)}},
		"uma manutenção vai até 14 dias":         {"inicio": {campo(time.Hour)}, "fim": {campo(15 * 24 * time.Hour)}},
		"com até 180 dias de antecedência":       {"inicio": {campo(200 * 24 * time.Hour)}, "fim": {campo(201 * 24 * time.Hour)}},
		"o que dizer a quem usa: ":               {"inicio": {campo(time.Hour)}, "fim": {campo(2 * time.Hour)}, "recado": {strings.Repeat("a", 161)}},
		"diga o dia e a hora do começo e do fim": {"cancelar": {"0"}},
	} {
		c, b := manda(sessaoAdmin, "1", f)
		if c != http.StatusUnprocessableEntity || !strings.Contains(b, quer) || !strings.Contains(b, "Nada foi gravado") || !strings.Contains(b, `value="`+f.Get("fim")+`"`) || !strings.Contains(b, `value="Processo"`) {
			t.Errorf("%s: %d", quer, c)
		}
	}
	if l, _ := st.Systems(ctx); l[0].Maint != nil {
		t.Fatalf("nada foi gravado: %+v", l[0].Maint)
	}
	if b := ver(sessaoAdmin, "/painel/sistemas?editar=1"); !strings.Contains(b, "(fuso America/Sao_Paulo)") || !strings.Contains(b, "T20:00") || !strings.Contains(b, ">Marcar</button>") || strings.Contains(b, "Cancelar a manutenção") {
		t.Error("o formulário sugere hoje à noite")
	}
	if c, b := manda(sessaoAdmin, "1", bom); c != http.StatusSeeOther || !strings.HasSuffix(b, "feito=marcada") {
		t.Fatalf("marcar: %d %s", c, b)
	}
	l, _ := st.Systems(ctx)
	if m := l[0].Maint; m == nil || !m.From.Equal(agora.Add(2*time.Hour).Truncate(time.Minute)) || !m.Until.Equal(agora.Add(4*time.Hour).Truncate(time.Minute)) || m.Note != "Volta com a <versão> nova." || l[0].UpdatedBy != "thyago" {
		t.Fatalf("no fuso do painel: %+v", m)
	}
	if b := ver(sessaoTeste, "/painel/sistemas?feito=marcada"); !strings.Contains(b, "🔧 Manutenção ") || !strings.Contains(b, "Volta com a &lt;versão&gt; nova.") || !strings.Contains(b, "Manutenção marcada.") || strings.Contains(b, "/manutencao\"") {
		t.Error("a leitura vê a manutenção, sem o formulário")
	}
	if b := ver(sessaoAdmin, "/painel/sistemas?editar=1"); !strings.Contains(b, `value="`+campo(2*time.Hour)+`"`) || !strings.Contains(b, ">Remarcar</button>") || !strings.Contains(b, "Cancelar a manutenção") {
		t.Error("alterar: preenchido")
	}
	// Um erro no cadastro não esconde a manutenção marcada: o formulário dela volta como estava.
	r := pagina(h, "POST", "/painel/sistemas/gravar", sessaoAdmin, url.Values{"id": {"1"}, "nome": {"x"}, "endereco": {"https://processo.exemplo.local/"}})
	if b := r.Body.String(); r.Code != http.StatusUnprocessableEntity || !strings.Contains(b, `value="x"`) || !strings.Contains(b, `value="`+campo(2*time.Hour)+`"`) || !strings.Contains(b, ">Remarcar</button>") {
		t.Errorf("erro no cadastro: %d", r.Code)
	}
	// Dentro dela, a faixa das páginas é outra, e o menu não conta como queda.
	if c, _ := manda(sessaoAdmin, "1", url.Values{"inicio": {campo(-time.Hour)}, "fim": {campo(time.Hour)}}); c != http.StatusSeeOther {
		t.Fatal("em andamento")
	}
	if err := st.SaveSystemChecks(ctx, []store.SystemCheck{{ID: id, Address: "https://processo.exemplo.local/", State: uptime.State{Status: uptime.Down, Since: agora.Add(-30 * time.Minute), CheckedAt: agora, Reason: "respondeu com o erro 503"}, Change: uptime.Fell}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/painel/", "/painel/maquinas/" + maqWin} {
		if b := ver(sessaoTeste, p); !strings.Contains(b, "<b>Processo está em manutenção programada</b> até ") || !strings.Contains(b, `class="aviso atencao" role="status">🔧`) || strings.Contains(b, `title="sistemas fora do ar agora"`) {
			t.Errorf("%s sem a faixa", p)
		}
	}
	if b := ver(sessaoTeste, "/painel/sistemas"); !strings.Contains(b, `<span class="job adiado">em manutenção</span>`) || !strings.Contains(b, "<b>Manutenção programada.</b> respondeu com o erro 503") {
		t.Error("a página")
	}
	if b := ver(sessaoAdmin, "/painel/maquinas/"+maqWin+"/resumo"); !strings.Contains(b, "Sistemas fora do ar agora: Processo (em manutenção até ") {
		t.Error("o resumo para o chamado")
	}
	// Cancelada, a mesma queda passa a ser queda.
	if c, b := manda(sessaoAdmin, "1", url.Values{"cancelar": {"1"}}); c != http.StatusSeeOther || !strings.HasSuffix(b, "feito=cancelada") {
		t.Fatalf("cancelar: %d %s", c, b)
	}
	if b := ver(sessaoTeste, "/painel/"); !strings.Contains(b, "<b>Processo está fora do ar</b>") || !strings.Contains(b, `title="sistemas fora do ar agora">1<`) {
		t.Error("cancelada, é queda")
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "sistema.manutencao"})
	if len(ev) != 3 || ev[0].Detail != "cancelada" || ev[0].Target != "Processo" || !strings.Contains(ev[2].Detail, " a ") {
		t.Errorf("trilha: %+v", ev)
	}
}
