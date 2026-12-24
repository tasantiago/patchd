package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// A Central de software no Mac (docs/operacao.md, "Loja no Mac, pelo Installomator"): a loja vem das mesmas
// ofertas, pelo Installomator; o pedido cria o job do botão do painel. Sem o Installomator
// pronto (agente antigo ou script fora do cache), a loja fica vazia.
func TestAutoatendimentoNoMac(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	dir := t.TempDir()
	m, _ := thirdparty.Default()
	script := []byte("#!/bin/zsh\n# Installomator de teste\n")
	soma := sha256.Sum256(script)
	sc := installomator.Script{Version: "10.10", SHA256: hex.EncodeToString(soma[:])}
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithContent(dir, nil), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithInstallomator(sc))
	srv := httptest.NewServer(h)
	defer srv.Close()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	if _, err := st.SaveInventory(ctx, maq.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "mac", OS: protocol.OSInfo{ID: "macos", Family: "darwin", Arch: "arm64"},
		Software: []protocol.Software{{Name: "Google Chrome", Version: "154.0.8037.93", Scope: "machine"}}}); err != nil {
		t.Fatal(err)
	}
	_ = st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "google-chrome", CanUpdate: true, UpdatedBy: "ana"})
	_ = st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "vscode", CanInstall: true, UpdatedBy: "ana"})
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "google-chrome", Version: "155.0.8059.40", ApprovedBy: "ana", ApprovedAt: time.Now().UTC()})
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "vscode", Version: "1.107.0", ApprovedBy: "ana", ApprovedAt: time.Now().UTC()})

	// A tela de ofertas mostra os programas dos dois sistemas, com onde cada um aparece.
	b := pagina(h, "GET", "/painel/configuracao?aba=autoatendimento", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"<code>google-chrome</code> · Windows, Mac e Linux", "<code>7zip</code> · Windows e Linux", "<code>notepad-plus-plus</code> · Windows<"} {
		if !strings.Contains(b, quer) {
			t.Errorf("ofertas sem %q", quer)
		}
	}
	cli := agent.NewClient(srv.URL, maq.Credential, "v-teste")
	user := protocol.SelfServiceUser{Account: "ana.souza"}
	loja := func() protocol.SelfServiceCatalog {
		t.Helper()
		c, err := cli.SelfServiceCatalog(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	// Agente antigo (sem o Installomator): vazia.
	if c := loja(); len(c.Items) != 0 {
		t.Fatalf("agente antigo: %+v", c.Items)
	}
	cli.Capabilities = append(cli.Capabilities, protocol.CapabilityInstallomator)
	if _, err := cli.CheckIn(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	// Script fora do cache: vazia.
	if c := loja(); len(c.Items) != 0 {
		t.Fatalf("sem script: %+v", c.Items)
	}
	_ = os.MkdirAll(filepath.Join(dir, "pacotes"), 0o750)
	if err := os.WriteFile(filepath.Join(dir, "pacotes", installomator.FileName(sc.SHA256)), script, 0o640); err != nil {
		t.Fatal(err)
	}
	c := loja()
	got := map[string]protocol.SelfServiceItem{}
	for _, it := range c.Items {
		got[it.App] = it
	}
	if g := got["google-chrome"]; g.Action != protocol.SelfServiceUpdate || g.Target != "155.0.8059.40" {
		t.Fatalf("chrome: %+v", c.Items)
	}
	if v := got["vscode"]; v.Action != protocol.SelfServiceInstall || v.Target != "1.107.0" {
		t.Fatalf("vscode: %+v", c.Items)
	}
	// O pedido: o job do Installomator, com o usuário como autor.
	resp, err := cli.SelfServiceRequest(ctx, protocol.SelfServiceRequest{SelfServiceUser: user, App: "vscode", Action: protocol.SelfServiceInstall})
	if err != nil || resp.Status != protocol.SelfServiceCreated || !strings.Contains(resp.Message, "1.107.0") {
		t.Fatalf("pedido: %+v %v", resp, err)
	}
	l, _ := st.Jobs(ctx, maq.MachineID, 10)
	if len(l) != 1 || l[0].Type != jobs.TypeThirdParty || l[0].CreatedBy != "autoatendimento: ana.souza" {
		t.Fatalf("job: %+v", l)
	}
	row, _, _ := st.JobForMachine(ctx, maq.MachineID, l[0].ID)
	if !strings.Contains(row.Payload, `"installer":"installomator"`) || !strings.Contains(row.Payload, sc.SHA256) {
		t.Errorf("parâmetros: %s", row.Payload)
	}
	// Um por vez: o segundo pedido espera.
	if resp, _ := cli.SelfServiceRequest(ctx, protocol.SelfServiceRequest{SelfServiceUser: user, App: "google-chrome", Action: protocol.SelfServiceUpdate}); resp.Status != protocol.SelfServiceWait {
		t.Errorf("segundo pedido: %+v", resp)
	}
}
