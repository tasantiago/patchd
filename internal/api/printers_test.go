package api_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Do cadastro à Central: a lista colada entra inteira ou não entra; a máquina recebe primeiro as do
// andar e do prédio dela; quem atende um pedido de impressora vê as de perto.
func TestImpressorasPerto(t *testing.T) {
	ctx := context.Background()
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	_, _ = st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "nb", OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Arch: "amd64", Hostname: "PC900001"}})
	_, _ = st.CheckInAll(ctx, maqWin, store.Checkin{AgentVersion: "v1", InventoryHash: "nb", Addr: "192.0.2.20", At: time.Now().UTC(),
		State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, IPv4: []string{"192.0.2.20/24"}}}}})
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "EDIFICIO SEDE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveFloorLocations(ctx, []store.FloorLocation{{FloorKey: store.FloorKey{Building: "EDIFICIO SEDE", Spec: "192.0.2.0/24"}, Name: "2º andar"}}, "t"); err != nil {
		t.Fatal(err)
	}
	const pag = "/painel/atendimento/impressoras"
	inclui := func(f url.Values) (int, string) {
		r := pagina(h, "POST", pag+"/incluir", sessaoAdmin, f)
		return r.Code, r.Body.String()
	}
	if pg := pagina(h, "GET", pag, sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "Nenhuma impressora ainda") || !strings.Contains(pg, `<option value="2º andar">`) {
		t.Error("vazia, com os andares do cadastro para escolher")
	}
	ruim := "Boa;\\\\srv\\boa;;;\nSem caminho;fila;;;\nLonge;\\\\srv\\longe;PREDIO INVENTADO;;\nAndar;\\\\srv\\andar;;2º andar;\nDe novo;\\\\SRV\\BOA;;;\nx;\\\\srv\\x;;;;;<b>\nz\n"
	n, pg := inclui(url.Values{"lista": {ruim}})
	if n != 422 || !strings.Contains(pg, "Nada foi gravado") || !strings.Contains(pg, "linha 2: o caminho") || !strings.Contains(pg, "linha 3: o prédio “PREDIO INVENTADO” não está no patrimônio") || !strings.Contains(pg, "linha 5: o caminho se repete") ||
		!strings.Contains(pg, "e mais 1") || !strings.Contains(pg, "Sem caminho;fila") || strings.Contains(pg, ";<b>") {
		t.Errorf("lista com erros: %d", n)
	}
	if l, _ := st.Printers(ctx); len(l) != 0 {
		t.Fatalf("entrou algo da lista ruim: %+v", l)
	}
	boa := "Outra;\\\\srv\\outra\r\nPreta do térreo\t\\\\srv\\preta\tedificio sede\t1º andar\r\n\r\nColorida ; \\\\srv\\cor ; Edifício Sede ; 2º ANDAR ; ao lado  da copa\r\n"
	if n, pg := inclui(url.Values{"lista": {strings.ReplaceAll(boa, "Edifício Sede", "EDIFICIO SEDE")}}); n != 303 {
		t.Fatalf("%d %s", n, pg)
	}
	if n, _ := inclui(url.Values{"nome": {"Do; hall"}, "caminho": {`\\srv\hall`}, "predio": {"EDIFICIO SEDE"}}); n != 303 {
		t.Errorf("uma só: %d", n)
	}
	if n, _ := inclui(url.Values{"nome": {""}}); n != 422 {
		t.Errorf("vazia: %d", n)
	}
	agente := func(caminho string, saida any) {
		t.Helper()
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
		if r := envia(h, "POST", caminho, cred, b); r.Code != 200 || json.Unmarshal(r.Body.Bytes(), saida) != nil {
			t.Fatalf("%s: %d %s", caminho, r.Code, r.Body)
		}
	}
	var l protocol.SelfServicePrinters
	agente(protocol.SelfServicePrintersPath, &l)
	var s []string
	for _, p := range l.Printers {
		s = append(s, p.Name+"|"+p.Near)
	}
	if got := strings.Join(s, " "); got != "Colorida|andar Do, hall|predio Preta do térreo|predio Outra|" {
		t.Errorf("%s", got)
	}
	if l.Printers[0].Path != `\\srv\cor` || l.Printers[0].Note != "ao lado da copa" || !strings.HasSuffix(l.Printers[0].Place, " · 2º ANDAR") {
		t.Errorf("%+v", l.Printers[0])
	}
	var c protocol.SelfServiceCatalog
	if agente(protocol.SelfServiceCatalogPath, &c); c.Printers != 4 {
		t.Errorf("na loja: %d", c.Printers)
	}
	pedeAjuda(t, h, cred, contaAna, "impressora", "não imprime")
	if pg := pagina(h, "GET", "/painel/atendimento/1", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, `Colorida (\\srv\cor), Do, hall (\\srv\hall)`) || strings.Contains(pg, `Outra (\\srv\outra)`) {
		t.Error("quem atende vê as de perto")
	}
	if pg := pagina(h, "GET", pag+"?q=COPA", sessaoTeste, nil).Body.String(); !strings.Contains(pg, "Colorida") || strings.Contains(pg, "Outra") || strings.Contains(pg, "/incluir") {
		t.Error("a leitura busca, e não muda")
	}
	todas, _ := st.Printers(ctx)
	for _, p := range todas {
		pagina(h, "POST", pag+"/"+itoa(p.ID)+"/apagar", sessaoAdmin, nil)
	}
	if n, _ := st.PrinterCount(ctx, "windows"); n != 0 {
		t.Errorf("sobraram %d", n)
	}
	if csv := pagina(h, "GET", "/painel/configuracao/auditoria.csv?acao=impressora.cadastro", sessaoAdmin, nil).Body.String(); !strings.Contains(csv, "3 impressoras") || strings.Count(csv, ";apagada;") != 4 {
		t.Errorf("auditoria: %s", csv)
	}
}

