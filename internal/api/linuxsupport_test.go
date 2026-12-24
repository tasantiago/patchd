package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A conta de suporte dos computadores com Linux: o quadro da página, o pedido a todos os que faltam, o job com a conta e sem a senha de
// antes, e a tela que revela dizendo como usá-la na sessão da pessoa.
func TestContaDeSuporteDosLinux(t *testing.T) {
	ctx := context.Background()
	_, chave, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	par := parametrosFixos{api.LocalAdminMacKey: "macsup"} // a dos Macs não vale aqui
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: time.Now(), Machines: []protocol.ComplianceStatus{{MachineID: idLinux(1), State: "em_dia", LastSeenAt: time.Now()}}}}
	h, st, log := ambientePaginas(t, api.WithJobKey(chave), api.WithBIOSEscrow(guarda), api.WithSettings(par), api.WithCompliance(src))
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	quadro := func(sessao string) string {
		_, b, _ := strings.Cut(pagina(h, "GET", "/painel/linux", sessao, nil).Body.String(), `id="conta-de-suporte"`)
		b, _, _ = strings.Cut(b, `id="programas"`)
		return b
	}
	assumir := func() url.Values {
		t.Helper()
		r := pagina(h, "POST", "/painel/linux/conta-de-suporte", sessaoAdmin, nil)
		u, _ := url.Parse(local(r))
		if r.Code != http.StatusSeeOther || u.Path != "/painel/linux" || u.Fragment != "conta-de-suporte" {
			t.Fatalf("%d %s", r.Code, local(r))
		}
		return u.Query()
	}
	if quadro(sessaoAdmin) != "" {
		t.Error("sem nenhum Linux, o quadro não tem o que dizer")
	}
	for i, c := range []struct {
		familia string
		caps    []string
	}{{"linux", []string{protocol.CapabilityLocalAdminLinux}}, {"linux", []string{protocol.CapabilityLocalAdminLinux}}, {"linux", nil}, {"darwin", []string{protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver}}} {
		id := idLinux(i + 1)
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: c.familia, Name: map[string]string{"linux": "Ubuntu", "darwin": "macOS"}[c.familia], Version: "24.04", Hostname: "note-" + id[len(id)-1:]}})
		if _, err := st.CheckInAll(ctx, id, store.Checkin{Capabilities: c.caps, At: time.Now(), State: &protocol.MachineState{CollectedAt: time.Now(), BoxKey: machinebox.EncodePublic(pub)}}); err != nil {
			t.Fatal(err)
		}
	}
	if b := quadro(sessaoAdmin); !strings.Contains(b, "Escolha a conta em") || strings.Contains(b, "<form") {
		t.Errorf("sem a conta escolhida: %s", b)
	}
	if e := assumir().Get("suporte-erro"); !strings.Contains(e, "escolha antes a conta de suporte dos computadores com Linux") {
		t.Errorf("sem a conta escolhida: %q", e)
	}
	maq := "/painel/maquinas/" + idLinux(1)
	aba := func() string { return pagina(h, "GET", maq+"?aba=seguranca", sessaoAdmin, nil).Body.String() }
	if b := aba(); !strings.Contains(b, "Ainda não dá para trocar por aqui: escolha antes a conta de suporte dos computadores com Linux") {
		t.Error("a página do computador não diz o que falta")
	}

	par[api.LocalAdminLinuxKey] = "nobody" // só pelo .env: a tela confere
	if e := assumir().Get("suporte-erro"); e == "" {
		t.Error("aceitou uma conta do sistema")
	}
	par[api.LocalAdminLinuxKey] = "suporte"
	if b := quadro(sessaoAdmin); !strings.Contains(b, "suporte · com a senha na guarda: 0 · sem ela: 2") || !strings.Contains(b, "Cuidar da conta nos 2 que faltam") || !strings.Contains(b, "ela é criada, administradora") {
		t.Errorf("o quadro: %s", b)
	}
	for _, s := range []string{sessaoTeste, sessaoN1} {
		if b := quadro(s); b != "" {
			t.Errorf("quem não é administrador vê o quadro: %s", b)
		}
		if r := pagina(h, "POST", "/painel/linux/conta-de-suporte", s, nil); r.Code != http.StatusForbidden {
			t.Errorf("quem não é administrador pede: %d", r.Code)
		}
	}
	if b := aba(); !strings.Contains(b, "Cuidar da conta suporte neste computador") || strings.Contains(b, `name="senha"`) {
		t.Error("o botão do computador não diz o que faz, ou pede a senha de hoje, que o Linux não usa")
	}
	if v := assumir(); v.Get("assumidos") != "2" || v.Get("recusados") != "0" {
		t.Fatalf("pedir a todos: %v", v)
	}
	if l, _ := st.LocalAdminPasswords(ctx, idLinux(4)); len(l) != 0 {
		t.Error("o pedido do Linux chegou ao Mac")
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "admin_local.assumir_lote"}); len(ev) != 1 || ev[0].Target != "suporte" || ev[0].Detail != "2 computador(es) com Linux" {
		t.Errorf("trilha: %+v", ev)
	}
	b := pagina(h, "GET", "/painel/linux?assumidos=2&recusados=1", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Troca pedida em 2 computadores. Cada um a faz no próximo contato. 1 ficou de fora: veja a aba Segurança dele.") || !strings.Contains(b, "com a senha na guarda: 2 · sem ela: 0") {
		t.Error("o resultado não aparece")
	}

	// O que vai ao computador: a conta e a senha nova, fechada. A de antes, nunca.
	ler := func() (store.LocalAdminPassword, jobs.LocalAdminParams, string) {
		t.Helper()
		l, _ := st.LocalAdminPasswords(ctx, idLinux(1))
		j, _, _ := st.JobForMachine(ctx, idLinux(1), l[0].JobID)
		var job jobs.Job
		_ = json.Unmarshal([]byte(j.Payload), &job)
		p, err := jobs.ParseLocalAdminParams(job.Params)
		if err != nil {
			t.Fatal(err)
		}
		env, _ := p.Sealed()
		pw, err := machinebox.Open(caixa, adminpw.PurposeMachine, env)
		if err != nil || strings.Contains(j.Payload, string(pw)) {
			t.Fatalf("o computador não abre, ou a senha está legível: %v", err)
		}
		return l[0], p, string(pw)
	}
	g, p, um := ler()
	if g.Account != "suporte" || p.Account != "suporte" || len(p.Old) != 0 {
		t.Errorf("a primeira: %+v %+v", g, p)
	}
	if ok, err := st.SettleLocalAdmin(ctx, g.ID, g.JobID, store.BIOSActive, "conta suporte criada, administradora", time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r := pagina(h, "POST", maq+"/admin-local/trocar", sessaoAdmin, nil)
	if strings.Contains(local(r), "erro") {
		t.Fatal(local(r))
	}
	if g, p, _ = ler(); len(p.Old) != 0 {
		t.Error("a segunda leva a senha de antes, que o Linux não usa")
	}
	rev := pagina(h, "POST", maq+"/admin-local/1/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}}).Body.String()
	if !strings.Contains(rev, um) || !strings.Contains(rev, "<code>su - suporte</code> e depois <code>sudo</code>") || strings.Contains(rev, "antes do nome") {
		t.Errorf("revelar: %s", rev)
	}

	// Trocada a conta para o root: ela começa do zero, e a de antes continua à mão.
	_, _ = st.SettleLocalAdmin(ctx, g.ID, g.JobID, store.BIOSActive, "senha de suporte trocada", time.Now())
	par[api.LocalAdminLinuxKey] = "root"
	if b := quadro(sessaoAdmin); !strings.Contains(b, "root · com a senha na guarda: 0 · sem ela: 2") || strings.Contains(b, "ela é criada") {
		t.Errorf("com o root: %s", b)
	}
	if b := aba(); !strings.Contains(b, "vale agora, na conta suporte") {
		t.Error("o quadro não diz de que conta é a senha guardada")
	}
	if r := pagina(h, "POST", maq+"/admin-local/trocar", sessaoAdmin, nil); strings.Contains(local(r), "erro") {
		t.Fatal(local(r))
	}
	_, p, raiz := ler()
	if p.Account != "root" || strings.Contains(log.String(), raiz) || strings.Contains(log.String(), um) {
		t.Errorf("o root: %q, ou a senha foi para o log", p.Account)
	}
}
