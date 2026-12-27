package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

var fichaMarcada = regexp.MustCompile(`name="ficha" value="([0-9]+:[0-9]+)"`)

func TestProvisionamentoEmLote(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	const lote, autorizar = "/painel/provisionamento/lote", "/painel/provisionamento/autorizar"
	n.tem("sem imagem", n.ver(sessaoN1, lote), "Primeiro, cadastre a imagem")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther {
		t.Fatal(c, b)
	}
	for _, x := range []string{lote, autorizar} {
		if r := pagina(h, "GET", x, sessaoTeste, nil); r.Code != http.StatusForbidden {
			t.Errorf("leitura em %s: %d", x, r.Code)
		}
	}
	if r := pagina(h, "GET", autorizar, sessaoN1, nil); r.Code != http.StatusForbidden {
		t.Errorf("atendimento sem o parâmetro: %d", r.Code)
	}
	if c, _, b := n.manda(sessaoN1, lote, url.Values{"lista": {"Setor;Sala\nA;1"}}); c != http.StatusUnprocessableEntity || !strings.Contains(b, "Tombo, Série ou Nome") {
		t.Errorf("lista sem computador: %d", c)
	}
	lista := "Tombo;Série;Nome;Setor;Imagem\n41200;;;;\n50300;SN50300;;BIBLIOTECA;\n60001;SN60001;;CONTADORIA;windows 11 pro 25h2\n60001;SN60002;;;\n;;NAO-EXISTE;;\n60003;SN60003;;;Imagem que não há\n60004;SN60004;NOME-COMPRIDO-DEMAIS;;\n"
	f := url.Values{"lista": {lista}, "chamado": {"CH-9"}, "motivo": {"troca"}}
	c, _, b := n.manda(sessaoN1, lote, f)
	if c != http.StatusOK {
		t.Fatalf("conferir: %d", c)
	}
	n.tem("conferência", b, "3 prontas · 4 com problema", "PC-050300", "PC-060001", "no patrimônio, ainda sem o agente", "computador novo", "a mais usada neste sistema", "o tombo já está na linha 4", "diga o tombo ou a série",
		"não há uma imagem em uso chamada", "no máximo 15 caracteres", "Abrir 3 fichas")
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{}); len(l) != 0 {
		t.Errorf("conferir abriu fichas: %+v", l)
	}
	_, _, b = n.manda(sessaoN1, lote, url.Values{"lista": {"Tombo;Série\n41200;ABC1201\n41201;OUTRA9"}})
	n.tem("linha trocada", b, "o tombo é o do PC-041200, e a série é a do PC-041201", "no parque, a série dele é ABC1201", "1 pronta · 1 com problema")
	f.Set("acao", "criar")
	c, _, b = n.manda(sessaoN1, lote, f)
	if c != http.StatusOK || !strings.Contains(b, "3 fichas abertas. Estas linhas ficaram de fora") || strings.Contains(b, "PC-050300</code>") {
		t.Errorf("criar: %d", c)
	}
	l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{})
	if len(l) != 3 || l[2].MachineID != "PC-041200" || l[2].Previous == "" || l[1].Unit != "BIBLIOTECA" || l[0].Unit != "CONTADORIA" || l[0].Ticket != "CH-9" || l[0].Reason != "troca" || l[0].CreatedBy != "ana.souza" {
		t.Errorf("fichas: %+v", l)
	}
	if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.preparar"}); len(e) != 3 || !strings.Contains(e[0].Detail, "em lote") {
		t.Errorf("auditoria: %+v", e)
	}
	// De novo: tudo já está em ficha.
	f.Del("acao")
	_, _, b = n.manda(sessaoN1, lote, f)
	n.tem("repetida", b, "o tombo já está na ficha 1", "o tombo já está na ficha 3")
	if strings.Contains(b, `name="acao"`) {
		t.Error("oferece abrir fichas repetidas")
	}
	// Uma lista toda boa volta à página do provisionamento.
	if c, loc, _ := n.manda(sessaoN1, lote, url.Values{"lista": {"70001\n70002"}, "acao": {"criar"}, "setor": {"PROTOCOLO"}, "imagem": {"1"}}); c != http.StatusSeeOther || loc != "/painel/provisionamento?feitas=2" {
		t.Errorf("lista boa: %d %s", c, loc)
	}
	n.tem("a lista", n.ver(sessaoAdmin, "/painel/provisionamento?feitas=2"), "2 fichas abertas. Falta autorizar", autorizar, lote)
	if strings.Contains(n.ver(sessaoN1, "/painel/provisionamento"), autorizar) {
		t.Error("o atendimento vê o atalho de autorizar")
	}

	// As etiquetas da bancada: a de todas as abertas, e a de uma.
	b = n.ver(sessaoTeste, "/painel/provisionamento/etiquetas")
	n.tem("etiquetas", b, "5 etiqueta(s)", "PC-050300", "Tombo 50300", "abre a ficha do computador", "da ficha mais nova")
	b = n.ver(sessaoTeste, "/painel/provisionamento/etiquetas?ficha=2")
	if strings.Count(b, `<li class="etiqueta">`) != 1 || !strings.Contains(b, "PC-050300") {
		t.Error("a etiqueta de uma ficha só")
	}
	n.tem("a ficha", n.ver(sessaoTeste, "/painel/provisionamento/2"), "/painel/provisionamento/etiquetas?ficha=2")
	for _, x := range []string{"99", "x", "-1"} {
		if r := pagina(h, "GET", "/painel/provisionamento/etiquetas?ficha="+x, sessaoTeste, nil); r.Code != http.StatusNotFound {
			t.Errorf("etiqueta da ficha %s: %d", x, r.Code)
		}
	}

	// Autorizar: o computador do parque tem avisos, e se autoriza na página dele; os novos vão juntos.
	b = n.ver(sessaoAdmin, autorizar)
	n.tem("autorizar", b, "Um a um", "Antes de formatar", "Sem aviso nenhum")
	m := fichaMarcada.FindAllStringSubmatch(b, -1)
	if len(m) != 4 {
		t.Fatalf("prontas: %d", len(m))
	}
	marca := func(quais ...string) url.Values {
		return url.Values{"ficha": quais, "prazo": {"3"}, "quantos": {fmt.Sprint(len(quais))}}
	}
	for _, x := range []struct {
		f    url.Values
		quer string
	}{
		{url.Values{"prazo": {"3"}, "quantos": {"0"}}, "marque os computadores"},
		{url.Values{"ficha": {m[0][1], m[1][1]}, "prazo": {"3"}, "quantos": {"3"}}, "você marcou 2 computadores"},
	} {
		if c, _, b := n.manda(sessaoAdmin, autorizar, x.f); c != http.StatusUnprocessableEntity || !strings.Contains(b, x.quer) {
			t.Errorf("%v: %d", x.f, c)
		}
	}
	if c, _, _ := n.manda(sessaoN1, autorizar, marca(m[0][1])); c != http.StatusForbidden {
		t.Errorf("atendimento autoriza em lote: %d", c)
	}
	// A que tem aviso não passa por aqui, nem com o pedido montado à mão; a que mudou depois de aberta a página, também não.
	var doParque provision.Order
	for _, o := range l {
		if o.MachineID != "" {
			doParque = o
		}
	}
	_, _, b = n.manda(sessaoAdmin, autorizar, marca(m[0][1], m[1][1], fmt.Sprintf("%d:%d", doParque.ID, doParque.UpdatedAt.UnixMicro()), strings.Split(m[2][1], ":")[0]+":1", "999:1", "x"))
	n.tem("resultado", b, "2 formatações autorizadas.", "PC-041200: leia os avisos", "a ficha mudou enquanto você lia", "ficha 999: não existe")
	l, _ = st.ProvisionOrders(ctx, store.ProvisionFilter{})
	k := 0
	for _, o := range l {
		if o.State == provision.Authorized {
			k++
		}
	}
	if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.autorizar"}); k != 2 || len(e) != 2 || !strings.Contains(e[0].Detail, "em lote") {
		t.Errorf("autorizadas %d, auditoria %+v", k, e)
	}
}
