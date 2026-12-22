package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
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
