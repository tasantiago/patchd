package api_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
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

// produtoDe: um sistema que cada instalador instala.
var produtoDe = map[string]string{"ubuntu": "ubuntu", "debian": "debian", "kickstart": "fedora"}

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
	n.tem("sem imagem", n.ver(sessaoN1, "/painel/provisionamento"), "Quem cadastra é o administrador do painel", "Para começar", "Cadastre a imagem")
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
	errada.Set("sha256", "abc")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", errada); c != http.StatusUnprocessableEntity || !strings.Contains(b, "o SHA-256 tem 64") || !strings.Contains(b, "name=\"sha256\" maxlength=\"100\" spellcheck=\"false\" value=\"abc\"") || !strings.Contains(b, `value="Windows 11 Pro 25H2"`) {
		t.Errorf("SHA-256 errado: %d", c)
	}
	trocada := imagemWindows() // o Ubuntu com o instalador do Windows
	trocada.Set("produto", "ubuntu")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", trocada); c != http.StatusUnprocessableEntity || !strings.Contains(b, "Ubuntu Desktop com o instalador") || !strings.Contains(b, `value="ubuntu" selected`) {
		t.Errorf("combinação que não funciona: %d", c)
	}
	if c, loc, _ := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther || loc != "/painel/imagens?feito=gravada" {
		t.Fatalf("cadastrar: %d %s", c, loc)
	}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusUnprocessableEntity || !strings.Contains(b, "já existe uma imagem com esse nome") {
		t.Errorf("nome repetido: %d", c)
	}
	n.tem("lista", n.ver(sessaoTeste, "/painel/imagens"), "experimental", "nenhum computador entregue ainda com esta revisão", "Windows 11 Pro 25H2", "<dd>25H2, Windows 11 Pro</dd>", `\\servidor.exemplo.local\imagens\win11.iso`)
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
	n.tem("vários", n.ver(sessaoN1, nova+"?q=PC-04"), "Qual destes?", "maquina=PC-041200", "maquina=PC-041201", "maquina=PC-041202")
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
		"Ficha aberta", "ana.souza", `win11.iso`, `/painel/maquinas/PC-041200`)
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
	n.tem("sugestão do setor", n.ver(sessaoN1, nova+"?q=50300"), `value="1" required checked>`, "a última que este setor recebeu")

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

// fichaPronta: a imagem e uma ficha aberta para o computador; devolve o caminho dela.
func (n navegador) fichaPronta(f url.Values) string {
	n.t.Helper()
	if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther && c != http.StatusUnprocessableEntity {
		n.t.Fatalf("imagem: %d", c)
	}
	f.Set("imagem", "1")
	c, loc, b := n.manda(sessaoAdmin, "/painel/provisionamento", f)
	if c != http.StatusSeeOther {
		n.t.Fatalf("ficha: %d %s", c, b)
	}
	p, _, _ := strings.Cut(loc, "?")
	return p
}

var versaoDaFicha = regexp.MustCompile(`name="versao" value="(\d+)"`)

func (n navegador) autoriza(sessao, p string, f url.Values) (int, string) {
	n.t.Helper()
	m := versaoDaFicha.FindStringSubmatch(n.ver(sessaoAdmin, p))
	if m == nil {
		n.t.Fatal("a ficha não oferece autorizar")
	}
	f.Set("versao", m[1])
	c, loc, _ := n.manda(sessao, p+"/autorizar", f)
	return c, loc
}

