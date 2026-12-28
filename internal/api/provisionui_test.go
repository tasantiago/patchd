package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/release"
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

// A ficha, do começo ao fim: um cartão só diz de quem é a vez, o caminho marca onde ela está, e cada perfil vê o que pode fazer.
func TestFichaDizDeQuemEAVez(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithAgentCA([]byte(caDeTeste)),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	n.manda(sessaoAdmin, "/painel/provisionamento/roteiro", url.Values{"antes": {"Combinar o horário"}, "depois": {"Entregar o mouse"}})
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "pessoa": {"Rui <Lima>"}})
	// confere: o ponto do caminho (feitos e atual), a frase da vez, e que ela aparece uma vez só.
	confere := func(onde, sessao, vez string, feitos int, atual string) string {
		t.Helper()
		b := n.ver(sessao, p)
		_, trilha, _ := strings.Cut(b, `<ol class="pv-trilha"`)
		trilha, _, _ = strings.Cut(trilha, "</ol>")
		_, agora, ok := strings.Cut(trilha, `<li class="agora"`)
		if atual != "" && (!ok || !strings.Contains(strings.SplitN(agora, "</li>", 2)[0], "<b>"+atual+"</b>")) || strings.Count(trilha, `<li class="feito"`) != feitos || atual == "" && ok {
			t.Errorf("%s: o caminho: %s", onde, trilha)
		}
		if strings.Count(b, `class="pv-vez"`) != 1 || !strings.Contains(b, `<p class="pv-vez">`+vez) {
			t.Errorf("%s: a vez não é %q", onde, vez)
		}
		return b
	}
	b := confere("falta autorizar, quem autoriza", sessaoAdmin, "É a sua vez", 1, "Autorização")
	n.tem("o começo", b, `name="confirma"`, "Rui &lt;Lima&gt;", "O que ele vai ser", `<summary>Depois que ele voltar`)
	if b := confere("falta autorizar, quem atende", sessaoN1, "É a vez de quem autoriza", 1, "Autorização"); strings.Contains(b, `name="confirma"`) || !strings.Contains(b, "Se algo mudou") {
		t.Error("quem atende vê o formulário da autorização, ou não vê como cancelar")
	}
	if b := confere("falta autorizar, leitura", sessaoTeste, "É a vez de quem autoriza", 1, "Autorização"); strings.Contains(b, "Se algo mudou") || strings.Contains(b, "/alterar") {
		t.Error("a leitura vê ações")
	}
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	b = confere("pode formatar", sessaoN1, "É a vez do técnico", 2, "Instalação")
	n.tem("o pen drive à vista", b, "Baixar os arquivos (.zip)", `<ol class="pv-passos">`)
	if strings.Contains(b, `<details class="pv-mais"><summary>Os passos`) {
		t.Error("os passos nasceram recolhidos")
	}
	if b := confere("pode formatar, leitura", sessaoTeste, "É a vez do técnico", 2, "Instalação"); strings.Contains(b, "Baixar os arquivos") {
		t.Error("a leitura baixa o pen drive")
	}
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateProvisionToken(ctx, 1, hash, "ficha 1", time.Now().Add(48*time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	sinal(h, tok, provision.StageStarted, "ABC1200")
	n.tem("instalando", confere("instalando", sessaoN1, "É só esperar", 2, "Instalação"), `<details class="pv-mais"><summary>Os passos`)
	nova := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000003", uuidA, "ABC1200", "PC-041200")
	n.inventario(nova, "Windows 11 Pro", "PC-041200", "ABC1200")
	b = confere("voltou", sessaoN1, "É a vez de quem entrega", 4, "Entrega")
	n.tem("voltou", b, "Conferir e entregar", "Entregar o mouse")
	if strings.Contains(b, `<summary>Depois que ele voltar`) || strings.Contains(b, `id="formatar"`) {
		t.Error("depois de voltar, os passos de depois continuam recolhidos, ou ainda manda formatar")
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/entregar", url.Values{"recebeu": {"Rui Lima"}, "ciente": {"sim"}}); !strings.HasSuffix(loc, "feito=entregue") {
		t.Fatal(loc)
	}
	b = confere("entregue", sessaoN1, "Entregue em ", 5, "")
	if n.tem("entregue", b, "Relatório de entrega", "O destino"); strings.Contains(b, "Se algo mudou") || strings.Contains(b, "O que ele vai ser") {
		t.Error("a entregue ainda oferece mudar")
	}
	// Cancelada: o caminho para onde parou, com quem e por quê.
	p = n.fichaPronta(url.Values{"tombo": {"41201"}, "serie": {"ABC1201"}, "nome": {"PC-041201"}})
	n.manda(sessaoN1, p+"/cancelar", url.Values{"nota": {"foi para outra sala"}})
	n.tem("cancelada", confere("cancelada", sessaoN1, "Cancelada em ", 1, ""), `<li class="parou"`, "<b>Cancelada</b>", "foi para outra sala")
}
