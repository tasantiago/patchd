package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Os rótulos do Installomator dos testes, no formato do script de verdade.
const rotulosDeTeste = `prancheta)
    name="Prancheta"
    type="zip"
    ;;
catalogador)
    name="Catalogador"
    type="dmg"
    ;;
catalogadoresr)
    name="Catalogador"
    type="dmg"
    ;;
navegadorvalente)
    name="Navegador Valente"
    type="dmg"
    ;;
agenda)
    name="Agenda Local"
    type="dmg"
    ;;
compactador)
    name="Compactador"
    type="dmg"
    ;;
libreoffice)
    name="LibreOffice"
    type="dmg"
    ;;
notas)
    name="Notas de Campo"
    type="pkg"
    ;;
googlechrome)
    name="Google Chrome"
    type="dmg"
    ;;
`

// homebrewFalso: o que o Homebrew responde, e por quais nomes perguntaram.
type homebrewFalso struct {
	casks  map[string]thirdparty.Cask
	fora   bool
	pedido []string
}

func (h *homebrewFalso) cask(_ context.Context, token string) (thirdparty.Cask, error) {
	h.pedido = append(h.pedido, token)
	if h.fora {
		return thirdparty.Cask{}, errors.New("https://formulae.brew.sh: conexão recusada")
	}
	if c, ok := h.casks[token]; ok {
		c.Token = token
		return c, nil
	}
	return thirdparty.Cask{}, thirdparty.ErrNoCask
}

func parqueParaIncluir(t *testing.T) (*parqueDeMacs, *homebrewFalso) {
	t.Helper()
	h := &homebrewFalso{casks: map[string]thirdparty.Cask{
		"prancheta":         {Name: "Prancheta", Version: "126.13.7", Apps: []string{"Prancheta.app"}},
		"navegador-valente": {Name: "Navegador Valente", Version: "1.101.68.0,201.68", Apps: []string{"Navegador Valente.app"}},
		"catalogador":       {Name: "Catalogador", Version: "9.0.1.2212", Apps: []string{"Catalogador.app"}},
		"agenda-local":      {Name: "Agenda", Version: "5.0", Apps: []string{"Agenda de Outra Empresa.app"}},
		"compactador":       {Name: "7zip", Version: "3.1", Apps: []string{"Compactador.app"}},
		"notas":             {Name: "Outro Programa", Version: "3.0", Apps: []string{"Outro.app"}},
		"notas-de-campo":    {Name: "Notas de Campo", Version: "2.5", Apps: nil}, // vem num pacote
		"aposentado":        {Name: "Prancheta", Version: "126.13.7", Apps: []string{"Prancheta.app"}, Retired: true},
	}}
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	p := novoParqueDeMacs(t, api.WithCustomApps(m, nil, nil), api.WithMacCask(h.cask))
	p.poe(t, "mac-1", "macOS 26.7.3", "Prancheta 126.12.5", "Google Chrome 158.0", "Programa Interno 1.0", "Catalogador 8.0", "~Notas de Campo 2.0")
	p.poe(t, "mac-2", "macOS 26.7.3", "Prancheta 126.13.7", "Navegador Valente 159.1.101.60")
	p.poe(t, "mac-3", "macOS 26.7.3", "Prancheta 126.12.5")
	p.poe(t, "win-1", "Windows 11 Pro", "Prancheta 1.0", "Só do Windows 1.0")
	return p, h
}

func (p *parqueDeMacs) incluir(q url.Values) string {
	return pagina(p.h, "GET", "/painel/macs/programas/incluir?"+q.Encode(), sessaoAdmin, nil).Body.String()
}

// entre: o pedaço da página que começa em um id.
func entre(html, id string) string {
	i := strings.Index(html, `id="`+id+`"`)
	if i < 0 {
		return ""
	}
	if j := strings.Index(html[i:], `<div class="card"`); j > 0 {
		return html[i : i+j]
	}
	return html[i:]
}

