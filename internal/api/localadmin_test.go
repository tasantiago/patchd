package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

var reSenhaLocal = regexp.MustCompile(`<pre class="comando">([^<]+)</pre>`)

// Guardar antes de mandar, só o computador abrir, revelar com motivo e auditoria, e trocar depois.
func TestSenhaDoAdministradorLocal(t *testing.T) {
	ctx := context.Background()
	_, chaveJobs, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	par := parametrosFixos{api.LocalAdminKey: "0"}
	h, st, log := ambientePaginas(t, api.WithJobKey(chaveJobs), api.WithBIOSEscrow(guarda), api.WithSettings(par))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	maq := "/painel/maquinas/" + maqWin
	contata := func(caps ...string) {
		t.Helper()
		s := estadoFora("fulano")
		s.BoxKey = machinebox.EncodePublic(caixaPub)
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: append(caps, protocol.CapabilityJobs), State: s})
		if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
	}
	manda := func(sessao, onde string, f url.Values) (int, string, string) {
		r := pagina(h, "POST", maq+"/admin-local/"+onde, sessao, f)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc, r.Body.String()
	}
	aba := func(s string) string { return pagina(h, "GET", maq+"?aba=seguranca", s, nil).Body.String() }
	guardadas := func() []store.LocalAdminPassword { l, _ := st.LocalAdminPasswords(ctx, maqWin); return l }
	contata()
	if _, loc, _ := manda(sessaoAdmin, "trocar", nil); !strings.Contains(loc, "não troca a senha") || len(guardadas()) != 0 {
		t.Errorf("sem a capacidade: %s", loc)
	}
	contata(protocol.CapabilityLocalAdmin)
	if c, _, _ := manda(sessaoTeste, "trocar", nil); c != http.StatusForbidden {
		t.Errorf("leitura trocou: %d", c)
	}
	if _, loc, _ := manda(sessaoAdmin, "trocar", nil); strings.Contains(loc, "erro") {
		t.Fatal(loc)
	}
	if _, loc, _ := manda(sessaoAdmin, "trocar", nil); !strings.Contains(loc, "em andamento") {
		t.Errorf("duas trocas: %s", loc)
	}
	g := guardadas()[0]
	pw, err := adminpw.Open(guarda, maqWin, g.Escrow)
	if err != nil {
		t.Fatal(err)
	}
	j, _, _ := st.JobForMachine(ctx, maqWin, g.JobID)
	var job jobs.Job
	_ = json.Unmarshal([]byte(j.Payload), &job)
	p, err := jobs.ParseLocalAdminParams(job.Params)
	if err != nil || strings.Contains(j.Payload, pw) {
		t.Fatalf("job: %v, senha legível: %v", err, strings.Contains(j.Payload, pw))
	}
	env, _ := p.Sealed()
	if got, err := machinebox.Open(caixa, adminpw.PurposeMachine, env); err != nil || string(got) != pw {
		t.Fatalf("o computador não abre a senha guardada: %v", err)
	}
	contata(protocol.CapabilityLocalAdmin)
	mandaResultado(t, h, cred, g.JobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "senha de Administrador trocada", FinishedAt: time.Now()})
	if g = guardadas()[0]; g.State != store.BIOSActive {
		t.Fatalf("%+v", g)
	}
	if b := aba(sessaoAdmin); !strings.Contains(b, "vale agora") || strings.Contains(b, pw) {
		t.Error("o quadro não mostra a que vale, ou mostra a senha")
	}
	if strings.Contains(aba(sessaoTeste), "/revelar") {
		t.Error("a leitura vê o botão de revelar")
	}
	revelar := "1/revelar"
	if _, loc, b := manda(sessaoAdmin, revelar, url.Values{"motivo": {"x"}}); !strings.Contains(loc, "informe o motivo") || strings.Contains(b, pw) {
		t.Errorf("sem motivo: %s", loc)
	}
	if c, _, b := manda(sessaoTeste, revelar, url.Values{"motivo": {"chamado 1234 do suporte"}}); c != http.StatusForbidden || strings.Contains(b, pw) {
		t.Errorf("leitura revelou: %d", c)
	}
	c, _, b := manda(sessaoAdmin, revelar, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if m := reSenhaLocal.FindStringSubmatch(b); c != http.StatusOK || m == nil || m[1] != pw {
		t.Fatalf("revelar: %d %v", c, m)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "admin_local.revelar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "chamado 1234") || strings.Contains(ev[0].Detail, pw) {
		t.Errorf("trilha: %+v", ev)
	}
	if strings.Contains(log.String(), pw) {
		t.Error("a senha foi para o log")
	}
	// Um envelope trocado no banco não abre.
	outra, _, _ := st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: maqWin, Escrow: g.Escrow, EscrowKeyID: "ffffffffffff", CreatedAt: time.Now(), CreatedBy: "x"})
	if _, loc, _ := manda(sessaoAdmin, "2/revelar", url.Values{"motivo": {"chamado 1234 do suporte"}}); outra != 2 || !strings.Contains(loc, "uma chave que o servidor não tem") {
		t.Errorf("outra chave: %d %s", outra, loc)
	}
}

