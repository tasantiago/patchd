package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// parqueDeProvisionamento: três computadores no costume PC-0NNNNN, um bem do patrimônio ainda sem computador e um computador sem tombo.
func parqueDeProvisionamento(t *testing.T, st *store.Memory) {
	t.Helper()
	ctx := context.Background()
	for nome, serie := range map[string]string{"PC-041200": "ABC1200", "PC-041201": "ABC1201", "PC-041202": "Default string", "RECEPCAO": "7654321"} {
		inv := protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + nome, OS: protocol.OSInfo{Family: "windows", Name: "Windows 10 Pro", Hostname: nome},
			Hardware: &protocol.Hardware{Manufacturer: "Fabricante", Model: "Modelo 1", SerialNumber: serie}}
		if _, err := st.SaveInventory(ctx, nome, inv); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{
		{Tombo: "41200", Building: "PREDIO SEDE", Room: "SALA 712", Unit: "PROTOCOLO"}, {Tombo: "41201", Building: "PREDIO SEDE", Unit: "PROTOCOLO"},
		{Tombo: "41202", Building: "FORUM GERAL", Unit: "BIBLIOTECA"}, {Tombo: "50300", Building: "FORUM GERAL", Unit: "PROTOCOLO", Description: "MICROCOMPUTADOR"},
	}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
}

type navegador struct {
	t *testing.T
	h http.Handler
}

func (n navegador) ver(sessao, p string) string {
	n.t.Helper()
	r := pagina(n.h, "GET", p, sessao, nil)
	if r.Code != http.StatusOK {
		n.t.Fatalf("%s: %d (%s)", p, r.Code, r.Header().Get("Location"))
	}
	return r.Body.String()
}

func (n navegador) manda(sessao, p string, f url.Values) (code int, loc, corpo string) {
	n.t.Helper()
	r := pagina(n.h, "POST", p, sessao, f)
	loc, _ = url.QueryUnescape(r.Header().Get("Location"))
	return r.Code, loc, r.Body.String()
}

func (n navegador) tem(onde, s string, quer ...string) {
	n.t.Helper()
	for _, q := range quer {
		if !strings.Contains(s, q) {
			n.t.Errorf("%s: sem %q", onde, q)
		}
	}
}

func imagemWindows() url.Values {
	return url.Values{"nome": {"Windows 11 Pro 25H2"}, "sistema": {"windows"}, "instalador": {"windows"}, "versao": {"25H2"}, "edicao": {"Windows 11 Pro"}, "arquitetura": {"amd64"},
		"origem": {`\\servidor.exemplo.local\imagens\win11.iso`}, "em-uso": {"sim"}}
}

func TestProvisionamentoImagens(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	if b := n.ver(sessaoTeste, "/painel/provisionamento"); strings.Contains(b, "prov-q") {
		t.Error("a leitura vê o formulário de preparar")
	}
	n.tem("sem imagem", n.ver(sessaoN1, "/painel/provisionamento"), "Quem cadastra é o administrador do painel", "Nenhum computador em andamento")
	n.tem("sem imagem, admin", n.ver(sessaoAdmin, "/painel/provisionamento"), `href="/painel/imagens"`)
	for _, s := range []string{sessaoTeste, sessaoN1} {
		if c, _, _ := n.manda(s, "/painel/imagens", imagemWindows()); c != http.StatusForbidden {
			t.Errorf("imagem por quem não é admin: %d", c)
		}
		if b := n.ver(s, "/painel/imagens"); strings.Contains(b, "<form class=\"formulario\"") {
			t.Error("formulário da imagem para quem não é admin")
		}
	}
	errada := imagemWindows()
	errada.Set("instalador", "ubuntu")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", errada); c != http.StatusUnprocessableEntity || !strings.Contains(b, "não é do sistema escolhido") || !strings.Contains(b, `value="Windows 11 Pro 25H2"`) {
		t.Errorf("instalador de outro sistema: %d", c)
	}
	if c, loc, _ := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther || loc != "/painel/imagens?feito=gravada" {
		t.Fatalf("cadastrar: %d %s", c, loc)
	}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusUnprocessableEntity || !strings.Contains(b, "já existe uma imagem com esse nome") {
		t.Errorf("nome repetido: %d", c)
	}
	n.tem("lista", n.ver(sessaoTeste, "/painel/imagens"), "Windows 11 Pro 25H2", "versão 25H2, Windows 11 Pro", `\\servidor.exemplo.local\imagens\win11.iso`)
	n.tem("alterar", n.ver(sessaoAdmin, "/painel/imagens/1"), `name="id" value="1"`, "Alterar")
	for _, x := range []string{"/painel/imagens/9", "/painel/imagens/x"} {
		if r := pagina(h, "GET", x, sessaoAdmin, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", x, r.Code)
		}
	}
	muda := imagemWindows()
	muda.Set("id", "1")
	muda.Del("em-uso")
	if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens", muda); c != http.StatusSeeOther {
		t.Errorf("alterar: %d", c)
	}
	n.tem("fora de uso", n.ver(sessaoTeste, "/painel/imagens"), "fora de uso")
	muda.Set("id", "9")
	muda.Set("nome", "outra")
	if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens", muda); c != http.StatusNotFound {
		t.Errorf("alterar a que não existe: %d", c)
	}
	if l, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "provisionamento.imagem"}); len(l) != 2 || !strings.Contains(l[0].Detail, "fora de uso") {
		t.Errorf("auditoria: %+v", l)
	}
}

