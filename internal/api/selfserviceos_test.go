package api_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// As atualizações do sistema pela Central do Linux: só as aprovadas em Patch, no mesmo job do painel, em nome de quem pediu; e o reinício, que
// no servidor continua com a TI.
func TestAtualizacoesDoLinuxPelaCentral(t *testing.T) {
	ctx := context.Background()
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	params := settings.New([]settings.Def{{Key: api.SelfServiceWindowsKey, Group: "Agentes", Label: "Sistema na Central", Default: "ligado",
		Check: func(v string) (string, error) { return v, nil }}}, func(string) (string, bool) { return "", false }, store.NewMemory(),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithCompliance(src), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithSettings(params))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	id := maq.MachineID
	agora, sim := time.Now().UTC(), true
	_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Family: "linux", ID: "ubuntu", Name: "Ubuntu", Version: "24.04", Arch: "amd64"}})
	ligou := agora.Add(-48 * time.Hour)
	_ = st.SaveScan(ctx, id, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora,
		Reboot: &protocol.RebootStatus{Pending: &sim, LastBoot: &ligou, Signals: []protocol.RebootSignal{{Source: "/run/reboot-required", Pending: true}}}})
	estado := func(l *protocol.LinuxState) {
		t.Helper()
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{Linux: l}, "192.0.2.10"); err != nil {
			t.Fatal(err)
		}
	}
	itens := []protocol.PendingItem{
		{ID: "curl", Installed: "8.5.0-2ubuntu10.6", FixedIn: "8.5.0-2ubuntu10.7", Packages: []string{"curl", "libcurl4t64"}},
		{ID: "firefox", Installed: "145.0", FixedIn: "146.0", Exploited: true, Packages: []string{"firefox"}},
		{ID: "openssl", Installed: "3.0.13-0ubuntu3.5", FixedIn: "3.0.13-0ubuntu3.6", Packages: []string{"openssl", "libssl3t64"}},
		{ID: "sem-correcao", Packages: []string{"x"}},
	}
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: id, State: "faltando", Pending: 4, LastSeenAt: agora, EvaluatedAt: agora}}}
	src.itens = map[string][]protocol.PendingItem{id: itens}
	user := protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`, Groups: []string{}}
	loja := func() protocol.SelfServiceCatalog {
		t.Helper()
		body, _ := json.Marshal(user)
		r := envia(h, "POST", protocol.SelfServiceCatalogPath, maq.Credential, body)
		if r.Code != http.StatusOK {
			t.Fatalf("loja: %d %s", r.Code, r.Body)
		}
		var c protocol.SelfServiceCatalog
		_ = json.Unmarshal(r.Body.Bytes(), &c)
		return c
	}
	pede := func(req protocol.SelfServiceRequest) protocol.SelfServiceResponse {
		t.Helper()
		req.SelfServiceUser = user
		body, _ := json.Marshal(req)
		r := envia(h, "POST", protocol.SelfServiceRequestPath, maq.Credential, body)
		if r.Code != http.StatusOK {
			t.Fatalf("pedido: %d %s", r.Code, r.Body)
		}
		var resp protocol.SelfServiceResponse
		_ = json.Unmarshal(r.Body.Bytes(), &resp)
		return resp
	}
	sistema := protocol.SelfServiceRequest{Action: protocol.SelfServiceOS}

	// 1. Um servidor, ou um agente que ainda não diz se há área de trabalho: atualizar e reiniciar ficam com a TI.
	for nome, l := range map[string]*protocol.LinuxState{"servidor": {SupportEnd: "2029-05-31"}, "agente antigo": nil} {
		estado(l)
		if c := loja(); c.OS != nil || c.Reboot != nil {
			t.Fatalf("%s: %+v %+v", nome, c.OS, c.Reboot)
		}
		if r := pede(sistema); r.Status != protocol.SelfServiceRefused {
			t.Fatalf("%s: %+v", nome, r)
		}
		if r := pede(protocol.SelfServiceRequest{Action: protocol.SelfServiceReboot}); r.Status != protocol.SelfServiceRefused {
			t.Fatalf("%s, o reinício: %+v", nome, r)
		}
	}

	// 2. Com área de trabalho e nada aprovado: três esperam a TI (a sem correção não conta).
	estado(&protocol.LinuxState{Desktop: "GNOME"})
	c := loja()
	if c.OS == nil || c.OS.Total != 0 || c.OS.Waiting != 3 || c.OS.ScanAt == nil {
		t.Fatalf("sem aprovação: %+v", c.OS)
	}
	if c.Reboot == nil || !c.Reboot.Allowed || c.Reboot.Pending == nil || !*c.Reboot.Pending || len(c.Reboot.Reasons) != 1 {
		t.Fatalf("o reinício pendente: %+v", c.Reboot)
	}
	if r := pede(sistema); r.Status != protocol.SelfServiceRefused {
		t.Fatalf("pedido sem aprovação: %+v", r)
	}

	// 3. Duas aprovadas: a explorada na frente.
	for _, it := range itens[:2] {
		_, _ = st.ApprovePatch(ctx, store.PatchApproval{Item: it.ID, FixedIn: it.FixedIn, ApprovedBy: "rui.lima", ApprovedAt: agora})
	}
	c = loja()
	if c.OS.Total != 2 || c.OS.Waiting != 1 || len(c.OS.Updates) != 2 || c.OS.Updates[0] != (protocol.SelfServiceOSUpdate{Name: "firefox", Installed: "145.0", Target: "146.0", Exploited: true}) {
		t.Fatalf("aprovadas: %+v", c.OS)
	}
	for nome, ruim := range map[string]protocol.SelfServiceRequest{"com programa": {Action: protocol.SelfServiceOS, App: "7zip"}, "com hora": {Action: protocol.SelfServiceOS, RebootAt: &agora}} {
		if r := pede(ruim); r.Status != protocol.SelfServiceRefused {
			t.Errorf("%s: %+v", nome, r)
		}
	}
	// Com o gerenciador de pacotes quebrado, nada instala: a pessoa fica sabendo, em vez de um pedido que falha.
	estado(&protocol.LinuxState{Desktop: "GNOME", Packages: &protocol.LinuxPackageTrouble{Broken: []string{"antigo"}}})
	if c := loja(); c.OS.Problem == "" {
		t.Errorf("quebrado: %+v", c.OS)
	}
	if r := pede(sistema); r.Status != protocol.SelfServiceRefused || !strings.Contains(r.Message, "conserto") {
		t.Errorf("quebrado: %+v", r)
	}
	estado(&protocol.LinuxState{Desktop: "GNOME"})
	r := pede(sistema)
	if r.Status != protocol.SelfServiceCreated || r.JobID == 0 || !strings.Contains(r.Message, "3 pacotes do sistema") || !strings.Contains(r.Message, "não reinicia sozinho") {
		t.Fatalf("pedido: %+v", r)
	}
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatal("entrega")
	}
	j, err := jobs.Verify(priv.Public().(ed25519.PublicKey), env[0], id, time.Now().UTC(), 0)
	p, _ := jobs.ParseUpdateParams(j.Params)
	if err != nil || j.Type != jobs.TypeUpdate || fmt.Sprint(p.Packages) != "[{firefox 146.0} {curl 8.5.0-2ubuntu10.7} {libcurl4t64 8.5.0-2ubuntu10.7}]" {
		t.Fatalf("job: %+v %+v %v", j, p, err)
	}

	// 4. Em andamento: outro pedido espera, e Meus pedidos lista.
	c = loja()
	if c.OS.JobID != r.JobID || len(c.Requests) != 1 || c.Requests[0].Name != "Atualizações do sistema" || c.Requests[0].Version != "3 pacotes" {
		t.Fatalf("andamento: %+v %+v", c.OS, c.Requests)
	}
	if r2 := pede(sistema); r2.Status != protocol.SelfServiceWait || r2.JobID != r.JobID {
		t.Fatalf("segundo pedido: %+v", r2)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "autoatendimento.pedido"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "atualizações do sistema 3 pacotes") {
		t.Fatalf("auditoria: %+v", ev)
	}

	// 5. Instaladas: a aba Reinício diz o que espera o reinício, e a pessoa escolhe a hora.
	if _, err := st.FinishJob(ctx, r.JobID, jobs.StateDone, "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if c = loja(); len(c.Reboot.Updates) != 1 || c.Reboot.Updates[0].Name != "Atualizações do sistema: 3 pacotes" {
		t.Errorf("o que espera o reinício: %+v", c.Reboot.Updates)
	}
	as18 := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Second)
	if r := pede(protocol.SelfServiceRequest{Action: protocol.SelfServiceReboot, RebootAt: &as18}); r.Status != protocol.SelfServiceCreated || strings.Contains(r.Message, "Windows") {
		t.Errorf("reinício: %+v", r)
	}
	if c = loja(); c.Reboot.JobID == 0 || c.Reboot.At == nil || !c.Reboot.At.Equal(as18) {
		t.Errorf("reinício marcado: %+v", c.Reboot)
	}

	// 6. O parâmetro desliga as atualizações, e o reinício continua.
	if _, err := params.Apply(ctx, map[string]string{api.SelfServiceWindowsKey: "desligado"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if c = loja(); c.OS != nil || c.Reboot == nil {
		t.Errorf("desligado: %+v %+v", c.OS, c.Reboot)
	}
}
