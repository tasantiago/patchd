package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// A simulação mostra os passos e os arquivos sem criar token, sem mudar a ficha e sem depender de autorização; e um instalador novo entra só pela tabela:
// cadastro, ficha, simulação, pen drive de um e de vários.
func TestSimulacaoDoPenDrive(t *testing.T) {
	falso := api.ComFalso(t)
	ctx := context.Background()
	h, st, log := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-linux-amd64": "ELF wait-enroll"})), "v0.90.0"))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", url.Values{"nome": {"Sistema falso 1"}, "sistema": {"linux"}, "instalador": {falso}, "produto": {"sistema-falso"}, "arquitetura": {"amd64"}, "em-uso": {"sim"}, "conta": {"suporte"}}); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	n.tem("ficha", n.ver(sessaoN1, p), p+"/simular")
	ficha := func() provision.Order {
		l, err := st.ProvisionOrders(ctx, store.ProvisionFilter{})
		if err != nil || len(l) == 0 {
			t.Fatal(err, l)
		}
		return l[0]
	}
	antes := ficha()

	b := n.ver(sessaoN1, p+"/simular")
	n.tem("simulação", b, "Nada é gerado nem apagado", "ABC1200", "A pessoa escolhe o disco", "resposta.ini", "nome=PC-041200", "SENHA-SORTEADA", "patchd_enr_SIMULACAO", "a formatação não está autorizada")
	if strings.Contains(b, "APAGA o disco") {
		t.Error("diz que apaga sozinho")
	}
	n.tem("simulação de apagar", n.ver(sessaoN1, p+"/simular?disco=apagar"), "APAGA o disco interno inteiro", "apaga=true", "pararia antes de tocar no disco")
	if d := ficha(); !reflect.DeepEqual(antes, d) {
		t.Errorf("a simulação mudou a ficha:\n%+v\n%+v", antes, d)
	}
	if l, _ := st.EnrollmentTokens(ctx); len(l) != 0 {
		t.Errorf("a simulação criou um token: %+v", l)
	}
	if r := pagina(h, "GET", p+"/simular", "", nil); r.Code == http.StatusOK {
		t.Error("a simulação abre sem sessão")
	}

	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	n.tem("autorizada", n.ver(sessaoN1, p+"/simular?disco=apagar"), "o servidor deixaria")
	if d := ficha(); d.WipeAt != nil || d.Stage != "" {
		t.Errorf("a simulação gastou a permissão: %+v", d)
	}
	r := pagina(h, "POST", p+"/pendrive", sessaoAdmin, url.Values{"disco": {"escolher"}})
	if f := dentroDoZip(t, r.Body.Bytes()); r.Code != http.StatusOK || !strings.Contains(f["resposta.ini"], "nome=PC-041200") || f["patchd/agente.deb"] == "" || strings.Contains(f["patchd/token"], "SIMULACAO") {
		t.Errorf("o pen drive do instalador novo: %d %v", r.Code, f)
	}
	q := n.fichaPronta(url.Values{"maquina": {"PC-041201"}, "tombo": {"41201"}, "serie": {"ABC1201"}, "nome": {"PC-041201"}})
	n.autoriza(sessaoAdmin, q, url.Values{"confirma": {"41201"}, "prazo": {"3"}, "ciente": {"sim"}})
	r = comArquivos(t, h, sessaoAdmin, "/painel/provisionamento/pendrive", url.Values{"imagem": {"1"}, "ficha": {"1", "2"}, "disco": {"escolher"}}, nil)
	if r.Code != http.StatusOK || r.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("vários: %d %s", r.Code, r.Body.String())
	}
	f := dentroDoZip(t, r.Body.Bytes())
	for i, nome := range []string{"PC-041200", "PC-041201"} {
		if !strings.Contains(f[fmt.Sprintf("patchd/fichas/%d/resposta.ini", i+1)], nome) {
			t.Errorf("falta a ficha de %s", nome)
		}
	}
	if strings.Contains(log.String(), "patchd_enr_") {
		t.Error("um token foi para o log")
	}
}

// A imagem que o patchd não monta diz por que não há o que simular; o Windows não diz que pergunta ao servidor, porque não pergunta.
func TestSimulacaoDoWindowsEDeOutraFerramenta(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"))
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("dominio", "exemplo.local")
	n.manda(sessaoAdmin, "/painel/imagens", img)
	p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	// Sem versão publicada do agente, ainda dá para ler o que o pen drive vai responder.
	b := n.ver(sessaoAdmin, p+"/simular")
	n.tem("Windows", b, "autounattend.xml", "Não pergunta ao servidor", "ainda não pode ser gerado", "exemplo.local", "Pede a primeira conta", "&lt;ComputerName&gt;PC-041200")
	if strings.Contains(b, "\x00") {
		t.Error("o VBScript aparece em UTF-16")
	}
	outra := url.Values{"nome": {"Clonezilla da casa"}, "sistema": {"linux"}, "instalador": {"outro"}, "arquitetura": {"amd64"}, "em-uso": {"sim"}}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", outra); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	c, loc, b := n.manda(sessaoAdmin, "/painel/provisionamento", url.Values{"imagem": {"2"}, "maquina": {"PC-041201"}, "tombo": {"41201"}, "serie": {"ABC1201"}, "nome": {"PC-041201"}})
	if c != http.StatusSeeOther {
		t.Fatalf("ficha: %d %s", c, b)
	}
	p, _, _ = strings.Cut(loc, "?")
	n.tem("outra ferramenta", n.ver(sessaoAdmin, p+"/simular"), "Quem instala esta imagem é outra ferramenta")
}

// O espelho da casa: vai do cadastro ao pen drive, conta como mudança da imagem, e no RHEL só vale por https.
func TestEspelhoDosPacotes(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"))
	n := navegador{t, h}
	img := url.Values{"nome": {"Rocky 9 da casa"}, "sistema": {"linux"}, "instalador": {"kickstart"}, "produto": {"rocky"}, "versao": {"9.6"}, "arquitetura": {"amd64"}, "em-uso": {"sim"}, "espelho": {"http://espelho.exemplo.local/rocky"}}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusUnprocessableEntity || !strings.Contains(b, "tem de ser https://") || !strings.Contains(b, `value="http://espelho.exemplo.local/rocky"`) {
		t.Errorf("por http, no RHEL: %d", c)
	}
	img.Set("espelho", "https://espelho.exemplo.local/rocky/9")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	n.tem("simulação", n.ver(sessaoAdmin, p+"/simular"), "url --url=https://espelho.exemplo.local/rocky/9 --sslcacert", "patchd/espelho.sh", "Confere o espelho dos pacotes")
	img.Set("id", "1")
	img.Set("espelho", "")
	n.manda(sessaoAdmin, "/painel/imagens", img)
	n.tem("as revisões", n.ver(sessaoAdmin, "/painel/imagens/1"), "espelho dos pacotes: https://espelho.exemplo.local/rocky/9 → nada")
	// No Windows o campo nem aparece: o que vier nele é ignorado.
	w := imagemWindows()
	w.Set("nome", "Windows com espelho")
	w.Set("espelho", "https://espelho.exemplo.local/x")
	n.manda(sessaoAdmin, "/painel/imagens", w)
	l, _ := st.ProvisionImages(context.Background())
	for _, i := range l {
		if i.Kind == provision.KindWindows && i.Answer.Mirror != "" {
			t.Errorf("o Windows ficou com o espelho %q", i.Answer.Mirror)
		}
	}
}