func TestProvisionamentoFicha(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	linux := url.Values{"nome": {"Ubuntu 26.04"}, "sistema": {"linux"}, "instalador": {"ubuntu"}, "em-uso": {"sim"}}
	for _, f := range []url.Values{imagemWindows(), linux} {
		if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", f); c != http.StatusSeeOther {
			t.Fatalf("imagem: %d %s", c, b)
		}
	}
	const nova = "/painel/provisionamento/nova"
	if r := pagina(h, "GET", nova, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura prepara: %d", r.Code)
	}
	n.tem("sem busca", n.ver(sessaoN1, nova), `id="prov-q"`)
	// Pelo tombo (com zeros), pela série, pelo nome.
	for _, q := range []string{"041200", "abc1200", "pc-041200"} {
		n.tem("busca "+q, n.ver(sessaoN1, nova+"?q="+q), `name="maquina" value="PC-041200"`, `name="tombo" inputmode="numeric" maxlength="20" value="41200"`, `value="ABC1200"`, `value="PROTOCOLO"`, `value="SALA 712"`, `required autocapitalize="characters" spellcheck="false" value="PC-041200"`)
	}
	n.tem("série genérica fica de fora", n.ver(sessaoN1, nova+"?q=41202"), `id="pv-serie" name="serie" maxlength="120" autocapitalize="characters" spellcheck="false" value=""`)
	n.tem("vários", n.ver(sessaoN1, nova+"?q=PC-04"), "Mais de um computador combina", "maquina=PC-041200", "maquina=PC-041201", "maquina=PC-041202")
	n.tem("só no patrimônio", n.ver(sessaoN1, nova+"?q=50300"), "Está no patrimônio (MICROCOMPUTADOR), e ainda não tem o agente", `value="PC-050300"`, `value="PROTOCOLO"`)
	n.tem("em lugar nenhum", n.ver(sessaoN1, nova+"?q=NOVO99"), "não está no parque nem no patrimônio", `value="NOVO99"`)
	if r := pagina(h, "GET", nova+"?maquina=nao-existe", sessaoN1, nil); r.Code != http.StatusNotFound {
		t.Errorf("máquina que não existe: %d", r.Code)
	}

	ficha := url.Values{"maquina": {"PC-041200"}, "tombo": {"041200"}, "serie": {"abc1200"}, "imagem": {"1"}, "nome": {"PC-041200"}, "setor": {"PROTOCOLO"}, "sala": {"SALA 712"}, "predio": {"PREDIO SEDE"},
		"pessoa": {"Rui Lima"}, "chamado": {"2026-123"}, "motivo": {"disco <trocado>"}}
	com := func(k, v string) url.Values {
		f := url.Values{}
		for a, b := range ficha {
			f[a] = b
		}
		f.Set(k, v)
		return f
	}
	if c, _, _ := n.manda(sessaoTeste, "/painel/provisionamento", ficha); c != http.StatusForbidden {
		t.Errorf("leitura abre: %d", c)
	}
	for _, x := range []struct{ k, v, quer string }{{"imagem", "", "escolha a imagem"}, {"nome", "PC_1", "só tem letras sem acento"}, {"nome", "COMPUTADOR-041200", "no máximo 15"}, {"serie", "Default string", "texto de fábrica"}} {
		c, _, b := n.manda(sessaoN1, "/painel/provisionamento", com(x.k, x.v))
		if c != http.StatusUnprocessableEntity || !strings.Contains(b, x.quer) || !strings.Contains(b, "disco &lt;trocado&gt;") {
			t.Errorf("%s=%q: %d, sem %q ou sem o que foi escrito", x.k, x.v, c, x.quer)
		}
	}
	if c, loc, b := n.manda(sessaoN1, "/painel/provisionamento", ficha); c != http.StatusSeeOther || loc != "/painel/provisionamento/1?feito=criada" {
		t.Fatalf("abrir: %d %s %s", c, loc, b)
	}
	n.tem("ficha", n.ver(sessaoTeste, "/painel/provisionamento/1?feito=criada"), "Ficha pronta", "falta autorizar", "<code>41200</code>", "<code>ABC1200</code>", "PROTOCOLO", "Rui Lima", "2026-123", "disco &lt;trocado&gt;",
		"Ficha criada", "ana.souza", `win11.iso`, `/painel/maquinas/PC-041200`)
	n.tem("antes de formatar", n.ver(sessaoN1, "/painel/provisionamento/1"), "/painel/maquinas/PC-041200/formatar")
	n.tem("lista", n.ver(sessaoTeste, "/painel/provisionamento"), "PC-041200", "PROTOCOLO", "falta autorizar")
	n.tem("a folha leva à ficha", n.ver(sessaoN1, "/painel/maquinas/PC-041200/formatar"), `href="/painel/provisionamento/1"`)
	n.tem("a folha abre a ficha", n.ver(sessaoN1, "/painel/maquinas/RECEPCAO/formatar"), `href="/painel/provisionamento/nova?maquina=RECEPCAO"`)
	// O computador que já tem ficha leva a ela, e não abre outra.
	if r := pagina(h, "GET", nova+"?q=41200", sessaoN1, nil); r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/painel/provisionamento/1?feito=ja" {
		t.Errorf("já tem ficha: %d %s", r.Code, r.Header().Get("Location"))
	}
	if c, _, b := n.manda(sessaoN1, "/painel/provisionamento", com("nome", "PC-X")); c != http.StatusUnprocessableEntity || !strings.Contains(b, "já está em outra ficha aberta") {
		t.Errorf("duas fichas: %d", c)
	}
	// O setor que já recebeu uma imagem a sugere.
	n.tem("sugestão do setor", n.ver(sessaoN1, nova+"?q=50300"), `<option value="1" selected>Windows 11 Pro 25H2`, "a última que este setor recebeu")

	// Alterar guarda o que mudou.
	n.tem("alterar", n.ver(sessaoN1, "/painel/provisionamento/1/alterar"), "Alterar a ficha", `action="/painel/provisionamento/1"`, `value="Rui Lima"`)
	if c, loc, _ := n.manda(sessaoN1, "/painel/provisionamento/1", com("sala", "SALA 800")); c != http.StatusSeeOther || !strings.HasSuffix(loc, "feito=alterada") {
		t.Errorf("alterar: %d %s", c, loc)
	}
	n.tem("mudou", n.ver(sessaoTeste, "/painel/provisionamento/1"), "sala: SALA 712 → SALA 800")
	if c, _, _ := n.manda(sessaoN1, "/painel/provisionamento/1", com("sala", "SALA 800")); c != http.StatusSeeOther {
		t.Errorf("salvar sem mudar: %d", c)
	}
	if ev, _ := st.ProvisionEvents(ctx, 1); len(ev) != 2 {
		t.Errorf("salvar sem mudar entrou na história: %+v", ev)
	}
	// O registro que não existe no parque não entra.
	if c, _, _ := n.manda(sessaoN1, "/painel/provisionamento", url.Values{"maquina": {"inventada"}, "tombo": {"50300"}, "imagem": {"2"}, "nome": {"PC-050300"}}); c != http.StatusSeeOther {
		t.Errorf("ficha 2: %d", c)
	}
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{ID: 2}); len(l) != 1 || l[0].MachineID != "" {
		t.Errorf("registro inventado: %+v", l)
	}
	// Cancelar pede o porquê, libera o computador e fecha a ficha para alterações.
	if _, loc, _ := n.manda(sessaoN1, "/painel/provisionamento/1/cancelar", url.Values{"nota": {" "}}); !strings.Contains(loc, "erro=") {
		t.Errorf("cancelar sem motivo: %s", loc)
	}
	if c, _, _ := n.manda(sessaoTeste, "/painel/provisionamento/1/cancelar", url.Values{"nota": {"desisti"}}); c != http.StatusForbidden {
		t.Errorf("leitura cancela: %d", c)
	}
	if _, loc, _ := n.manda(sessaoN1, "/painel/provisionamento/1/cancelar", url.Values{"nota": {"não vai mais"}}); !strings.HasSuffix(loc, "feito=cancelada") {
		t.Errorf("cancelar: %s", loc)
	}
	n.tem("cancelada", n.ver(sessaoN1, "/painel/provisionamento/1?feito=cancelada"), "não vai mais", "cancelada")
	if r := pagina(h, "GET", "/painel/provisionamento/1/alterar", sessaoN1, nil); !strings.HasSuffix(r.Header().Get("Location"), "erro=fechada") {
		t.Errorf("alterar a cancelada: %d", r.Code)
	}
	if _, loc, _ := n.manda(sessaoN1, "/painel/provisionamento/1", com("sala", "OUTRA")); !strings.HasSuffix(loc, "erro=fechada") {
		t.Errorf("gravar na cancelada: %s", loc)
	}
	for _, x := range []string{"0", "9", "abc", "-1"} {
		if r := pagina(h, "GET", "/painel/provisionamento/"+x, sessaoTeste, nil); r.Code != http.StatusNotFound {
			t.Errorf("ficha %s: %d", x, r.Code)
		}
	}
	for _, a := range []string{"provisionamento.preparar", "provisionamento.alterar", "provisionamento.cancelar"} {
		if l, _ := st.AuditEvents(ctx, store.AuditFilter{Action: a}); len(l) == 0 {
			t.Errorf("sem %s na auditoria", a)
		}
	}
}