// Num Mac, a conta é a que a TI escolheu; o job a diz e leva a senha de antes, fechada, porque sem ela o macOS não troca a de
// uma conta que abre o disco.
func TestSenhaDaContaDeSuporteDoMac(t *testing.T) {
	ctx := context.Background()
	_, chaveJobs, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	par := parametrosFixos{api.LocalAdminKey: "0"}
	opts := []api.Option{api.WithJobKey(chaveJobs), api.WithBIOSEscrow(guarda), api.WithSettings(par)}
	h, st, log := ambientePaginas(t, opts...)
	cred := credencialDe(t, st, maqWin)
	maq := "/painel/maquinas/" + maqWin
	contata := func() {
		t.Helper()
		s := estadoFora("ana.souza")
		s.BoxKey = machinebox.EncodePublic(caixaPub)
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityLocalAdminMac}, State: s})
		if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
	}
	trocar := func() string {
		l, _ := url.QueryUnescape(local(pagina(h, "POST", maq+"/admin-local/trocar", sessaoAdmin, nil)))
		return l
	}
	aba := func() string { return pagina(h, "GET", maq+"?aba=seguranca", sessaoAdmin, nil).Body.String() }
	guardadas := func() []store.LocalAdminPassword { l, _ := st.LocalAdminPasswords(ctx, maqWin); return l }
	senha := func(g store.LocalAdminPassword) string {
		t.Helper()
		pw, err := adminpw.Open(guarda, maqWin, g.Escrow)
		if err != nil {
			t.Fatal(err)
		}
		return pw
	}
	// params: o que o Mac recebe, com as senhas de antes já abertas.
	params := func(g store.LocalAdminPassword) (jobs.LocalAdminParams, []string) {
		t.Helper()
		j, _, _ := st.JobForMachine(ctx, maqWin, g.JobID)
		var job jobs.Job
		_ = json.Unmarshal([]byte(j.Payload), &job)
		p, err := jobs.ParseLocalAdminParams(job.Params)
		if err != nil {
			t.Fatal(err)
		}
		envelopes, err := p.SealedOld()
		if err != nil {
			t.Fatal(err)
		}
		var antes []string
		for _, e := range envelopes {
			pw, err := machinebox.Open(caixa, adminpw.PurposeMachine, e)
			if err != nil {
				t.Fatal(err)
			}
			antes = append(antes, string(pw))
		}
		if strings.Contains(j.Payload, senha(g)) {
			t.Error("a senha está legível no job")
		}
		return p, antes
	}
	contata()
	if l := trocar(); !strings.Contains(l, "escolha antes a conta de suporte dos Macs") || len(guardadas()) != 0 {
		t.Errorf("sem a conta escolhida: %s", l)
	}
	if b := aba(); !strings.Contains(b, "Ainda não dá para trocar por aqui: escolha antes a conta") || strings.Contains(b, "/admin-local/trocar") {
		t.Error("sem a conta, o quadro oferece a troca")
	}
	par[api.LocalAdminMacKey] = "Ana Souza" // só pelo .env: a tela confere
	if l := trocar(); !strings.Contains(l, "escolha antes") {
		t.Errorf("conta inválida: %s", l)
	}
	par[api.LocalAdminMacKey] = "suporte"
	if b := aba(); !strings.Contains(b, "Cuidar da conta suporte neste Mac") || !strings.Contains(b, "é criada como administradora") {
		t.Error("o botão não diz o que faz")
	}
	if l := trocar(); strings.Contains(l, "erro") {
		t.Fatal(l)
	}
	um := guardadas()[0]
	if p, antes := params(um); um.Account != "suporte" || p.Account != "suporte" || len(antes) != 0 {
		t.Errorf("a primeira: %+v %q", um, antes)
	}
	mandaResultado(t, h, cred, um.JobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "conta suporte criada", FinishedAt: time.Now()})
	contata()

	// A segunda leva a de antes. Sem confirmação, a terceira leva as duas, a mais nova primeiro.
	if l := trocar(); strings.Contains(l, "erro") {
		t.Fatal(l)
	}
	dois := guardadas()[0]
	if _, antes := params(dois); len(antes) != 1 || antes[0] != senha(um) {
		t.Errorf("a segunda não leva a de antes: %q", antes)
	}
	if ok, err := st.SettleLocalAdmin(ctx, dois.ID, dois.JobID, store.BIOSUncertain, "sem resposta", time.Now()); !ok || err != nil {
		t.Fatal(err)
	}
	if l := trocar(); strings.Contains(l, "erro") {
		t.Fatal(l)
	}
	tres := guardadas()[0]
	if _, antes := params(tres); len(antes) != 2 || antes[0] != senha(dois) || antes[1] != senha(um) {
		t.Errorf("a terceira: %q", antes)
	}
	mandaResultado(t, h, cred, tres.JobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "senha de suporte trocada", FinishedAt: time.Now()})

	// A tela mostra a conta, sem o jeito de entrar do Windows.
	r := pagina(h, "POST", maq+"/admin-local/3/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if b := r.Body.String(); !strings.Contains(b, "<code>suporte</code>") || strings.Contains(b, "antes do nome") || !strings.Contains(b, senha(tres)) {
		t.Errorf("revelar: %s", b)
	}
	// O Mac não tem a Tela remota: a troca em 5 minutos vem escolhida na página dele. A hora mais cedo vale, e a senha é trocada nela.
	if b := aba(); !strings.Contains(b, `<option value="5m" selected>`) {
		t.Error("no Mac, os 5 minutos não vêm escolhidos")
	}
	if g := guardadas()[0]; g.RotateAt.Sub(*g.LastRevealedAt) != 8*time.Hour {
		t.Errorf("sem a escolha, a de sempre: %+v", g)
	}
	if l := local(pagina(h, "POST", maq+"/admin-local/3/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}, "prazo": {"nunca"}})); !strings.Contains(l, "erro") || guardadas()[0].Reveals != 1 {
		t.Errorf("prazo inventado: %s", l)
	}
	r = pagina(h, "POST", maq+"/admin-local/3/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}, "prazo": {"5m"}})
	marcada := *guardadas()[0].RotateAt
	if !strings.Contains(r.Body.String(), senha(tres)) || marcada.Sub(*guardadas()[0].LastRevealedAt) != 5*time.Minute {
		t.Errorf("5 minutos: %+v", guardadas()[0])
	}
	pagina(h, "POST", maq+"/admin-local/3/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}, "prazo": {"8h"}})
	if g := guardadas()[0]; !g.RotateAt.Equal(marcada) {
		t.Errorf("ver de novo adiou a troca: %v", g.RotateAt)
	}
	ev, _ := st.AuditEvents(t.Context(), store.AuditFilter{Action: "admin_local.revelar"})
	if len(ev) != 3 || !slices.ContainsFunc(ev, func(e store.AuditEvent) bool { return strings.Contains(e.Detail, "troca em 5 min") }) {
		t.Errorf("auditoria: %+v", ev)
	}
	if n, err := api.PassaReveladas(t.Context(), st, marcada, opts...); n != 1 || err != nil || guardadas()[0].Account != "suporte" {
		t.Fatalf("a troca na hora marcada: %d %v", n, err)
	}
	mandaResultado(t, h, cred, guardadas()[0].JobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "senha de suporte trocada", FinishedAt: time.Now()})

	// A TI troca de conta: a nova começa do zero, e a senha da outra continua à mão, com o nome dela.
	par[api.LocalAdminMacKey] = "ti"
	if b := aba(); !strings.Contains(b, "vale agora, na conta suporte") {
		t.Error("o quadro não diz de que conta é a senha guardada")
	}
	if l := trocar(); strings.Contains(l, "erro") {
		t.Fatal(l)
	}
	if p, antes := params(guardadas()[0]); p.Account != "ti" || len(antes) != 0 {
		t.Errorf("a conta nova: %s %q", p.Account, antes)
	}
	for _, g := range guardadas() {
		if strings.Contains(log.String(), senha(g)) {
			t.Error("a senha foi para o log")
		}
	}
}

// O agente reinstalado vira outro registro, e a mescla junta os dois: a senha guardada antes continua abrindo.
func TestSenhaLocalDepoisDaMescla(t *testing.T) {
	ctx := context.Background()
	_, chaveJobs, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	guardaPub, _ := machinebox.Public(guarda)
	h, st, _ := ambientePaginas(t, api.WithJobKey(chaveJobs), api.WithBIOSEscrow(guarda), api.WithSettings(parametrosFixos{api.LocalAdminKey: "0"}))
	for _, id := range []string{"aaaaaaaa-0001", "bbbbbbbb-0002", "cccccccc-0003"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", ID: "windows", Hostname: "pc"}}); err != nil {
			t.Fatal(err)
		}
	}
	pw := adminpw.Generate()
	env, err := adminpw.Seal(guardaPub, "aaaaaaaa-0001", pw)
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: "aaaaaaaa-0001", Escrow: env, EscrowKeyID: machinebox.KeyID(guardaPub), CreatedAt: time.Now(), CreatedBy: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SettleLocalAdmin(ctx, n, 0, store.BIOSActive, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"aaaaaaaa-0001", "bbbbbbbb-0002"}, {"bbbbbbbb-0002", "cccccccc-0003"}} { // reinstalado duas vezes
		if err := st.MergeMachines(ctx, m[0], m[1], "o mesmo equipamento, reinstalado", store.AuditEvent{Username: "ana", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	r := pagina(h, "POST", "/painel/maquinas/cccccccc-0003/admin-local/1/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if m := reSenhaLocal.FindStringSubmatch(r.Body.String()); m == nil || m[1] != pw {
		l, _ := url.QueryUnescape(local(r))
		t.Errorf("a senha se perdeu na mescla: %d %s", r.Code, l)
	}
	// O envelope de um computador que não foi incorporado continua sem abrir: alguém o trocou no banco.
	if _, err := st.SaveInventory(ctx, "dddddddd-0004", protocol.InventoryReport{SchemaVersion: 1, Hash: "d", OS: protocol.OSInfo{Family: "windows", ID: "windows", Hostname: "outro"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: "dddddddd-0004", Escrow: env, EscrowKeyID: machinebox.KeyID(guardaPub), CreatedAt: time.Now(), CreatedBy: "x"}); err != nil {
		t.Fatal(err)
	}
	r = pagina(h, "POST", "/painel/maquinas/dddddddd-0004/admin-local/2/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if l, _ := url.QueryUnescape(local(r)); strings.Contains(r.Body.String(), pw) || !strings.Contains(l, "não abre") {
		t.Errorf("abriu a senha de outro computador: %d %s", r.Code, l)
	}
}
