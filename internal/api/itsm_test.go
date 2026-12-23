package api_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestEnderecoDoITSM(t *testing.T) {
	for _, v := range []string{"", " https://chamados.exemplo.local/novo ", "http://192.0.2.5:8080/x?eq={computador}&p={patrimonio}&u={usuario}#abrir"} {
		if g, err := api.ParseITSMURL(v); err != nil || g != strings.TrimSpace(v) {
			t.Errorf("%q: %q %v", v, g, err)
		}
	}
	for _, v := range []string{"chamados.exemplo.local", "javascript:alert(1)", "ftp://x/y", "https://", "https://ana:senha@exemplo.local/", "https://{computador}.exemplo.local/", "https://{usuario}/x", "https://exemplo.local/{senha}",
		"https://exemplo.local/a b", `https://exemplo.local/"x`, "https://exemplo.local/<x>", "https://exemplo.local/" + strings.Repeat("a", 600)} {
		if g, err := api.ParseITSMURL(v); err == nil {
			t.Errorf("%q aceito: %q", v, g)
		}
	}
}

// Com os pedidos desligados (o padrão), não há fila em lugar nenhum: nem no menu, nem na ficha, nem na
// Central. Com o endereço do ITSM, a Central só leva até ele; com os pedidos ligados, ele não aparece.
func TestComOITSMDaInstituicao(t *testing.T) {
	ctx := t.Context()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{}}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	poe := func() {
		if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "SALA-900001"}}); err != nil {
			t.Fatal(err)
		}
		_ = st.SaveHostState(ctx, maqWin, &protocol.MachineState{Users: []protocol.LoggedUser{{Account: contaAna, DisplayName: "Ana Souza", Session: protocol.SessionConsole, Active: true}}}, "192.0.2.7")
		_ = st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO", Room: "SALA 1"}}, store.AssetImport{By: "t", File: "p.csv"})
	}
	poe()
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	loja := func() protocol.SelfServiceCatalog {
		t.Helper()
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
		r := envia(h, "POST", "/api/v1/agent/selfservice/catalog", cred, b)
		var c protocol.SelfServiceCatalog
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &c) != nil {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		return c
	}
	const novo = "/painel/atendimento/novo"
	for _, u := range []string{"/painel/", "/painel/inventario", "/painel/maquinas/" + maqWin, "/painel/avisos", "/painel/atendimento/guias", "/painel/atendimento/impressoras", "/painel/ajuda"} {
		if b := ver(u); strings.Contains(b, "Pedidos de ajuda") || strings.Contains(b, novo) || strings.Contains(b, `href="/painel/atendimento"`) || strings.Contains(b, "/painel/atendimento/numeros") {
			t.Errorf("%s ainda leva à fila de pedidos", u)
		}
	}
	if b := ver("/painel/avisos"); !strings.Contains(b, `href="/painel/atendimento/guias">Como fazer`) || !strings.Contains(b, "Avisos e guias") {
		t.Error("sem a fila, os avisos levam aos guias")
	}
	for _, m := range []string{"GET", "POST"} {
		if r := pagina(h, m, novo, sessaoN1, url.Values{"maquina": {maqWin}, "conta": {contaAna}, "assunto": {"impressora"}, "texto": {"não imprime"}}); r.Code != http.StatusSeeOther {
			t.Errorf("%s: %d", m, r.Code)
		}
	}
	if l, _ := st.HelpTickets(ctx, store.HelpFilter{}); len(l) != 0 {
		t.Errorf("abriu um pedido: %+v", l)
	}
	if c := loja(); c.Desk != nil || c.Help != nil {
		t.Errorf("sem nada configurado, a Central não mostra nada: %+v", c.Desk)
	}
	par.muda(api.ITSMNameKey, "Portal da TI")
	par.muda(api.ITSMURLKey, "https://chamados.exemplo.local/novo?eq={computador}&p={patrimonio}&u={usuario}")
	if c := loja(); c.Phone != "" {
		t.Errorf("sem o telefone: %q", c.Phone)
	}
	par.muda(api.SupportPhoneKey, " ramal 1234,  das 8h às 18h ")
	c := loja()
	if c.Phone != "ramal 1234, das 8h às 18h" {
		t.Errorf("o telefone: %q", c.Phone)
	}
	if c.Help != nil || c.Desk == nil || c.Desk.Name != "Portal da TI" || c.Desk.URL != "https://chamados.exemplo.local/novo?eq=SALA-900001&p=900001&u=ana.souza" ||
		len(c.Desk.Facts) < 4 || c.Desk.Facts[0] != (protocol.DeskFact{Label: "Computador", Value: "SALA-900001"}) {
		t.Fatalf("%+v", c.Desk)
	}
	// O resumo para colar no chamado.
	b := html.UnescapeString(ver("/painel/maquinas/" + maqWin + "/resumo"))
	for _, quer := range []string{"Computador: SALA-900001\n", "Patrimônio: 900001\n", "Local: Anexo · Sala 1\n", "Conectado agora: Ana Souza\n", "IP: 192.0.2.7\n", "Sistema: Windows 11 Pro\n", "Fazer o diagnóstico antes",
		`href="https://chamados.exemplo.local/novo?eq=SALA-900001&p=900001&u=ana.souza" target="_blank" rel="noopener noreferrer">Abrir o Portal da TI`} {
		if !strings.Contains(b, quer) {
			t.Errorf("resumo sem %q:\n%s", quer, b)
		}
	}
	d := diagnosticoRuim()
	d.CollectedAt = time.Now().UTC()
	if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{MachineID: maqWin, ReceivedAt: time.Now().UTC(), Data: *d}); err != nil {
		t.Fatal(err)
	}
	if b := ver("/painel/maquinas/" + maqWin + "/resumo"); !strings.Contains(b, "\nDiagnóstico de ") || !strings.Contains(b, "\n- ") || !strings.Contains(b, "Ver o diagnóstico") {
		t.Errorf("com o diagnóstico:\n%s", b)
	}
	if r := pagina(h, "GET", "/painel/maquinas/"+maqWin+"/resumo", sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if r := pagina(h, "GET", "/painel/maquinas/nao-existe/resumo", sessaoN1, nil); r.Code != http.StatusNotFound {
		t.Errorf("inexistente: %d", r.Code)
	}
	// Quem quer a fila do patchd liga; aí o ITSM sai da Central.
	par.muda(api.HelpKey, api.HelpNoDiag)
	if c := loja(); c.Desk != nil || c.Help == nil {
		t.Error("um dos dois, nunca os dois")
	}
	if b := ver("/painel/"); !strings.Contains(b, "Pedidos de ajuda") {
		t.Error("ligado, o menu volta")
	}
}

