package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
)

// Quem atende vê como pedidos parecidos foram resolvidos, aproveita o texto num toque e sabe que
// computador pede ajuda demais. A leitura vê, sem o atalho.
func TestJaResolvidoAssimNoPedido(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.HelpKey: api.HelpOn}))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	ver := func(caminho, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", caminho, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", caminho, r.Code)
		}
		return r.Body.String()
	}
	resolve := func(id, texto string) {
		t.Helper()
		if r := pagina(h, "POST", "/painel/atendimento/"+id+"/acao", sessaoN1, url.Values{"acao": {"resolver"}, "texto": {texto}}); strings.Contains(r.Header().Get("Location"), "erro=") {
			t.Fatal(r.Header().Get("Location"))
		}
	}
	pedeAjuda(t, h, cred, contaAna, "impressora", "a fila está travada")
	if b := ver("/painel/atendimento/1", sessaoN1); strings.Contains(b, "Já resolvido assim") {
		t.Error("ainda não há o que contar")
	}
	resolve("1", "Esvaziei a fila <do balcão>")
	pedeAjuda(t, h, cred, contaAna, "internet", "sem rede")
	resolve("2", "Troquei o cabo de rede")
	if b := ver("/painel/atendimento", sessaoN1); strings.Contains(b, "Computadores que mais pedem") {
		t.Error("dois pedidos não chamam a atenção")
	}
	pedeAjuda(t, h, cred, contaAna, "impressora", "travou a fila de novo")
	b := ver("/painel/atendimento/3", sessaoN1)
	if !strings.Contains(b, "Já resolvido assim") || !strings.Contains(b, "Esvaziei a fila &lt;do balcão&gt;") || !strings.Contains(b, "neste computador") || strings.Contains(b, "Troquei o cabo") {
		t.Error("a solução do mesmo assunto, escapada")
	}
	if !strings.Contains(b, `href="/painel/atendimento/3?como=1#atender"`) {
		t.Error("o atalho")
	}
	if b := ver("/painel/atendimento/3?como=1", sessaoN1); !strings.Contains(b, ">Esvaziei a fila &lt;do balcão&gt;</textarea>") {
		t.Error("o texto vai para a caixa")
	}
	if b := ver("/painel/atendimento/3?como=2", sessaoN1); strings.Contains(b, "Troquei o cabo") {
		t.Error("só o que está na lista")
	}
	if b := ver("/painel/atendimento/3", sessaoTeste); !strings.Contains(b, "Já resolvido assim") || strings.Contains(b, "usar este texto") {
		t.Error("a leitura vê, sem o atalho")
	}
	if b := ver("/painel/atendimento/1", sessaoN1); strings.Contains(b, "Já resolvido assim") {
		t.Error("no encerrado não interessa")
	}
	if b := ver("/painel/atendimento", sessaoN1); !strings.Contains(b, "Computadores que mais pedem") || !strings.Contains(b, `/painel/maquinas/`+maqWin+`?aba=tempo`) {
		t.Error("três pedidos em 30 dias")
	}
}
