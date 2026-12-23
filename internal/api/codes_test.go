package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// falhaCom põe na máquina um job que falhou com este detalhe.
func falhaCom(t *testing.T, st *store.Memory, maquina, detalhe string) {
	t.Helper()
	id, err := st.NextJobID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateJob(t.Context(), store.NewJob{ID: id, MachineID: maquina, Type: jobs.TypeRescan, Signed: protocol.SignedJob{Payload: "{}", Signature: "s"}, CreatedBy: "t", NotAfter: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.FinishJob(t.Context(), id, jobs.StateFailed, detalhe, time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

// Qualquer perfil cola o código, ou a mensagem inteira, e lê o que é e o que fazer.
func TestOQueQuerDizerEsteErro(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	parqueDeGente(t, st)
	falhaCom(t, st, maqWin, "o instalador terminou com o código 1603")
	falhaCom(t, st, maqOutra, "exit status 1603")
	busca := func(q string) string {
		r := pagina(h, "GET", "/painel/erros?q="+url.QueryEscape(q), sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", q, r.Code)
		}
		return r.Body.String()
	}
	for q, quer := range map[string][]string{
		"0x0000011b ao imprimir": {"<code>0x0000011B</code>", "Ao imprimir ou adicionar impressora"},
		"Falha: erro 1603":       {"<code>1603</code>", "ERROR_INSTALL_FAILURE", "Apareceu em 2 computadores nos últimos 30 dias"},
		"ERR_CERT_DATE_INVALID":  {"O certificado do site venceu", "Correção rápida", "relógio", "O que dizer à pessoa"},
		"0x80249999":             {"É um erro do Windows Update. Não está no dicionário."},
		"<b>nada</b>":            {"Nenhum código em “&lt;b&gt;nada&lt;/b&gt;”", "O dicionário inteiro"},
		"":                       {"O dicionário inteiro", "Tela azul", `<a href="/painel/erros?q=HTTP%20503"><code>HTTP 503</code></a>`},
	} {
		b := busca(q)
		for _, s := range quer {
			if !strings.Contains(b, s) {
				t.Errorf("%q: falta %q", q, s)
			}
		}
	}
	if b := busca("HTTP 503"); !strings.Contains(b, "<code>HTTP 503</code>") || strings.Contains(b, "Apareceu em") {
		t.Error("o link do dicionário leva ao mesmo código")
	}
	if b := busca("0x80070005 " + strings.Repeat("ação ", 5000) + "0x80070020"); strings.Count(b, `class="erro-diz"`) != 1 {
		t.Error("a mensagem enorme é cortada")
	}
	// O resultado de uma tarefa leva à explicação; o painel não inventa link onde não há código.
	b := pagina(h, "GET", "/painel/jobs", sessaoTeste, nil).Body.String()
	if n := strings.Count(b, `<a class="que-erro" href="/painel/erros?q=1603">o que quer dizer?</a>`); n != 2 {
		t.Errorf("%d links nas execuções", n)
	}
}

func TestBuscaDoTopoExplicaOErro(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	parqueDeGente(t, st)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	for q, quer := range map[string]string{
		"0x80070005": "/painel/erros?q=0x80070005", "O Windows não pode se conectar à impressora. Falha na operação com o erro 0x0000011b.": "/painel/erros?q=O+Windows",
		"net::ERR_CONNECTION_RESET": "/painel/erros?q=net", "erro 1603": "/painel/erros?q=erro+1603", "1326": "/painel/erros?q=1326",
		"SALA-900001": "/painel/maquinas/" + maqWin, "900001": "/painel/maquinas/" + maqWin, "123456": "/painel/inventario?q=123456", "sala": "/painel/inventario?q=sala"} {
		if l := pagina(h, "GET", "/painel/buscar?q="+url.QueryEscape(q), sessaoN1, nil).Header().Get("Location"); !strings.HasPrefix(l, quer) {
			t.Errorf("%s: %s, quero %s", q, l, quer)
		}
	}
}

func TestErroNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	r := novoRobo(t)
	parqueDeGente(t, r.st)
	falhaCom(t, r.st, maqWin, "busca no WUA: Search: HRESULT 0x80244007")
	if s := tgTexto(r.diz(t, "/erro")); !strings.Contains(s, "/erro 0x0000011b") {
		t.Errorf("sem código:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/erro <nada>")); !strings.Contains(s, "Nenhum código em “<nada>”") {
		t.Errorf("nada:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/erro a impressora deu 0x0000011b")); !strings.Contains(s, "🔎 0x0000011B · Ao imprimir ou adicionar impressora") || !strings.Contains(s, "🔧 ") {
		t.Errorf("o significado:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/erro 0x80244007")); !strings.Contains(s, "📊 Nas tarefas de 1 computador(es) em 30 dias") {
		t.Errorf("no parque:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/erro 1603 5 32 53 67")); strings.Count(s, "🔎") != 3 {
		t.Errorf("uma mensagem curta:\n%s", s)
	}
}
