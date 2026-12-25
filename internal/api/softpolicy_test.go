package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func inventarioCom(t *testing.T, h http.Handler, cred, hash string, sw ...protocol.Software) {
	t.Helper()
	relogioAnda() // o que sumiu é o que este inventário não viu de novo
	b, _ := json.Marshal(protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, Hash: fmt.Sprintf("sha256:%064x", sha256.Sum256([]byte(hash))), CollectedAt: time.Now().UTC(),
		OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "NB-<01>"}, Software: sw})
	if r := envia(h, "POST", "/api/v1/agent/inventory", cred, b); r.Code != http.StatusCreated {
		t.Fatalf("inventário: %d %s", r.Code, r.Body)
	}
}

// Do inventário à remoção: a prévia, a lista, o que apareceu depois, a exceção, a remoção só do
// que pode sair e com a contagem que o admin viu, a aba da máquina, o CSV e a trilha.
func TestProgramasNaoAutorizados(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	any := protocol.Software{Name: "AnyDesk <8>", Version: "8.0", Publisher: "Exemplo", Scope: "machine", Uninstall: protocol.UninstallMSI, ProductCode: "{11111111-2222-3333-4444-555555555555}", Source: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{11111111-2222-3333-4444-555555555555}`}
	tv := protocol.Software{Name: "TeamViewer", Version: "15", Scope: "user", Source: "hku:tv"}
	inventarioCom(t, h, cred, "i1", any, protocol.Software{Name: "Editor", Scope: "machine", Source: "hklm:editor"})
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityUninstall})

	const pag = "/painel/inventario/nao-autorizados"
	ver := func(u, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	faz := func(u, sessao string, f url.Values) (int, string) {
		r := pagina(h, "POST", pag+u, sessao, f)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if b := ver(pag, sessaoAdmin); !strings.Contains(b, "A lista está vazia") || !strings.Contains(b, "Acesso remoto de fora") {
		t.Error("vazia")
	}
	if b := ver(pag, sessaoTeste); strings.Contains(b, `id="incluir"`) {
		t.Error("a leitura não inclui")
	}
	if b := ver(pag+"?nome=AnyDesk&motivo=golpe", sessaoAdmin); !strings.Contains(b, "Conferir antes") || !strings.Contains(b, "AnyDesk &lt;8&gt;") {
		t.Error("prévia")
	}
	if b := ver(pag+"?nome=a", sessaoAdmin); !strings.Contains(b, "pelo menos 3 letras") {
		t.Error("nome curto")
	}
	if b := ver(pag+"?grupo=remoto", sessaoAdmin); strings.Count(b, `name="nome" value=`) < 10 {
		t.Error("grupo de sugestões")
	}
	if c, _ := faz("/incluir", sessaoTeste, url.Values{"nome": {"AnyDesk"}}); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	// Um nome ruim no meio: nenhum entra.
	if _, loc := faz("/incluir", sessaoAdmin, url.Values{"nome": {"AnyDesk", "x"}}); !strings.Contains(loc, "erro=") {
		t.Error(loc)
	}
	if l, _ := st.SoftwareRules(ctx); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	if _, loc := faz("/incluir", sessaoAdmin, url.Values{"nome": {"AnyDesk", "TeamViewer*"}, "motivo": {"golpe <x>"}}); !strings.Contains(loc, "n=2") {
		t.Fatal(loc)
	}
	if _, loc := faz("/incluir", sessaoAdmin, url.Values{"nome": {"anydesk"}}); !strings.Contains(loc, "já tem") {
		t.Error(loc)
	}
	regras, _ := st.SoftwareRules(ctx)
	r1 := "/" + strconv.FormatInt(regras[0].ID, 10)
	// O que já estava lá não é novidade; o que aparece depois, sim.
	if l, _ := st.SoftwareFindings(ctx, store.SoftwareFindingFilter{}); len(l) != 1 || !l[0].AtRule {
		t.Fatalf("na regra nova: %+v", l)
	}
	inventarioCom(t, h, cred, "i2", any, tv)
	if l, _ := st.SoftwareFindings(ctx, store.SoftwareFindingFilter{Since: time.Now().Add(-time.Hour)}); len(l) != 1 || l[0].Software.Name != "TeamViewer" {
		t.Fatalf("apareceu: %+v", l)
	}
	b := ver(pag, sessaoAdmin)
	for _, quer := range []string{"NB-&lt;01&gt;", "AnyDesk &lt;8&gt;", ">novo<", "pode sair pelo patchd", "instalação por usuário", "golpe &lt;x&gt;"} {
		if !strings.Contains(b, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if b := ver("/painel/maquinas/"+maqWin+"?aba=software", sessaoTeste); !strings.Contains(b, "Programas não autorizados aqui") || !strings.Contains(b, "golpe &lt;x&gt;") || strings.Contains(b, "Remover ou autorizar") {
		t.Error("aba da máquina")
	}
	if c := ver(pag+".csv?regra="+r1[1:], sessaoTeste); !strings.Contains(c, "visto_desde_utc") || strings.Count(strings.TrimSpace(c), "\n") != 1 {
		t.Errorf("CSV: %s", c)
	}
	if b := ver(pag+"?regra="+r1[1:], sessaoAdmin); !strings.Contains(b, "podem sair agora (1)") || strings.Contains(b, "TeamViewer</b>") {
		t.Error("página da regra")
	}
	if r := pagina(h, "GET", pag+"?regra=9999", sessaoAdmin, nil); r.Code != http.StatusSeeOther {
		t.Errorf("regra inexistente: %d", r.Code)
	}
	// A exceção tira da conta e da remoção.
	if _, loc := faz(r1+"/autorizar", sessaoAdmin, url.Values{"maquina": {maqWin}, "valor": {"sim"}}); !strings.Contains(loc, "feito=autorizar") {
		t.Error(loc)
	}
	if _, loc := faz(r1+"/remover", sessaoAdmin, url.Values{"modo": {"todas"}, "n": {"1"}}); !strings.Contains(loc, "a lista mudou") {
		t.Error(loc)
	}
	faz(r1+"/autorizar", sessaoAdmin, url.Values{"maquina": {maqWin}, "valor": {"nao"}})
	if _, loc := faz(r1+"/remover", sessaoAdmin, url.Values{"modo": {"marcadas"}, "e": {"outra|1"}}); !strings.Contains(loc, "nenhum programa marcado") {
		t.Error(loc)
	}
	if _, loc := faz(r1+"/remover", sessaoAdmin, url.Values{"modo": {"todas"}, "n": {"1"}}); !strings.Contains(loc, "feito=remover") || !strings.Contains(loc, "n=1") {
		t.Fatal(loc)
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	if len(l) != 1 || l[0].Type != jobs.TypeUninstall {
		t.Fatalf("jobs: %+v", l)
	}
	if b := ver(pag+"?regra="+r1[1:], sessaoAdmin); !strings.Contains(b, "remoção já pedida") {
		t.Error("em aberto")
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Limit: 50})
	trilha := map[string]int{}
	for _, e := range ev {
		trilha[e.Action]++
	}
	if trilha["programa.regra_incluir"] != 2 || trilha["programa.excecao"] != 2 || trilha["programa.remover_nao_autorizado"] != 1 {
		t.Errorf("trilha: %v", trilha)
	}
	// Saiu da máquina: some. Tirar a regra leva o resto.
	inventarioCom(t, h, cred, "i3", tv)
	if l, _ := st.SoftwareFindings(ctx, store.SoftwareFindingFilter{}); len(l) != 1 {
		t.Errorf("saiu: %+v", l)
	}
	if _, loc := faz("/"+strconv.FormatInt(regras[1].ID, 10)+"/tirar", sessaoAdmin, nil); !strings.Contains(loc, "feito=tirar") {
		t.Error(loc)
	}
	if _, loc := faz("/9999/tirar", sessaoAdmin, nil); !strings.Contains(loc, "não está mais") {
		t.Error(loc)
	}
	if c, _ := faz("/x/tirar", sessaoAdmin, nil); c != http.StatusNotFound {
		t.Errorf("ID ruim: %d", c)
	}
}

// No robô, o detalhe da máquina diz o que ela tem e não devia.
func TestProgramasNaoAutorizadosNoRobo(t *testing.T) {
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	inventarioCom(t, r.h, cred, "i1", protocol.Software{Name: "AnyDesk", Source: "x"})
	if s := tgTexto(r.diz(t, "/maquina 92fc3b93")); strings.Contains(s, "Não autorizado") {
		t.Error("sem regra")
	}
	pagina(r.h, "POST", "/painel/inventario/nao-autorizados/incluir", sessaoAdmin, url.Values{"nome": {"AnyDesk"}})
	if s := tgTexto(r.diz(t, "/maquina 92fc3b93")); !strings.Contains(s, "⛔ Não autorizado: AnyDesk") {
		t.Errorf("%s", s)
	}
}