func TestTelefoneDoAtendimento(t *testing.T) {
	for v, quer := range map[string]string{"": "", " (00)  0000-0000 ": "(00) 0000-0000", "ramal 1234, das 8h às 18h": "ramal 1234, das 8h às 18h"} {
		if g, err := api.ParseSupportPhone(v); err != nil || g != quer {
			t.Errorf("%q: %q %v", v, g, err)
		}
	}
	for _, v := range []string{strings.Repeat("1", api.MaxSupportPhone+1), "1234\x00", "1\u202e2"} {
		if g, err := api.ParseSupportPhone(v); err == nil {
			t.Errorf("%q aceito: %q", v, g)
		}
	}
}

func TestRoboSemAFilaDePedidos(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{api.ITSMNameKey: "Portal <TI>", api.ITSMURLKey: "https://chamados.exemplo.local/novo?eq={computador}"}}
	r := novoRobo(t, api.WithSettings(par))
	ehWindows(t, r.st, maqWin)
	if s := tgTexto(r.diz(t, "/ajuda")); strings.Contains(s, "/atendimentos") || strings.Contains(s, "/pedido ") || strings.Contains(s, "/meus") || strings.Contains(s, "Atendimento") || !strings.Contains(s, "/maquina") {
		t.Errorf("a ajuda:\n%s", s)
	}
	for _, c := range []string{"/atendimentos", "/meus", "/pedido ana"} {
		if s := tgTexto(r.diz(t, c)); !strings.Contains(s, "estão desligados") || !strings.Contains(s, "Portal <TI>") {
			t.Errorf("%s:\n%s", c, s)
		}
	}
	if s := tgTexto(r.toca(t, tgBotao(r.diz(t, "/maquina "+maqWin[:8]), "Resumo para o chamado"))); !strings.Contains(s, "Toque no texto para copiar") || !strings.Contains(s, "Computador: vm") {
		t.Errorf("o resumo:\n%s", s)
	}
	par.muda(api.HelpKey, api.HelpNoDiag)
	if s := tgTexto(r.diz(t, "/ajuda")); !strings.Contains(s, "/atendimentos") {
		t.Error("ligado, os comandos voltam")
	}
}

// O resumo que a Central escreve entra no endereço lá, e não aqui: o servidor só avisa onde ele cabe, e a
// Central anterior recebe um endereço que já funciona sem ele.
func TestResumoNoEnderecoDoITSM(t *testing.T) {
	ctx := t.Context()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{api.ITSMURLKey: "https://chamados.exemplo.local/novo?eq={computador}&d={resumo}"}}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "SALA-{resumo}"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
	loja := func() (c protocol.SelfServiceCatalog) {
		_ = json.Unmarshal(envia(h, "POST", protocol.SelfServiceCatalogPath, cred, b).Body.Bytes(), &c)
		return c
	}
	c := loja()
	if c.Desk == nil || strings.Contains(c.Desk.URL, protocol.DeskSummary) || !strings.HasSuffix(c.Desk.URL, "&d=") || strings.Count(c.Desk.Fill, protocol.DeskSummary) != 1 {
		t.Fatalf("%+v", c.Desk)
	}
	if u := protocol.DeskFill(c.Desk.Fill, "a & b\n#1"); !strings.HasSuffix(u, "&d=a%20%26%20b%0A%231") {
		t.Error(u)
	}
	// No painel, o botão já leva o resumo que está na tela.
	if b := html.UnescapeString(pagina(h, "GET", "/painel/maquinas/"+maqWin+"/resumo", sessaoAdmin, nil).Body.String()); !strings.Contains(b, "&d=Computador%3A%20SALA-") {
		t.Error("o botão do painel vai sem o resumo")
	}
	par.muda(api.ITSMURLKey, "https://chamados.exemplo.local/novo?eq={computador}")
	if c := loja(); c.Desk == nil || c.Desk.Fill != "" {
		t.Errorf("sem o campo, nada a preencher: %+v", c.Desk)
	}
}
