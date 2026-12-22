package api_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Do guia escrito no painel à pessoa que lê na Central, vota e abre um pedido parecido: quem atende
// vê o guia que combina e o indica; a solução de um pedido vira guia, sem o texto da pessoa.
func TestGuiasComoFazer(t *testing.T) {
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	const guias = "/painel/atendimento/guias"
	grava := func(id, titulo, texto, assunto string) string {
		loc, _ := url.QueryUnescape(pagina(h, "POST", guias+"/gravar", sessaoAdmin, url.Values{"id": {id}, "titulo": {titulo}, "texto": {texto}, "assunto": {assunto}}).Header().Get("Location"))
		return loc
	}
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoAdmin, nil)
		if r.Code != 200 {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	agente := func(caminho string, corpo, saida any) int {
		b, _ := json.Marshal(corpo)
		r := envia(h, "POST", caminho, cred, b)
		_ = json.Unmarshal(r.Body.Bytes(), saida)
		return r.Code
	}
	ana := protocol.SelfServiceUser{Account: contaAna}
	naLoja := func() int {
		var c protocol.SelfServiceCatalog
		agente(protocol.SelfServiceCatalogPath, ana, &c)
		return c.Guides
	}
	if naLoja() != 0 || !strings.Contains(ver(guias), "Nenhum guia ainda") {
		t.Error("sem guias, sem aba")
	}
	passos := "1. Abra <b>Impressoras</b>.\r\n2. Escolha a do andar."
	if loc := grava("", " Instalar  a impressora do corredor ", passos, "impressora"); loc != guias+"?feito=1" {
		t.Fatalf("gravar: %s", loc)
	}
	for _, ruim := range [][4]string{{"", "abc", passos, "impressora"}, {"", "Outro título", "curto", "impressora"}, {"", "Outro título", passos, "inventado"}, {"", "INSTALAR a impressora do corredor", passos, "impressora"}, {"77", "Não existe", passos, "impressora"}} {
		if loc := grava(ruim[0], ruim[1], ruim[2], ruim[3]); !strings.Contains(loc, "erro=") || !strings.Contains(loc, "titulo="+ruim[1]) {
			t.Errorf("%v: %s", ruim, loc)
		}
	}
	if pg := ver(guias + "?q=IMPRESSORA"); !strings.Contains(pg, "Abra &lt;b&gt;Impressoras&lt;/b&gt;.") || !strings.Contains(pg, "Instalar a impressora do corredor") {
		t.Error("a lista, escapada")
	}
	if pg := ver(guias + "?q=nada"); !strings.Contains(pg, "Nenhum guia com “nada”") {
		t.Error("busca sem resultado")
	}
	if pg := ver(guias + "?editar=1"); !strings.Contains(pg, "Editar o guia") || !strings.Contains(pg, `value="impressora" selected`) {
		t.Error("editar")
	}

	var l protocol.SelfServiceGuides
	if c := agente(protocol.SelfServiceGuidesPath, ana, &l); c != 200 || len(l.Guides) != 1 || l.Guides[0].Voted != "" || l.Guides[0].Text != "1. Abra <b>Impressoras</b>.\n2. Escolha a do andar." || naLoja() != 1 {
		t.Fatalf("%d %+v", c, l)
	}
	voto := func(id int64, sim bool) protocol.SelfServiceResponse {
		var r protocol.SelfServiceResponse
		agente(protocol.SelfServiceGuideVotePath, protocol.SelfServiceGuideVote{SelfServiceUser: ana, ID: id, Helped: sim}, &r)
		return r
	}
	if r := voto(1, false); r.Status != protocol.SelfServiceGuideVoted {
		t.Errorf("%+v", r)
	}
	if r := voto(99, true); r.Status != protocol.SelfServiceRefused {
		t.Errorf("guia que não existe: %+v", r)
	}
	if c := agente(protocol.SelfServiceGuideVotePath, protocol.SelfServiceGuideVote{SelfServiceUser: ana}, &struct{}{}); c != 400 {
		t.Errorf("sem guia: %d", c)
	}
	l = protocol.SelfServiceGuides{}
	if agente(protocol.SelfServiceGuidesPath, ana, &l); l.Guides[0].Voted != "nao" {
		t.Errorf("%+v", l)
	}
	if pg := ver(guias); !strings.Contains(pg, "não ajudou 1") || !strings.Contains(pg, "Em <b>0</b> de 1 avaliações") {
		t.Error("os votos no painel")
	}

	pedeAjuda(t, h, cred, contaAna, "impressora", "a impressora do corredor não imprime, ligue para 99999-0000")
	pg := ver("/painel/atendimento/1")
	if !strings.Contains(pg, "Guias que combinam") || strings.Contains(pg, "Fazer um guia com esta solução") {
		t.Error("o guia no pedido aberto")
	}
	if pg := ver("/painel/atendimento/1?guia=1"); !strings.Contains(pg, "em Como fazer, o guia “Instalar a impressora do corredor”") {
		t.Error("indicar o guia")
	}
	pagina(h, "POST", "/painel/atendimento/1/acao", sessaoAdmin, url.Values{"acao": {"resolver"}, "texto": {"Reinstalei a fila do corredor."}})
	if pg := ver("/painel/atendimento/1"); !strings.Contains(pg, guias+"?de=1#guia") {
		t.Error("a solução pode virar guia")
	}
	if pg := ver(guias + "?de=1"); !strings.Contains(pg, "Reinstalei a fila do corredor.</textarea>") || strings.Contains(pg, "99999-0000") {
		t.Error("vai a solução, nunca o texto da pessoa")
	}
	if pg := pagina(h, "GET", guias+"?de=1", sessaoTeste, nil).Body.String(); strings.Contains(pg, "Reinstalei") || strings.Contains(pg, "/gravar") {
		t.Error("a leitura vê os guias, e só")
	}
	pagina(h, "POST", guias+"/1/apagar", sessaoAdmin, nil)
	if naLoja() != 0 {
		t.Error("apagado")
	}
	if csv := ver("/painel/configuracao/auditoria.csv?acao=ajuda.guia"); !strings.Contains(csv, "incluído") || !strings.Contains(csv, "apagado") {
		t.Error("auditoria")
	}
}
