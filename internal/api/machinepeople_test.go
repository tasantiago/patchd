package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Do check-in à loja: a pessoa troca de computador, e a Central do novo mostra o que ela tinha no
// outro e a loja oferece. Quem atende vê qual era.
func TestProgramasDoComputadorAnterior(t *testing.T) {
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	dir, par := t.TempDir(), parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithContent(dir, nil), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithSettings(par))
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	velho, novo := registra(t, h, tok), registra(t, h, tok)
	win := func(nome string) protocol.OSInfo {
		return protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Arch: "amd64", Hostname: nome}
	}
	_, _ = st.SaveInventory(ctx, velho.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "v", OS: win("NB-VELHO"),
		Software: []protocol.Software{{Name: "7-Zip 26.01 (x64)", Version: "26.01", Publisher: "Igor Pavlov", Scope: "machine"}}})
	_, _ = st.SaveInventory(ctx, novo.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "n", OS: win("NB-NOVO")})
	sha := strings.Repeat("ab", 32)
	_ = os.MkdirAll(filepath.Join(dir, "pacotes"), 0o750)
	_ = os.WriteFile(filepath.Join(dir, "pacotes", pkgcache.FileName(sha, false)), []byte("7z"), 0o640)
	_, _ = st.SaveThirdPartyPackage(ctx, store.ThirdPartyPackage{AppID: "7zip", Version: "26.04", Type: "exe", Architecture: "x64", SHA256: sha, Size: 2, Arguments: "/S"})
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "7zip", Version: "26.04", ApprovedBy: "thyago", ApprovedAt: time.Now().UTC()})
	_ = st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "7zip", CanInstall: true, UpdatedBy: "thyago"})

	loja := func(conta string) *protocol.SelfServicePrevious {
		t.Helper()
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: conta})
		r := envia(h, "POST", protocol.SelfServiceCatalogPath, novo.Credential, b)
		var c protocol.SelfServiceCatalog
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &c) != nil || len(c.Items) != 1 {
			t.Fatalf("loja: %d %s", r.Code, r.Body)
		}
		return c.Previous
	}
	if p := loja(contaAna); p != nil {
		t.Errorf("sem outro computador: %+v", p)
	}
	for d := 40; d > 2; d-- {
		_ = st.NoteMachinePeople(ctx, velho.MachineID, []store.PersonSeen{{Account: strings.ToLower(contaAna), Name: "Ana Souza"}, {Account: "ana"}}, time.Now().AddDate(0, 0, -d))
	}
	// O check-in conta a pessoa do domínio na frente do computador, e mais ninguém.
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now().UTC(), State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Users: []protocol.LoggedUser{
		{Account: contaAna, Session: protocol.SessionConsole, Active: true}, {Account: `NT AUTHORITY\SYSTEM`, Session: protocol.SessionConsole},
		{Account: `EXEMPLO\NB-NOVO$`, Session: protocol.SessionConsole}, {Account: "root", Session: protocol.SessionSSH}, {Account: `EXEMPLO\bia`, Session: protocol.SessionSSH}}}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", novo.Credential, b); r.Code != 200 {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
	if l, _ := st.MachinesOfAccount(ctx, contaAna); len(l) != 2 || l[0].MachineID != novo.MachineID || l[0].Days != 1 {
		t.Fatalf("%+v", l)
	}
	for _, outra := range []string{`NT AUTHORITY\SYSTEM`, `EXEMPLO\NB-NOVO$`, "root", `EXEMPLO\bia`} {
		if l, _ := st.MachinesOfAccount(ctx, outra); len(l) != 0 {
			t.Errorf("%s não é gente na frente do computador: %+v", outra, l)
		}
	}
	p := loja(contaAna)
	if p == nil || p.Computer != "NB-VELHO" || len(p.Apps) != 1 || p.Apps[0] != "7zip" {
		t.Fatalf("%+v", p)
	}
	if p := loja("ana"); p != nil {
		t.Errorf("conta sem domínio: outra pessoa em cada computador: %+v", p)
	}
	b, _ = json.Marshal(protocol.SelfServiceHelp{SelfServiceUser: protocol.SelfServiceUser{Account: contaAna}, Category: "programa", Text: "faltou um programa"})
	envia(h, "POST", protocol.SelfServiceHelpPath, novo.Credential, b)
	if pg := pagina(h, "GET", "/painel/atendimento/1", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "Computador anterior") || !strings.Contains(pg, "NB-VELHO, até ") {
		t.Error("quem atende vê o computador anterior")
	}
	// Instalado aqui: não falta mais.
	_, _ = st.SaveInventory(ctx, novo.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "n2", OS: win("NB-NOVO"),
		Software: []protocol.Software{{Name: "7-Zip 26.04 (x64)", Version: "26.04", Publisher: "Igor Pavlov", Scope: "machine"}}})
	if p := loja(contaAna); p != nil {
		t.Errorf("já instalado: %+v", p)
	}
}
