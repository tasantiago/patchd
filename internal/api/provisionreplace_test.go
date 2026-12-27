package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// A troca inteira: do computador antigo à entrega do novo, e o antigo que alguém continua usando.
func TestTrocaDeComputador(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC().Add(-48 * time.Hour) // a entrega é de anteontem, e os computadores falam agora
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }), api.WithCompliance(src))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	const nova = "/painel/provisionamento/nova"
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "41200", Building: "PREDIO SEDE", Room: "SALA 712", Unit: "PROTOCOLO"}, {Tombo: "50300", Building: "DEPOSITO", Unit: "ALMOXARIFADO"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	velho := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventarioCom(velho, "Windows 10 Pro", "PC-041200", "ABC1200", "Editor de textos", "Sistema da folha")
	est := estadoFora("fulano")
	est.Users = est.Users[:1]
	if err := st.SaveHostState(ctx, velho.id, est, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 1, MachineID: velho.id, ReceivedAt: agora, Data: protocol.Diagnosis{CollectedAt: agora, Printing: &protocol.DiagPrinting{Printers: []protocol.DiagPrinter{{Name: "Andar 7"}}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveStandardizationPolicy(ctx, store.StandardizationPolicy{Name: "Folha", Enabled: true, Apps: []string{"7zip"}, Machines: []string{velho.id}}); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther {
		t.Fatal(c)
	}
	// Começa pelo antigo; o novo ainda está na caixa.
	b := n.ver(sessaoN1, nova+"?substitui="+velho.id)
	n.tem("começa pelo antigo", b, "Trocar o PC-041200", "Fulano de Tal", "Qual computador vai no lugar dele?", `name="substitui" value="`+velho.id+`"`)
	b = n.ver(sessaoN1, nova+"?substitui="+velho.id+"&q=50300")
	n.tem("o novo, no lugar dele", b, "No lugar do PC-041200", `value="PROTOCOLO"`, `value="SALA 712"`, `value="PREDIO SEDE"`, `value="Fulano de Tal"`, `name="substitui" maxlength="400" autocapitalize="characters" spellcheck="false" value="PC-041200"`, `name="grupo" value="1" checked`)
	if strings.Contains(b, "ALMOXARIFADO\"") && strings.Contains(b, `id="pv-setor" name="setor" list="pv-setores" maxlength="200" value="ALMOXARIFADO"`) {
		t.Error("o novo iria para o almoxarifado")
	}
	n.tem("ele mesmo", n.ver(sessaoN1, nova+"?substitui="+velho.id+"&q=41200"), "Este é o próprio computador antigo")
	if r := pagina(h, "GET", nova+"?substitui=nao-existe", sessaoN1, nil); r.Code != http.StatusNotFound {
		t.Errorf("antigo que não existe: %d", r.Code)
	}
	f := func(mais ...string) url.Values {
		v := url.Values{"imagem": {"1"}, "tombo": {"50300"}, "serie": {"SN50300"}, "nome": {"PC-050300"}, "substitui": {"PC-041200"}, "grupo": {"1"}}
		for i := 0; i+1 < len(mais); i += 2 {
			v.Set(mais[i], mais[i+1])
		}
		return v
	}
	for _, x := range []struct{ antigo, quer string }{{"PC-9", "não está no parque"}, {"vm", "mais de um computador combina"}} {
		if c, _, b := n.manda(sessaoN1, "/painel/provisionamento", f("substitui", x.antigo)); c != http.StatusUnprocessableEntity || !strings.Contains(b, x.quer) || !strings.Contains(b, `value="`+x.antigo+`"`) {
			t.Errorf("%s: %d", x.antigo, c)
		}
	}
	c, loc, b := n.manda(sessaoN1, "/painel/provisionamento", f()) // o destino em branco vem do antigo
	if c != http.StatusSeeOther {
		t.Fatal(c, b)
	}
	p, _, _ := strings.Cut(loc, "?")
	l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{Replaces: velho.id})
	if len(l) != 1 || l[0].Unit != "PROTOCOLO" || l[0].Room != "SALA 712" || l[0].Person != "Fulano de Tal" || !strings.HasPrefix(l[0].Replaces, "PC-041200 · Windows 10 Pro") {
		t.Fatalf("a ficha: %+v", l)
	}
	n.tem("a ficha", n.ver(sessaoTeste, p), "No lugar do", "PC-041200 · Windows 10 Pro")
	if r := pagina(h, "GET", nova+"?substitui="+velho.id, sessaoN1, nil); r.Header().Get("Location") != p+"?feito=troca" {
		t.Errorf("a troca que já existe: %s", r.Header().Get("Location"))
	}
	if c, _, b := n.manda(sessaoN1, "/painel/provisionamento", f("tombo", "50301", "serie", "SN50301", "nome", "PC-050301")); c != http.StatusUnprocessableEntity || !strings.Contains(b, "já está sendo trocado") {
		t.Errorf("trocar duas vezes: %d", c)
	}
	// Alterar sem mexer na troca a mantém.
	if _, loc, _ := n.manda(sessaoN1, p, f("chamado", "CH-1", "substitui-registro", velho.id, "setor", "PROTOCOLO", "sala", "SALA 712", "predio", "PREDIO SEDE", "pessoa", "Fulano de Tal")); !strings.HasSuffix(loc, "feito=alterada") {
		t.Fatal(loc)
	}

	novo := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000002", uuidB, "SN50300", "PC-050300")
	n.inventarioCom(novo, "Windows 11 Pro", "PC-050300", "SN50300", "Editor de textos")
	b = n.ver(sessaoN1, p+"/entrega")
	n.tem("entrega", b, "O antigo tinha, e este não tem", "Sistema da folha", "Impressora Andar 7", "E o computador antigo (PC-041200", "No lugar do")
	if strings.Contains(b, "<li>Editor de textos</li>") {
		t.Error("o programa que o novo tem aparece como perdido")
	}
	if _, loc, b := n.manda(sessaoN1, p+"/entregar", url.Values{"recebeu": {"Fulano de Tal"}, "ciente": {"sim"}, "antigo": {"depois"}, "setor": {"PROTOCOLO"}}); !strings.HasSuffix(loc, "feito=entregue") {
		t.Fatal(loc, b)
	}
	n.tem("o relatório", n.ver(sessaoTeste, p+"/entrega"), "(falta recolher)", "Sistema da folha")
	if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.entregar"}); len(e) != 1 || !strings.Contains(e[0].Detail, "no lugar do PC-041200") || !strings.Contains(e[0].Detail, "falta recolher") {
		t.Errorf("auditoria: %+v", e)
	}
	src.fleet.Machines = []protocol.ComplianceStatus{{MachineID: velho.id, Hostname: "PC-041200", OS: "Windows 10 Pro", State: "em_dia"}}
	n.tem("linha do tempo do antigo", n.ver(sessaoAdmin, "/painel/maquinas/"+velho.id+"?aba=tempo"), "Trocado pelo PC-050300", "falta recolher")

	// Dois dias depois da entrega ele ainda fala: alguém o está usando.
	agora = time.Now().UTC()
	lista := func() string { return n.ver(sessaoN1, "/painel/provisionamento") }
	n.tem("ainda em uso", lista(), `id="trocados"`, "PC-041200", "PC-050300", "Fulano de Tal", "Preparar para outra pessoa")
	// Preparado para outra pessoa, sai da lista.
	if c, _, b := n.manda(sessaoN1, "/painel/provisionamento", url.Values{"imagem": {"1"}, "maquina": {velho.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}}); c != http.StatusSeeOther {
		t.Fatal(c, b)
	}
	if strings.Contains(lista(), `id="trocados"`) {
		t.Error("o que já foi recolhido continua na lista")
	}
}

// Na planilha, a coluna do antigo: o destino vem dele.
func TestTrocaEmLote(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther {
		t.Fatal(c)
	}
	f := url.Values{"imagem": {"1"}, "lista": {"Tombo;Série;Antigo;Setor\n50300;SN50300;41200;\n60001;SN60001;PC-041201;CONTADORIA\n60002;SN60002;41200;\n60003;SN60003;PC-9;\n41202;;41202;\n"}}
	_, _, b := n.manda(sessaoAdmin, "/painel/provisionamento/lote", f)
	n.tem("conferência", b, "2 prontas · 3 com problema", "no lugar do PC-041200", "o antigo já é trocado na linha 2", "“PC-9”, não está no parque", "o antigo e o novo são o mesmo")
	f.Set("acao", "criar")
	n.manda(sessaoAdmin, "/painel/provisionamento/lote", f)
	l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{Open: true})
	if len(l) != 2 || l[1].Unit != "PROTOCOLO" || l[1].Room != "SALA 712" || l[1].ReplacesID != "PC-041200" || l[0].Unit != "CONTADORIA" || l[0].ReplacesID != "PC-041201" {
		t.Errorf("fichas: %+v", l)
	}
	_, _, b = n.manda(sessaoAdmin, "/painel/provisionamento/lote", url.Values{"imagem": {"1"}, "lista": {"Tombo;Série;Antigo\n70001;SN70001;41200"}})
	n.tem("em ficha", b, "o antigo já é trocado na ficha 1")
}

func TestDestinoDoAntigo(t *testing.T) {
	for k, quer := range map[string]string{provision.OldTaken: "recolhido", provision.OldStays: "continua em uso", provision.OldLater: "falta recolher", "": "não informado"} {
		if g := provision.OldLabel(k); g != quer {
			t.Errorf("%q: %q", k, g)
		}
	}
}
