package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestCompararComputadores(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t)
	poe := func(id, nome, pessoa string, sw ...protocol.Software) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id + nome, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: nome}, Hardware: &protocol.Hardware{Model: "Mesa 1"}, Software: sw}); err != nil {
			t.Fatal(err)
		}
		_ = st.SaveHostState(ctx, id, &protocol.MachineState{Users: []protocol.LoggedUser{{Account: `EXEMPLO\` + pessoa, DisplayName: pessoa, Session: protocol.SessionConsole, Active: true}}}, "192.0.2.1")
	}
	poe(maqWin, "SALA-01", "Conceição", protocol.Software{Name: "Editor <x>", Version: "2.0"}, protocol.Software{Name: "Igual", Version: "1"})
	poe(maqDiag, "SALA-02", "Bia", protocol.Software{Name: "Editor <x>", Version: "2.1"}, protocol.Software{Name: "Igual", Version: "1"})
	const pag = "/painel/comparar"
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	if b := ver("/painel/maquinas/" + maqWin); !strings.Contains(b, pag+"?a="+maqWin) {
		t.Error("sem o botão na página do computador")
	}
	par := pag + "?" + url.Values{"a": {maqWin}, "b": {maqDiag}}.Encode()
	if b := ver(pag + "?q=conceicao"); !strings.Contains(b, `href="`+pag+"?a="+maqWin+`"`) {
		t.Error("procurar o primeiro pela pessoa, sem acento")
	}
	if b := ver(pag + "?a=" + maqWin); !strings.Contains(b, "Os mais parecidos") || !strings.Contains(b, strings.ReplaceAll(par, "&", "&amp;")) {
		t.Errorf("sugestões:\n%s", b)
	}
	if b := ver(pag + "?a=" + maqWin + "&q=sala"); strings.Contains(b, "b="+maqWin) || !strings.Contains(b, "b="+maqDiag) {
		t.Error("ele mesmo não é opção")
	}
	b := ver(par)
	if !strings.Contains(b, "<td>Editor &lt;x&gt;</td><td>2.0</td><td>2.1</td>") || strings.Contains(b, "<td>Igual</td>") || strings.Contains(b, "sistemas diferentes") {
		t.Errorf("diferenças:\n%s", b)
	}
	if b := ver(pag + "?a=" + maqWin + "&b=" + maqWin); !strings.Contains(b, "Comparar com qual?") {
		t.Error("com ele mesmo, escolhe de novo")
	}
	for _, u := range []string{"?a=nao-existe", "?a=" + maqWin + "&b=nao-existe"} {
		if r := pagina(h, "GET", pag+u, sessaoTeste, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", u, r.Code)
		}
	}
}