// docs/macos.md, Incluir outro programa: a lista é o que os Macs têm e ninguém acompanha.
func TestProgramasDeMacParaIncluir(t *testing.T) {
	p, _ := parqueParaIncluir(t)
	faltam := soTexto(entre(p.incluir(nil), "faltam"))
	for _, quer := range []string{"sem acompanhamento (3)", "Prancheta 3 126.13.7 Incluir", "Navegador Valente 1 159.1.101.60", "Catalogador 1 8.0", "1 programa que o Installomator não conhece", ": Programa Interno."} {
		if !strings.Contains(faltam, quer) {
			t.Errorf("faltou %q em %q", quer, faltam)
		}
	}
	// O que já tem regra, o que está só na pasta da pessoa e o que é do Windows ficam de fora.
	for _, fora := range []string{"Google Chrome", "Notas de Campo", "Só do Windows"} {
		if strings.Contains(faltam, fora) {
			t.Errorf("%s não devia aparecer: %q", fora, faltam)
		}
	}
	if i, j := strings.Index(faltam, "Prancheta"), strings.Index(faltam, "Navegador Valente"); i > j {
		t.Errorf("o que está em mais Macs vem primeiro: %q", faltam)
	}
	// Só quem administra inclui; o botão some para os outros.
	if r := pagina(p.h, "GET", "/painel/macs/programas/incluir", sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if s := pagina(p.h, "GET", "/painel/macs/programas", sessaoTeste, nil).Body.String(); strings.Contains(s, "/programas/incluir") {
		t.Error("a leitura vê o botão de incluir")
	}
	if s := pagina(p.h, "GET", "/painel/macs/programas", sessaoAdmin, nil).Body.String(); !strings.Contains(s, "/programas/incluir") {
		t.Error("o admin não vê o botão de incluir")
	}
}

// O formulário já vem preenchido, e diz por que não dá quando não dá.
func TestConferirProgramaDeMac(t *testing.T) {
	p, brew := parqueParaIncluir(t)
	p.poe(t, "mac-4", "macOS 26.7.3", "Notas de Campo 2.0", "Agenda Local 4.0")
	for _, c := range []struct {
		nome, programa, cask, rotulo string
		diz, naoDiz                  []string
		pedidos                      string
		pode                         bool
	}{
		{"o mesmo nome", "Prancheta", "", "", []string{"3 Macs têm o programa, na versão 126.13.7, 126.12.5", "Versão mais nova 126.13.7", "Já aprovar a 126.13.7"}, []string{"começo", "Confira"}, "prancheta", true},
		{"o Mac mostra só o começo", "Catalogador", "", "", []string{"9.0.1.2212 · o Mac mostra só o começo dela: o patchd compara 9.0", "Rótulo no Installomator catalogador catalogadoresr"}, nil, "catalogador", true},
		{"outra numeração", "Navegador Valente", "", "", []string{"os Macs mostram 159.1.101.60, e o Homebrew publica 1.101.68.0: as duas numerações são diferentes"}, []string{"Já aprovar"}, "navegador-valente", false},
		{"vem num pacote: pede para conferir", "Notas de Campo", "", "", []string{"O Homebrew não diz que notas-de-campo instala o aplicativo Notas de Campo"}, nil, "notas-de-campo notas notas-de-campo-app notasdecampo", true},
		{"o nome escrito à mão vale", "Notas de Campo", "notas", "", []string{"O Homebrew não diz que notas instala"}, nil, "notas", true},
		{"um de mesmo nome que é outro programa não serve", "Agenda Local", "", "", []string{"Não achei este programa no Homebrew"}, []string{"Já aprovar"}, "agenda-local agenda agenda-local-app agendalocal", false},
		{"escrito à mão, serve, e pede para conferir", "Agenda Local", "agenda-local", "", []string{"O Homebrew não diz que agenda-local instala o aplicativo Agenda Local"}, nil, "agenda-local", true},
		{"nome errado", "Prancheta", "pranchetta", "", []string{"Não achei este programa no Homebrew"}, []string{"Já aprovar"}, "pranchetta", false},
		{"descontinuado", "Prancheta", "aposentado", "", []string{"O Homebrew parou de acompanhar"}, []string{"Já aprovar"}, "aposentado", false},
		{"rótulo de outro programa", "Prancheta", "", "catalogador", []string{"O Installomator não tem esse rótulo"}, []string{"Já aprovar"}, "", false},
	} {
		brew.pedido = nil
		html := entre(p.incluir(url.Values{"programa": {c.programa}, "cask": {c.cask}, "rotulo": {c.rotulo}}), "escolhido")
		s := soTexto(html)
		for _, quer := range c.diz {
			if !strings.Contains(s, quer) {
				t.Errorf("%s: faltou %q em %q", c.nome, quer, s)
			}
		}
		for _, fora := range c.naoDiz {
			if strings.Contains(s, fora) {
				t.Errorf("%s: não devia dizer %q: %q", c.nome, fora, s)
			}
		}
		if got := strings.Join(brew.pedido, " "); got != c.pedidos {
			t.Errorf("%s: perguntou por %q, e devia ser %q", c.nome, got, c.pedidos)
		}
		if pode := strings.Contains(html, `method="post"`); pode != c.pode {
			t.Errorf("%s: dá para incluir = %v", c.nome, pode)
		}
	}
	// O que se sabe de um programa e pode fazer a TI desistir aparece antes de incluir.
	brew.casks["libreoffice"] = thirdparty.Cask{Name: "LibreOffice", Version: "26.8.4", Apps: []string{"LibreOffice.app"}}
	p.poe(t, "mac-6", "macOS 26.7.3", "LibreOffice 26.8.3.1")
	if s := soTexto(p.incluir(url.Values{"programa": {"LibreOffice"}})); !strings.Contains(s, "quem o usa abriria o LibreOffice em inglês") || !strings.Contains(s, "Já aprovar a 26.8.4") {
		t.Errorf("sem o aviso do idioma: %q", s)
	}
	if s := soTexto(p.incluir(url.Values{"programa": {"Prancheta"}})); strings.Contains(s, "em inglês") {
		t.Error("o aviso do LibreOffice apareceu em outro programa")
	}
	brew.fora = true
	if s := soTexto(p.incluir(url.Values{"programa": {"Prancheta"}})); !strings.Contains(s, "O Homebrew não respondeu agora") || strings.Contains(s, "conexão recusada") {
		t.Errorf("o Homebrew fora do ar: %q", s)
	}
	if s := soTexto(p.incluir(url.Values{"programa": {"Google Chrome"}})); !strings.Contains(s, "Nenhum Mac tem esse programa sem acompanhamento") {
		t.Errorf("um que já tem regra: %q", s)
	}
}

func TestIncluirProgramaDeMac(t *testing.T) {
	p, brew := parqueParaIncluir(t)
	ctx := context.Background()
	manda := func(acao string, form url.Values) (int, string) {
		t.Helper()
		r := pagina(p.h, "POST", "/painel/macs/programas/"+acao, sessaoAdmin, form)
		if r.Code == http.StatusSeeOther {
			return r.Code, soTexto(pagina(p.h, "GET", local(r), sessaoAdmin, nil).Body.String())
		}
		return r.Code, soTexto(r.Body.String())
	}
	guardados := func() (ids []string) {
		l, _ := p.st.CustomApps(ctx)
		for _, c := range l {
			ids = append(ids, c.ID)
		}
		return ids
	}

	// O que não passa na conferência não entra, mesmo pedido direto.
	for nome, c := range map[string]struct {
		form url.Values
		code int
		diz  string
	}{
		"numeração diferente":      {url.Values{"programa": {"Navegador Valente"}}, 422, "as duas numerações são diferentes"},
		"rótulo de fora":           {url.Values{"programa": {"Prancheta"}, "rotulo": {"valuesfromarguments"}}, 422, "O Installomator não tem esse rótulo"},
		"cask que não existe":      {url.Values{"programa": {"Prancheta"}, "cask": {"naoexiste"}}, 422, "Não achei este programa no Homebrew"},
		"nome de um que já existe": {url.Values{"programa": {"Prancheta"}, "nome": {"Google Chrome"}}, 422, "Já há um programa de Mac com o identificador google-chrome"},
		"nome sem letra":           {url.Values{"programa": {"Prancheta"}, "nome": {"***"}}, 422, "não passou na conferência"},
		"nenhum Mac tem":           {url.Values{"programa": {"Só do Windows"}}, 303, "Nada foi incluído"},
		"já acompanhado":           {url.Values{"programa": {"Google Chrome"}}, 303, "Nada foi incluído"},
	} {
		if code, s := manda("incluir", c.form); code != c.code || !strings.Contains(s, c.diz) {
			t.Errorf("%s: %d %q", nome, code, s)
		}
	}
	if l := guardados(); len(l) != 0 {
		t.Fatalf("entrou o que não devia: %q", l)
	}

	if _, s := manda("incluir", url.Values{"programa": {"Prancheta"}}); !strings.Contains(s, "Programa incluído.") || !strings.Contains(s, "Prancheta Prancheta prancheta prancheta thyago") {
		t.Errorf("incluído: %q", s)
	}
	if l := guardados(); !slices.Equal(l, []string{"prancheta/macos"}) {
		t.Fatalf("guardados: %q", l)
	}
	// Vale na hora, com a versão do Homebrew.
	html := pagina(p.h, "GET", "/painel/macs/programas", sessaoAdmin, nil).Body.String()
	if s := soTexto(linha(html, "prancheta")); !strings.Contains(s, "Espera aprovação A 126.13.7 atualizaria 2 Macs.") {
		t.Errorf("na lista dos programas: %q", s)
	}
	if s := soTexto(entre(p.incluir(nil), "faltam")); strings.Contains(s, "Prancheta") {
		t.Errorf("continuou entre os que faltam: %q", s)
	}
	if l, _ := p.st.ThirdPartyApprovals(ctx); len(l) != 0 {
		t.Errorf("incluir aprovou sozinho: %+v", l)
	}
	// A página dos programas do Windows não o mostra, e o excluir de lá não o tira.
	if s := pagina(p.h, "GET", "/painel/patch/terceiros/incluir", sessaoAdmin, nil).Body.String(); strings.Contains(s, "Prancheta") {
		t.Error("o programa de Mac apareceu entre os do Windows")
	}
	if r := pagina(p.h, "POST", "/painel/patch/terceiros/incluidos/excluir", sessaoAdmin, url.Values{"id": {"prancheta/macos"}}); !strings.Contains(local(r), "nao-encontrado") || len(guardados()) != 1 {
		t.Errorf("tirado pela página do Windows: %s %q", local(r), guardados())
	}

	// Com a caixa marcada, já sai aprovado, na parte da versão que o Mac mostra.
	brew.pedido = nil
	if _, s := manda("incluir", url.Values{"programa": {"Catalogador"}, "nome": {"Catalogador (biblioteca)"}, "rotulo": {"catalogadoresr"}, "aprovar": {"1"}}); !strings.Contains(s, "Programa incluído e aprovado.") {
		t.Errorf("incluído e aprovado: %q", s)
	}
	l, _ := p.st.ThirdPartyApprovals(ctx)
	if len(l) != 1 || l[0].AppID != "catalogador-biblioteca/macos" || l[0].Version != "9.0" || l[0].ApprovedBy != "thyago" {
		t.Errorf("aprovação: %+v", l)
	}
	if !slices.Equal(guardados(), []string{"catalogador-biblioteca/macos", "prancheta/macos"}) {
		t.Errorf("guardados: %q", guardados())
	}
	eventos := map[string]string{}
	trilha, _ := p.st.AuditEvents(ctx, store.AuditFilter{Limit: 20})
	for _, e := range trilha {
		eventos[e.Action+" "+e.Target] = e.Detail
	}
	if d := eventos["terceiros.incluir catalogador-biblioteca"]; d != "Catalogador (biblioteca) · nos Macs · Installomator catalogadoresr · Homebrew catalogador" {
		t.Errorf("auditoria: %q", d)
	}
	if d := eventos["terceiros.aprovar catalogador-biblioteca"]; d != "9.0 · nos Macs" {
		t.Errorf("auditoria da aprovação: %q", d)
	}

	// Aprovado, não sai; sem a aprovação, sai, e volta a ser oferecido.
	if _, s := manda("tirar", url.Values{"id": {"catalogador-biblioteca"}}); !strings.Contains(s, "O programa está em uso") || len(guardados()) != 2 {
		t.Errorf("tirou um aprovado: %q", s)
	}
	if ok, _ := p.st.RevokeThirdParty(ctx, "catalogador-biblioteca/macos", "9.0"); !ok {
		t.Fatal("revogar")
	}
	if _, s := manda("tirar", url.Values{"id": {"catalogador-biblioteca"}}); !strings.Contains(s, "Programa tirado.") || !strings.Contains(s, "Catalogador 1 8.0 Incluir") {
		t.Errorf("tirar: %q", s)
	}
	if !slices.Equal(guardados(), []string{"prancheta/macos"}) {
		t.Errorf("guardados: %q", guardados())
	}
}

// O que segura um programa é a decisão tomada para ele nos Macs. A do Windows com o mesmo identificador é de outra regra.
func TestTirarProgramaDeMacEmUso(t *testing.T) {
	p, _ := parqueParaIncluir(t)
	ctx := context.Background()
	p.poe(t, "mac-5", "macOS 26.7.3", "Compactador 3.0")
	manda := func(acao string, form url.Values) string {
		t.Helper()
		return local(pagina(p.h, "POST", "/painel/macs/programas/"+acao, sessaoAdmin, form))
	}
	for _, x := range []string{"Prancheta", "Compactador"} {
		if l := manda("incluir", url.Values{"programa": {x}}); !strings.Contains(l, "incluido=") {
			t.Fatalf("incluir %s: %q", x, l)
		}
	}
	_, _ = p.st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "7zip", Version: "26.04", ApprovedBy: "ana"}) // o 7-Zip do Windows
	if err := p.st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "prancheta", CanInstall: true, UpdatedBy: "ana"}); err != nil {
		t.Fatal(err)
	}
	if l := manda("tirar", url.Values{"id": {"prancheta"}}); !strings.Contains(l, "erro=em-uso") {
		t.Errorf("tirou o que a Central oferece: %q", l)
	}
	if l := manda("tirar", url.Values{"id": {"7zip"}}); !strings.Contains(l, "tirado=7zip") {
		t.Errorf("a aprovação do Windows segurou o de Mac: %q", l)
	}
	if l := manda("tirar", url.Values{"id": {"7zip"}}); !strings.Contains(l, "erro=nao-incluido") {
		t.Errorf("tirou de novo o que já saiu: %q", l)
	}
	if l, _ := p.st.CustomApps(ctx); len(l) != 1 || l[0].ID != "prancheta/macos" {
		t.Errorf("ficaram: %+v", l)
	}
}