func TestProvisionamentoAutorizar(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC()
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	b := n.ver(sessaoAdmin, p)
	n.tem("conferências", b, "Autorizar a formatação", "Ninguém leu o que só existe neste computador", "escreva o tombo do computador", "Li os avisos acima")
	if b := n.ver(sessaoN1, p); strings.Contains(b, `name="confirma"`) || !strings.Contains(b, "Quem autoriza é o administrador") {
		t.Error("o atendimento vê o formulário de autorizar, com o parâmetro desligado")
	}
	certo := func() url.Values { return url.Values{"confirma": {"041200"}, "prazo": {"3"}, "ciente": {"sim"}} }
	for _, s := range []string{sessaoTeste, sessaoN1} {
		if c, _ := n.autoriza(s, p, certo()); c != http.StatusForbidden {
			t.Errorf("autorizado por quem não pode: %d", c)
		}
	}
	for _, x := range []struct{ k, v, quer string }{{"confirma", "41201", "não é o desta ficha"}, {"confirma", "", "não é o desta ficha"}, {"prazo", "365", "prazo da lista"}, {"ciente", "", "leia os avisos"}} {
		f := certo()
		f.Set(x.k, x.v)
		if _, loc := n.autoriza(sessaoAdmin, p, f); !strings.Contains(loc, x.quer) {
			t.Errorf("%s=%q: %s", x.k, x.v, loc)
		}
	}
	// A ficha que mudou depois de lida não é autorizada.
	velha := certo()
	velha.Set("versao", "1")
	if _, loc, _ := n.manda(sessaoAdmin, p+"/autorizar", velha); !strings.Contains(loc, "mudou enquanto você lia") {
		t.Errorf("versão velha: %s", loc)
	}
	if c, loc := n.autoriza(sessaoAdmin, p, certo()); c != http.StatusSeeOther || !strings.HasSuffix(loc, "feito=autorizada") {
		t.Fatalf("autorizar: %d %s", c, loc)
	}
	b = n.ver(sessaoN1, p+"?feito=autorizada")
	n.tem("autorizada", b, "Pode formatar", "autorizado por thyago", "Formatação autorizada até", "Se não for este, pare", "win11.iso", "ciente de: antes de formatar")
	if strings.Contains(b, `id="autorizar"`) || strings.Contains(b, p+"/alterar") {
		t.Error("a autorizada ainda pede autorização, ou pode ser alterada")
	}
	n.tem("lista", n.ver(sessaoTeste, "/painel/provisionamento"), "pode formatar", "até ")
	if l, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.autorizar"}); len(l) != 1 || l[0].Target != "PC-041200" || !strings.Contains(l[0].Detail, "ciente de: antes de formatar") {
		t.Errorf("auditoria: %+v", l)
	}
	// Desfazer (o atendimento pode), autorizar de novo, e deixar vencer.
	if _, loc, _ := n.manda(sessaoN1, p+"/desautorizar", url.Values{"nota": {"ainda precisa dele"}}); !strings.HasSuffix(loc, "feito=desautorizada") {
		t.Errorf("desfazer: %s", loc)
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/desautorizar", url.Values{"nota": {"de novo"}}); !strings.Contains(loc, "não está mais autorizada") {
		t.Errorf("desfazer duas vezes: %s", loc)
	}
	if _, loc := n.autoriza(sessaoAdmin, p, certo()); !strings.HasSuffix(loc, "feito=autorizada") {
		t.Fatalf("autorizar de novo: %s", loc)
	}
	agora = agora.Add(3*24*time.Hour + time.Second)
	abreSessaoDe(t, st, "admin-depois", "thyago", panel.RoleAdmin)
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{}); !l[0].Expired(agora) {
		t.Error("a autorização não venceu")
	}
}

