package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// O roteiro da casa: escrito pelo administrador, marcado na ficha, cobrado na autorização e na entrega, e guardado no relatório com o termo.
func TestRoteiroDaCasa(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	const pagRoteiro = "/painel/provisionamento/roteiro"
	n.tem("vazio", n.ver(sessaoN1, pagRoteiro), "Ninguém escreveu o roteiro ainda")
	f := url.Values{"antes": {"- Combinar o horário\r\n\r\nCombinar o horário\nLinux: guardar o /home"}, "depois": {"Windows: pôr no domínio\nlinux: ingressar no realm\n• Abrir o e-mail <com a pessoa>"},
		"termo": {"Eu, {pessoa}, recebi o {computador}, tombo {tombo}, em {data}. Sala {sala}. {nada} <b>"}}
	if c, _, _ := n.manda(sessaoN1, pagRoteiro, f); c != http.StatusForbidden {
		t.Errorf("o atendimento escreveu o roteiro: %d", c)
	}
	for campo, x := range map[string]string{"antes": strings.Repeat("a", 201), "depois": "", "termo": strings.Repeat("a", 6001)} {
		g := url.Values{campo: {x}}
		if campo == "depois" {
			var l []string
			for i := range 31 {
				l = append(l, "passo "+string(rune('A'+i)))
			}
			g.Set(campo, strings.Join(l, "\n"))
		}
		if c, _, b := n.manda(sessaoAdmin, pagRoteiro, g); c != http.StatusUnprocessableEntity || !strings.Contains(b, "Nada foi gravado") {
			t.Errorf("%s: %d", campo, c)
		}
	}
	if c, loc, b := n.manda(sessaoAdmin, pagRoteiro, f); c != http.StatusSeeOther || !strings.HasSuffix(loc, "feito=gravado") {
		t.Fatal(c, b)
	}
	n.tem("gravado", n.ver(sessaoAdmin, pagRoteiro), "Combinar o horário\nLinux: guardar o /home</textarea>", "Alterado em")
	n.tem("a leitura", n.ver(sessaoTeste, pagRoteiro), "<li>Combinar o horário</li>", "Eu, {pessoa}")

	velha := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventario(velha, "Windows 10 Pro", "PC-041200", "ABC1200")
	p := n.fichaPronta(url.Values{"maquina": {velha.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "pessoa": {"Rui Lima"}})
	b := n.ver(sessaoN1, p)
	n.tem("a ficha", b, "Roteiro da casa", "Falta marcar na ficha: Combinar o horário.", `value="pôr no domínio"`, "Abrir o e-mail &lt;com a pessoa&gt;", "(faltam 2)")
	if strings.Contains(b, "realm") || strings.Contains(b, "/home") {
		t.Error("os passos do Linux aparecem na ficha do Windows")
	}
	if b := n.ver(sessaoTeste, p); !strings.Contains(b, "disabled") || strings.Contains(b, "Gravar o roteiro") {
		t.Error("a leitura pode marcar")
	}
	marca := func(sessao string, passos, estava []string) (int, string) {
		c, loc, _ := n.manda(sessao, p+"/roteiro", url.Values{"passo": passos, "estava": estava})
		return c, loc
	}
	if c, _ := marca(sessaoTeste, []string{"Combinar o horário"}, nil); c != http.StatusForbidden {
		t.Errorf("a leitura marcou: %d", c)
	}
	marca(sessaoN1, []string{"Combinar o horário", "pôr no domínio", "inventado"}, nil)
	b = n.ver(sessaoN1, p)
	n.tem("marcado", b, "ana.souza, ", `name="estava" value="pôr no domínio"`, "feito: Combinar o horário; pôr no domínio")
	if strings.Contains(b, "inventado") || strings.Contains(b, "Falta marcar na ficha") {
		t.Error("aceitou um passo que não existe, ou ainda cobra o que foi feito")
	}
	// A página velha de outra pessoa não desmarca o que ela não viu marcado; e quem fez primeiro continua sendo quem fez.
	marca(sessaoAdmin, []string{"Combinar o horário"}, nil)
	l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{ID: 1})
	if len(l[0].Steps) != 2 || l[0].Steps[0].By != "ana.souza" {
		t.Errorf("os passos: %+v", l[0].Steps)
	}
	marca(sessaoN1, []string{"Combinar o horário"}, []string{"Combinar o horário", "pôr no domínio"})
	n.tem("desmarcado", n.ver(sessaoN1, p), "desmarcado: pôr no domínio")

	nova := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000003", uuidA, "ABC1200", "PC-041200")
	n.inventario(nova, "Windows 11 Pro", "PC-041200", "ABC1200")
	b = n.ver(sessaoN1, p+"/entrega")
	if strings.Count(b, `<div class="card so-papel"><h2>Roteiro da casa`) != 1 {
		t.Error("a lista do papel aparece na tela, ao lado da de marcar")
	}
	n.tem("a entrega", b, "falta: pôr no domínio; Abrir o e-mail", "Eu, Rui Lima, recebi o PC-041200, tombo 41200, em ", "Sala ________________. {nada} &lt;b&gt;", `name="volta" value="entrega"`)
	c, loc, _ := n.manda(sessaoN1, p+"/roteiro", url.Values{"passo": {"Combinar o horário", "pôr no domínio", "Abrir o e-mail <com a pessoa>"}, "estava": {"Combinar o horário"}, "volta": {"entrega"}})
	if c != http.StatusSeeOther || loc != p+"/entrega?feito=passos#roteiro" {
		t.Errorf("marcar na entrega: %d %s", c, loc)
	}
	n.tem("tudo feito", n.ver(sessaoN1, p+"/entrega"), "2 passos feitos")
	if _, loc, b := n.manda(sessaoN1, p+"/entregar", url.Values{"recebeu": {"Bia Reis"}, "ciente": {"sim"}, "sala": {"SALA 9"}}); !strings.HasSuffix(loc, "feito=entregue") {
		t.Fatal(loc, b)
	}
	// O roteiro e o termo mudam depois; o entregue guarda os dele.
	n.manda(sessaoAdmin, pagRoteiro, url.Values{"termo": {"outro texto"}})
	b = n.ver(sessaoTeste, p+"/entrega")
	n.tem("entregue", b, "Eu, Bia Reis, recebi o PC-041200", "Sala Sala 9.", "pôr no domínio", "ana.souza, ")
	if strings.Contains(b, "outro texto") || strings.Contains(b, "Gravar o roteiro") {
		t.Error("o relatório entregue mudou com o roteiro")
	}
	if c, loc, _ := n.manda(sessaoN1, p+"/roteiro", url.Values{"passo": {"x"}}); c != http.StatusSeeOther || !strings.Contains(loc, "encerrada") {
		t.Errorf("marcar depois de entregue: %d %s", c, loc)
	}
	if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.passos"}); len(e) != 3 {
		t.Errorf("auditoria dos passos: %d", len(e))
	}
	if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.roteiro"}); len(e) != 2 {
		t.Errorf("auditoria do roteiro: %d", len(e))
	}
}
