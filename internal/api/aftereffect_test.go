package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// A versão nova de um programa entrou em dez computadores, e em cinco deles ele passou a cair: a página de Lentidão mostra, e a do programa avisa.
func TestComecouDepoisDeUmaAtualizacao(t *testing.T) {
	m, _ := thirdparty.Default()
	h, st, _ := ambientePaginas(t, api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithCompliance(&complianceFalso{
		fleet:     protocol.ComplianceFleet{EvaluatedAt: time.Now().UTC(), Machines: []protocol.ComplianceStatus{{MachineID: "e001-0000", Hostname: "pc-001"}}},
		terceiros: map[string][]protocol.ThirdPartyItem{"e001-0000": {{AppID: "google-chrome", Program: "Google Chrome", Name: "Google Chrome", State: "DESATUALIZADO", Installed: "150.0.1", Reference: "154.0.7000.1"}}}}))
	ctx, agora := t.Context(), time.Now().UTC()
	semeiaEquipamentos(t, st, 20)
	var ids []string
	for i := range 20 {
		ids = append(ids, fmt.Sprintf("e%03d-0000", i))
	}
	le := func(id string, at time.Time, crashes ...protocol.DiagCrash) {
		t.Helper()
		if err := st.SaveExperience(ctx, store.MachineExperience{MachineID: id, SeenAt: at, Data: protocol.Experience{CollectedAt: at, Crashes: crashes}}); err != nil {
			t.Fatal(err)
		}
	}
	const app, versao = "google-chrome", "154.0.7000.1"
	params, _ := json.Marshal(map[string]any{"app": app, "version": versao, "installer": "msi", "sha256": strings.Repeat("a", 64), "size": 10})
	for i, id := range ids {
		le(id, agora.AddDate(0, 0, -10))
		if i < 10 {
			n, _ := st.NextJobID(ctx)
			payload, _ := json.Marshal(jobs.Job{ID: n, MachineID: id, Type: jobs.TypeThirdParty, Params: params})
			if err := st.CreateJob(ctx, store.NewJob{ID: n, MachineID: id, Type: jobs.TypeThirdParty, Signed: protocol.SignedJob{Payload: string(payload)}, CreatedBy: "ana.souza", NotAfter: agora.AddDate(0, 0, 1)}); err != nil {
				t.Fatal(err)
			}
			if _, err := st.FinishJob(ctx, n, jobs.StateDone, "", agora.AddDate(0, 0, -4)); err != nil {
				t.Fatal(err)
			}
		}
		if i < 5 {
			le(id, agora.AddDate(0, 0, -1), protocol.DiagCrash{Kind: protocol.DiagCrashApp, Name: "chrome <x>.exe", Version: versao, Count: 1, Last: agora.AddDate(0, 0, -2)})
		}
	}
	since := agora.AddDate(0, 0, -5)
	if _, err := st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: app, Version: versao, ApprovedBy: "ana.souza", ApprovedAt: since, DeliverSince: &since}); err != nil {
		t.Fatal(err)
	}
	r := pagina(h, "GET", "/painel/lentidao", sessaoTeste, nil)
	b := r.Body.String()
	for _, quer := range []string{"Começou depois de uma atualização", "<b>chrome &lt;x&gt;.exe passou a fechar sozinho ou a parar de responder</b> em <b>5</b> computador(es)",
		`<a href="/painel/patch/programa?app=google-chrome">google-chrome 154.0.7000.1</a>`, "(5 dos 10 que a receberam; <b>ainda está indo para os outros</b>)", "Versão do programa: " + versao, "/painel/maquinas/" + ids[0] + "?aba=diagnostico"} {
		if r.Code != http.StatusOK || !strings.Contains(b, quer) {
			t.Errorf("%d, sem %q", r.Code, quer)
		}
	}
	p := pagina(h, "GET", "/painel/patch/programa?"+url.Values{"app": {app}}.Encode(), sessaoTeste, nil)
	if p.Code != http.StatusOK || !strings.Contains(p.Body.String(), "ou a parar de responder em 5 dos 10 computadores que a receberam") {
		t.Errorf("a página do programa não avisa: %d", p.Code)
	}
}