// O que o patchd sabe do computador aparece antes de alguém apagar o disco dele.
func TestProvisionamentoConferencias(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	srv := protocol.InventoryReport{SchemaVersion: 1, Hash: "h-srv", OS: protocol.OSInfo{Family: "windows", Name: "Windows Server 2022 Standard", Hostname: "SRV-050300"}, Hardware: &protocol.Hardware{SerialNumber: "SRV777"}}
	if _, err := st.SaveInventory(ctx, "SRV-050300", srv); err != nil {
		t.Fatal(err)
	}
	servidor := n.fichaPronta(url.Values{"maquina": {"SRV-050300"}, "tombo": {"50300"}, "serie": {"SRV777"}, "nome": {"PC-041202"}})
	n.tem("servidor, com o nome de outro", n.ver(sessaoAdmin, servidor), "É um servidor (Windows Server 2022 Standard)", "Já há um PC-041202 no parque")

	trocada := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1201"}, "nome": {"PC-041200"}})
	n.tem("tombo de um, série de outro", n.ver(sessaoAdmin, trocada), "Esta série é a do PC-041201, e a ficha diz tombo 41200", "O computador deste tombo no parque é o PC-041200, de série ABC1200")
	n.manda(sessaoAdmin, trocada+"/cancelar", url.Values{"nota": {"série errada"}})

	novo := n.fichaPronta(url.Values{"serie": {"NOVO99"}, "nome": {"RECEPCAO2"}})
	b := n.ver(sessaoAdmin, novo)
	n.tem("fora do parque", b, "nada do que ele tem é conhecido", "escreva o número de série do computador")
	if strings.Contains(b, "Li os avisos acima") {
		t.Error("pede ciência sem aviso nenhum")
	}
	if _, loc := n.autoriza(sessaoAdmin, novo, url.Values{"confirma": {"novo99"}, "prazo": {"1"}}); !strings.HasSuffix(loc, "feito=autorizada") {
		t.Errorf("sem avisos: %s", loc)
	}

	// O registro de um, com a série de outro: o tombo não está na ficha para denunciar.
	for _, x := range []struct{ maquina, serie, quer string }{
		{"PC-041202", "ABC1201", "A ficha é do PC-041202, mas a série dela é a do PC-041201"},
		{"RECEPCAO", "OUTRA55", "o RECEPCAO tem a série 7654321, e a ficha diz OUTRA55"},
	} {
		p := n.fichaPronta(url.Values{"maquina": {x.maquina}, "serie": {x.serie}, "nome": {"TROCADO"}})
		n.tem(x.maquina, n.ver(sessaoAdmin, p), x.quer, "Li os avisos acima")
		n.manda(sessaoAdmin, p+"/cancelar", url.Values{"nota": {"série errada"}})
	}

	// Com alguém usando agora, e um caso de roubo aberto: não se formata.
	est := estadoFora("fulano")
	roubado := n.fichaPronta(url.Values{"maquina": {"PC-041201"}, "tombo": {"41201"}, "serie": {"ABC1201"}, "nome": {"PC-041201"}})
	if err := st.SaveHostState(ctx, "PC-041201", est, ""); err != nil {
		t.Fatal(err)
	}
	n.tem("em uso", n.ver(sessaoAdmin, roubado), "Com a sessão aberta: Fulano de Tal")
	if _, _, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: "PC-041201", Kind: store.MissingStolen, OpenedAt: time.Now(), OpenedBy: "ana"}); err != nil {
		t.Fatal(err)
	}
	b = n.ver(sessaoAdmin, roubado)
	n.tem("roubado", b, "não pode ser formatado agora", "encerre o caso antes")
	if strings.Contains(b, `name="confirma"`) {
		t.Error("o formulário aparece com o caso aberto")
	}
	if _, loc, _ := n.manda(sessaoAdmin, roubado+"/autorizar", url.Values{"confirma": {"41201"}, "prazo": {"1"}, "ciente": {"sim"}}); !strings.Contains(loc, "encerre o caso antes") {
		t.Errorf("autorizar o roubado: %s", loc)
	}
}

// Com o parâmetro ligado, o atendimento também autoriza.
func TestProvisionamentoAtendimentoAutoriza(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.ProvisionSupportKey: "1"}))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	p := n.fichaPronta(url.Values{"serie": {"NOVO99"}, "nome": {"RECEPCAO2"}})
	f := url.Values{"confirma": {"novo99"}, "prazo": {"1"}}
	if c, _ := n.autoriza(sessaoTeste, p, f); c != http.StatusForbidden {
		t.Errorf("a leitura autorizou: %d", c)
	}
	if _, loc := n.autoriza(sessaoN1, p, f); !strings.HasSuffix(loc, "feito=autorizada") {
		t.Errorf("o atendimento não autorizou: %s", loc)
	}
	n.tem("quem", n.ver(sessaoTeste, p), "autorizado por ana.souza")
}

// A mídia contra o cadastro: a edição que ela não tem não se grava, a tela mostra as que tem, e colar o texto não cria outra revisão.
func TestImagemConfereAMidia(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("diz", "Index : 1\r\nName : Windows 11 Home\r\n\r\nIndex : 6\r\nName : Windows 11 Pro\r\nArchitecture : x64\r\n")
	img.Set("edicao", "Windows 11 Enterprise")
	c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img)
	if c != http.StatusUnprocessableEntity {
		t.Fatalf("gravou a edição que a mídia não tem: %d", c)
	}
	n.tem("a recusa", b, "Windows 11 Enterprise” não está na mídia", "6, Windows 11 Pro", `<option value="Windows 11 Home">`, "2 imagens dentro do arquivo")
	img.Set("edicao", "Windows 11 Pro")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("a certa: %d %s", c, b)
	}
	n.tem("a lista", n.ver(sessaoAdmin, "/painel/imagens"), "conferida: 2 imagens dentro do arquivo")
	img.Set("id", "1")
	img.Set("midia", "propria")
	img.Set("indice", "3")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusUnprocessableEntity || !strings.Contains(b, "número 3 não está na mídia") || !strings.Contains(b, `<option value="6">6: Windows 11 Pro</option>`) {
		t.Errorf("o número que não existe: %d", c)
	}
	img.Set("midia", "microsoft")
	img.Set("diz", "")
	n.manda(sessaoAdmin, "/painel/imagens", img)
	if l, _ := st.ProvisionImages(context.Background()); len(l) != 1 || l[0].Revision != 1 || l[0].Media != "" {
		t.Errorf("o texto da mídia mudou a revisão, ou não saiu: %+v", l)
	}
}
