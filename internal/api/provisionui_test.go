package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
)

// A página inicial: quantos há em cada etapa, quem pede atenção primeiro, e um botão com o próximo passo de cada um, conforme quem olha.
func TestProvisionamentoInicio(t *testing.T) {
	fim := time.Now().UTC().Truncate(time.Second)
	agora := fim.Add(-80 * time.Hour)
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	const inicio = "/painel/provisionamento"
	n.tem("a leitura, sem nada", n.ver(sessaoTeste, inicio), "Nenhum computador em andamento")
	if b := n.ver(sessaoN1, inicio); !strings.Contains(b, "Para começar") || !strings.Contains(b, "Quem cadastra é o administrador") {
		t.Error("o primeiro uso, para quem atende")
	}
	for i, nome := range []string{"PC-1001", "PC-1002", "PC-1003", "PC-1004"} {
		p := n.fichaPronta(url.Values{"tombo": {nome[3:]}, "serie": {"S" + nome[3:]}, "nome": {nome}, "setor": {"PROTOCOLO"}, "sala": {"SALA 7"}, "pessoa": {"Rui <Lima>"}})
		if i > 1 { // 3 e 4: pode formatar
			n.autoriza(sessaoAdmin, p, url.Values{"confirma": {nome[3:]}, "prazo": {"3"}, "ciente": {"sim"}})
		}
	}
	linha := func(b, nome string) string {
		_, c, _ := strings.Cut(b, `<li class="pv-item`)
		for c != "" {
			l, resto, _ := strings.Cut(c, `<li class="pv-item`)
			if strings.Contains(l, ">"+nome+"</a>") {
				l, _, _ = strings.Cut(l, "</li>")
				return l
			}
			c = resto
		}
		return ""
	}
	b := n.ver(sessaoAdmin, inicio)
	n.tem("as etapas", b, `href="/painel/provisionamento?etapa=autorizar"`, "Autorizar vários", "Um pen drive para vários", "Em andamento", `aria-current="page">`)
	n.tem("falta autorizar", linha(b, "PC-1001"), "Conferir e autorizar", "/painel/provisionamento/1#autorizar", "1 de 5 etapas feitas", "Rui &lt;Lima&gt;", "PROTOCOLO", "Sala 7")
	n.tem("pode formatar", linha(b, "PC-1003"), "Baixar o pen drive", "#pendrive", "2 de 5 etapas feitas")
	// Quem atende não autoriza, e quem só lê não baixa: o botão deles abre a ficha.
	if l := linha(n.ver(sessaoN1, inicio), "PC-1001"); !strings.Contains(l, "Abrir a ficha") || strings.Contains(l, "#autorizar") {
		t.Errorf("quem atende: %s", l)
	}
	b = n.ver(sessaoTeste, inicio)
	if l := linha(b, "PC-1003"); !strings.Contains(l, "Abrir a ficha") || strings.Contains(b, "Um pen drive para vários") || strings.Contains(b, `id="pv-q"`) || strings.Contains(b, `/autorizar"`) {
		t.Errorf("a leitura: %s", l)
	}
	// O filtro da etapa, e um que não existe.
	b = n.ver(sessaoAdmin, inicio+"?etapa=formatar")
	if linha(b, "PC-1001") != "" || linha(b, "PC-1004") == "" || !strings.Contains(b, "Ver todos") || !strings.Contains(b, `<h2>Pode formatar <span class="muted">(2)`) {
		t.Error("o filtro")
	}
	n.tem("etapa vazia", n.ver(sessaoAdmin, inicio+"?etapa=entregar"), "Nenhum computador nesta etapa")
	if linha(n.ver(sessaoAdmin, inicio+"?etapa=<x>"), "PC-1001") == "" {
		t.Error("uma etapa inventada esconde os computadores")
	}
	// O pen drive no computador errado: vai para o topo, e o botão leva ao que houve.
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateProvisionToken(t.Context(), 4, hash, "f", agora.Add(time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	if c, _ := sinal(h, tok, provision.StageWrong, "OUTRA"); c != http.StatusOK {
		t.Fatal(c)
	}
	b = n.ver(sessaoAdmin, inicio)
	if i, j := strings.Index(b, ">PC-1004</a>"), strings.Index(b, ">PC-1001</a>"); i > j {
		t.Error("quem pede atenção não veio primeiro")
	}
	n.tem("o que pede atenção", linha(b, "PC-1004"), "pv-atencao", "Ver o que houve", `class="parou"`, "o pen drive foi ligado em outro computador")
	n.tem("a etapa avisa", b, "1 pede atenção")
	// Vencida, volta a faltar autorizar.
	agora = fim
	n.tem("vencida", linha(n.ver(sessaoAdmin, inicio), "PC-1003"), "a autorização venceu", "Conferir e autorizar", "1 de 5 etapas feitas")
}

// As abas do módulo: as mesmas em todas as páginas, com a certa marcada.
func TestAbasDoProvisionamento(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	n := navegador{t, h}
	for p, aba := range map[string]string{"": "Computadores", "/nova": "Computadores", "/lote": "Computadores", "/autorizar": "Computadores", "/pendrive": "Computadores", "/bancada": "Bancada", "/historico": "Histórico", "/roteiro": "Roteiro da casa"} {
		b := n.ver(sessaoAdmin, "/painel/provisionamento"+p)
		_, b, ok := strings.Cut(b, `<nav class="abas pv-abas"`)
		b, _, _ = strings.Cut(b, "</nav>")
		_, on, _ := strings.Cut(b, `aria-current="page">`)
		on, _, _ = strings.Cut(on, "</a>")
		if !ok || !strings.HasSuffix(on, aba) || strings.Count(b, "<a ") != 5 {
			t.Errorf("%s: %s", p, on)
		}
	}
	n.tem("imagens", n.ver(sessaoAdmin, "/painel/imagens"), `pv-abas`)
}