// O nome que o macOS mostra pode mudar com o idioma: a lista, o rótulo e a regra saem do nome do arquivo.
func TestIncluirDeMacPeloNomeDoArquivo(t *testing.T) {
	p, _ := parqueParaIncluir(t)
	ctx := context.Background()
	traduzido := protocol.Software{Name: "Quadro de Desenho", Version: "126.12.5", Scope: "machine", Source: "/Applications/Prancheta.app"}
	if _, err := p.st.SaveInventory(ctx, "mac-pt", protocol.InventoryReport{SchemaVersion: 1, Hash: "pt", OS: protocol.OSInfo{Family: "darwin", ID: "macos"}, Software: []protocol.Software{traduzido,
		{Name: "Ajudante", Version: "1.0", Scope: "machine", Source: "/Applications/Prancheta.app/Contents/Helpers/Ajudante.app"},
		{Name: "Safari", Version: "27.3", Scope: "machine", Source: "/System/Cryptexes/App/System/Applications/Safari.app"}}}); err != nil {
		t.Fatal(err)
	}
	faltam := soTexto(entre(p.incluir(nil), "faltam"))
	if !strings.Contains(faltam, "Prancheta 4 126.13.7 Incluir") {
		t.Errorf("o traduzido não entrou na conta: %q", faltam)
	}
	for _, fora := range []string{"Quadro de Desenho", "Ajudante", "Safari"} {
		if strings.Contains(faltam, fora) {
			t.Errorf("%s não devia aparecer: %q", fora, faltam)
		}
	}
	if r := pagina(p.h, "POST", "/painel/macs/programas/incluir", sessaoAdmin, url.Values{"programa": {"Prancheta"}}); !strings.Contains(local(r), "incluido=prancheta") {
		t.Fatalf("incluir: %d %s", r.Code, local(r))
	}
	l, _ := p.st.CustomApps(ctx)
	m, errs := thirdparty.WithCustom(thirdparty.Manifest{Version: 1}, []json.RawMessage{l[0].Rule})
	if len(errs) != 0 || !m.Apps[0].MatchesSoftware(traduzido) {
		t.Errorf("a regra não reconhece o traduzido: %s %v", l[0].Rule, errs)
	}
}

// Sem o Installomator no cache não há rótulos: a página diz o que falta, em vez de uma lista vazia.
func TestIncluirDeMacSemOInstallomator(t *testing.T) {
	m, _ := thirdparty.Default()
	p := novoParqueDeMacs(t, api.WithCustomApps(m, nil, nil), api.WithInstallomator(installomator.Script{Version: "9.9", SHA256: strings.Repeat("a", 64)}))
	if s := soTexto(p.incluir(nil)); !strings.Contains(s, "Ainda não dá para incluir: o Installomator 9.9 não está no cache") {
		t.Errorf("%q", s)
	}
	if r := pagina(p.h, "POST", "/painel/macs/programas/incluir", sessaoAdmin, url.Values{"programa": {"Prancheta"}}); !strings.Contains(local(r), "erro=fora") {
		t.Errorf("incluiu sem os rótulos: %d %s", r.Code, local(r))
	}
	sem := novoParqueDeMacs(t)
	if s := soTexto(sem.incluir(nil)); !strings.Contains(s, "não tem os programas de terceiros ligados") {
		t.Errorf("servidor sem os programas do painel: %q", s)
	}
}