// A do Linux entra pelo endereço, completado, e só o Linux a vê; quem lê a lista sabe para qual sistema é cada uma.
func TestImpressorasDoLinux(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))...)
	const pag = "/painel/atendimento/impressoras"
	lista := "Colorida; \\\\srv\\cor\nColorida; IPP://Copa.Exemplo.local\nPreta; ipps://192.0.2.11:631/ipp/print/;;;perto da porta"
	if r := pagina(h, "POST", pag+"/incluir", sessaoAdmin, url.Values{"lista": {lista}}); r.Code != 303 {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	pg := pagina(h, "GET", pag, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"<code>ipp://copa.exemplo.local/ipp/print</code></td><td>Linux</td>", "<code>ipps://192.0.2.11:631/ipp/print</code></td><td>Linux</td>", "<code>\\\\srv\\cor</code></td><td>Windows</td>"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("a página não traz %q", quer)
		}
	}
	if pg := pagina(h, "GET", pag+"?q=linux", sessaoAdmin, nil).Body.String(); strings.Contains(pg, `\\srv\cor</code>`) || !strings.Contains(pg, "copa.exemplo.local") {
		t.Error("buscar pelo sistema")
	}
	if r := pagina(h, "POST", pag+"/incluir", sessaoAdmin, url.Values{"nome": {"Copa"}, "caminho": {"ipp://ana:senha@192.0.2.10/x"}}); r.Code != 422 || !strings.Contains(r.Body.String(), "(Linux)") {
		t.Errorf("com senha no endereço: %d", r.Code)
	}
	loja := func(cred string) int {
		t.Helper()
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
		r := envia(h, "POST", protocol.SelfServiceCatalogPath, cred, b)
		var c protocol.SelfServiceCatalog
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &c) != nil {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		return c.Printers
	}
	if n := loja(credencialDe(t, st, maqWin)); n != 1 {
		t.Errorf("no Windows: %d", n)
	}
	cred := credencialDe(t, st, maqLinuxImpressora)
	_, _ = st.CheckInAll(ctx, maqLinuxImpressora, store.Checkin{AgentVersion: "v1", InventoryHash: "nl", At: time.Now().UTC(),
		State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Linux: &protocol.LinuxState{Desktop: "GNOME"}}})
	if n := loja(cred); n != 2 {
		t.Errorf("no Linux: %d", n)
	}
}

const maqLinuxImpressora = "3f0e9f0a-0001-4000-8000-0000000000aa"
