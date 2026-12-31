package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Com PATCHD_LAYOUT_NAVEGADOR apontando o scripts/e2e/layout-navegador.js, o Chromium abre as
// páginas principais com uma máquina de nome longo, sem espaço (255 caracteres), e confere que
// a página não rola de lado no celular nem no monitor. Sem a variável, o teste é pulado.
func TestLayoutComNomesLongos(t *testing.T) {
	script := os.Getenv("PATCHD_LAYOUT_NAVEGADOR")
	if script == "" {
		t.Skip("defina PATCHD_LAYOUT_NAVEGADOR (scripts/e2e/layout-navegador.js)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	srv, paginas := painelComNomesLongos(t, ctx)
	defer srv.Close()
	args := append([]string{script, srv.URL, sessaoAdmin}, paginas...)
	if d := os.Getenv("PATCHD_LAYOUT_FOTO"); d != "" { // a foto de uma página (a da máquina, sem PATCHD_LAYOUT_FOTO_CAMINHO), para olhar
		c := paginas[1]
		if v := os.Getenv("PATCHD_LAYOUT_FOTO_CAMINHO"); v != "" {
			c = v
		}
		args = []string{d, srv.URL, sessaoAdmin, c}
	}
	out, err := exec.CommandContext(ctx, "node", args...).CombinedOutput() // #nosec G204 -- teste local, script informado por quem roda
	if err != nil {
		t.Fatalf("navegador: %v\n%s", err, out)
	}
	t.Logf("navegador: %s", strings.TrimSpace(string(out)))
}

// painelComNomesLongos sobe o painel com uma máquina de nome longo, sem espaço (255 caracteres),
// no inventário, no estado, nas pendências, na auditoria e num token de registro, e devolve o
// servidor e as páginas principais (todas as abas da máquina incluídas).
func painelComNomesLongos(t *testing.T, ctx context.Context) (*httptest.Server, []string) {
	t.Helper()
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	_, jobKey, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	manifest, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithThirdPartyManifest(thirdparty.NewLive(manifest)), api.WithJobKey(jobKey), api.WithBIOSEscrow(guarda), api.WithTelegram(nil, guarda, "", nil), api.WithPublicURL("https://"+strings.Repeat("predio-teste.", 12)+"exemplo.local"))
	srv := httptest.NewServer(h)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	maq := registra(t, h, tok)
	longo := strings.Repeat("PREDIOTESTE", 23) + "XX" // 255, sem espaço
	agora := time.Now().UTC().Truncate(time.Second)
	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v-teste", CollectedAt: agora,
		OS:       protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Version: "10.0.26100", Hostname: longo},
		Software: []protocol.Software{{Name: longo, Version: strings.Repeat("9", 60), Publisher: longo, Scope: "machine", Source: "registry"}}}
	// A BIOS no limite: o modelo, a versão, e configurações de nome e valor compridos. Um igual a ele, com tudo diferente, enche as páginas do parque.
	bios := func(valor, certs string) *protocol.Hardware {
		ligado, senha := true, false
		opcoes := []string{"Disable", "Enable", longo[:200], longo[:199]}
		return &protocol.Hardware{Sources: []string{}, Manufacturer: longo[:60], Model: longo[:120], SerialNumber: "BRJ" + valor[:3], BIOSVersion: valor[:1] + longo[:60], BIOSDate: "2025-08-01",
			Firmware: &protocol.Firmware{Mode: protocol.FirmwareUEFI, SecureBoot: &ligado, TPM: "2.0", Interface: protocol.FirmwareHP, AdminPassword: &senha, SecureBootCerts: certs, SecureBootCertsError: "0x80070013",
				Boot: &protocol.BootConfig{Current: "0000", Entries: []protocol.BootEntry{{ID: "0003", Name: longo[:120], Kind: protocol.BootUSB}, {ID: "0004", Name: longo[:119], Kind: protocol.BootNetwork, Off: true}, {ID: "0000", Name: longo[:118], Kind: protocol.BootDisk}}},
				Settings: []protocol.BIOSSetting{{Name: "Fast Boot", Kind: protocol.BIOSKindEnum, Value: valor, Possible: opcoes}, {Name: "Secure Boot", Kind: protocol.BIOSKindEnum, Value: valor, Possible: opcoes}, {Name: "Fast Boot " + longo[:100], Kind: protocol.BIOSKindEnum, Value: valor, Possible: opcoes},
					{Name: "USB Storage Boot", Kind: protocol.BIOSKindEnum, Value: "Enable", Possible: opcoes}, {Name: longo[:120], Kind: protocol.BIOSKindString, Value: longo[:250]}}}}
	}
	inv.Hardware = bios(longo[:200], "2011")
	inv.Hash, _ = inv.ContentHash()
	b, _ := json.Marshal(inv)
	if r := envia(h, "POST", "/api/v1/agent/inventory", maq.Credential, b); r.Code != http.StatusCreated {
		t.Fatalf("inventário: %d", r.Code)
	}
	b, _ = json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, Capabilities: []string{protocol.CapabilityBoot, protocol.CapabilityRestartInto}, State: &protocol.MachineState{CollectedAt: agora,
		Interfaces: []protocol.NetInterface{{Name: longo[:200], MAC: "00:15:5d:01:02:03", IPv4: []string{"192.0.2.10/24"}, Up: true}},
		Disks:      []protocol.Disk{{Mount: longo[:250], FS: "ntfs", TotalBytes: 100, FreeBytes: 50}},
		Users:      []protocol.LoggedUser{{Account: `EXEMPLO\` + longo[:240], Session: protocol.SessionConsole}}}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	// Desempenho da última meia hora e jobs terminados (os gráficos de Ao vivo com dados).
	var amostras []protocol.PerfSample
	for i := 30; i >= 1; i-- {
		amostras = append(amostras, protocol.PerfSample{At: agora.Truncate(time.Minute).Add(-time.Duration(i) * time.Minute),
			CPU: float64(20 + (i*7)%60), Mem: float64(45 + (i*3)%30), Disks: map[string]float64{"C:": 8}})
	}
	b, _ = json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, Capabilities: []string{protocol.CapabilityBoot, protocol.CapabilityRestartInto}, Perf: amostras})
	if r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, b); r.Code != http.StatusOK {
		t.Fatalf("check-in com desempenho: %d", r.Code)
	}
	for i, state := range []string{jobs.StateDone, jobs.StateDone, jobs.StateFailed, jobs.StateDone} {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, store.NewJob{ID: id, MachineID: maq.MachineID, Type: "rescan", CreatedBy: "teste", NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: `{"id":1,"type":"rescan"}`, Signature: "s"}}); err == nil {
			_, _ = st.FinishJob(ctx, id, state, "", agora.Add(-time.Duration(i*3)*time.Hour))
		}
	}
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Counts: map[string]int{"faltando": 1}, Machines: []protocol.ComplianceStatus{{
		MachineID: maq.MachineID, Hostname: longo, OS: "Windows 11 Pro", State: "faltando", Pending: 1, PendingUnit: "atualizações",
		Reasons: []string{longo}, LastSeenAt: agora, EvaluatedAt: agora}}}
	src.itens[maq.MachineID] = []protocol.PendingItem{{ID: longo, Severity: "high", Installed: longo[:60], FixedIn: longo[:60], Note: longo}}
	// Um prédio do patrimônio de nome longo, sem espaço, com uma máquina (a grade "Por prédio"
	// de Ao vivo e a Implantação).
	if _, err := st.SaveInventory(ctx, "EQ900001", protocol.InventoryReport{SchemaVersion: 1, Hash: "h-900001", OS: protocol.OSInfo{Family: "windows", Hostname: "EQ900001"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: longo[:120], Room: longo[:80]}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	var segundo protocol.EnrollResponse
	b, _ = json.Marshal(protocol.EnrollRequest{AgentVersion: "v-teste", Evidence: protocol.IdentityEvidence{InstallID: "guid-2", Hostname: longo[:250], OSFamily: "windows"}})
	if r := envia(h, "POST", "/api/v1/enroll", tok, b); r.Code != http.StatusCreated || json.Unmarshal(r.Body.Bytes(), &segundo) != nil {
		t.Fatalf("segundo computador: %d %s", r.Code, r.Body)
	}
	igualID := segundo.MachineID
	voltou := agora.Add(-time.Hour)
	for _, id := range []string{maq.MachineID, igualID} { // o agente que parou: um que voltou, e um que não
		if err := st.SaveRecoveries(ctx, id, []protocol.RecoveryIncident{{Since: agora.Add(-2 * time.Hour), Problem: protocol.RecoveryStopped, Tries: 1, FixedAt: &voltou, Ours: true, Why: longo},
			{Since: agora.Add(-time.Minute), Problem: protocol.RecoveryNoProgram, Tries: 99, Why: longo, Failure: longo}}, agora.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: igualID, Hostname: longo[:250], OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora})
	igual := protocol.InventoryReport{SchemaVersion: 1, Hash: "h-igual", OS: protocol.OSInfo{Family: "windows", Hostname: longo[:250]}, Hardware: bios("Enable", "andamento")}
	if _, err := st.SaveInventory(ctx, igualID, igual); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHostState(ctx, igualID, &protocol.MachineState{CollectedAt: agora, BoxKey: machinebox.EncodePublic(caixaPub)}, "192.0.2.11"); err != nil {
		t.Fatal(err)
	}
	for _, tipo := range []string{store.BIOSAutoPassword, store.BIOSAutoStandard} {
		_, _ = st.HoldBIOSAuto(ctx, tipo, biosauto.Stop{Scope: longo[:200], Reason: longo[:200]}, agora)
	}
	// Uma que dá para desfazer, no computador que pode receber a mudança.
	_ = st.AddBIOSChanges(ctx, igualID, agora, []bioschange.Change{{Name: "USB Storage Boot", From: longo[:200], To: "Enable", Weaker: true, Cause: bioschange.Outside}, {Name: "Secure Boot", From: longo[:199], To: "Enable", Cause: bioschange.Outside}})
	for _, causa := range []string{bioschange.Outside, bioschange.ByPatchd} {
		_ = st.AddBIOSChanges(ctx, maq.MachineID, agora, []bioschange.Change{{Name: longo[:120], From: longo[:200], To: longo[:199], Weaker: true, Cause: causa, Job: 1}, {Name: bioschange.Version, From: longo[:60], To: longo[:61], Cause: causa, Job: 1}})
	}
	_ = st.SetBIOSMinimum(ctx, store.BIOSMinimum{Model: "x", Name: "x", Version: longo[:60], SetBy: longo[:60], SetAt: agora})
	// Sugestão de programa com os textos no limite e sem espaço (Atendimento › Pedidos de software).
	_, _ = st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: maq.MachineID, Account: `EXEMPLO\` + longo[:100],
		Name: longo[:100], Detail: longo + longo[:245]})
	// Mais dados com o nome longo: um evento de auditoria e um token de registro.
	_ = st.RecordAudit(ctx, store.AuditEvent{At: agora, Username: "thyago", Source: "local", Action: "job.criar", Target: longo, Detail: longo + " " + longo, Remote: "192.0.2.1"})
	_, h2 := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, h2, longo[:120], time.Now().Add(time.Hour), 5)
	// Uma ficha de provisionamento com os textos no limite.
	_, _, _ = st.SaveProvisionImage(ctx, provision.Image{Name: longo[:80], OS: provision.Windows, Kind: provision.KindWindows, Version: longo[:60], Edition: longo[:60], Arch: "amd64", Source: longo + longo[:45],
		SHA256: strings.Repeat("a", 64), Notes: longo, Active: true, UpdatedAt: agora, UpdatedBy: longo[:60]})
	_, _ = st.CreateProvisionOrder(ctx, provision.Order{Tombo: "41200", Serial: longo[:120], MachineID: maq.MachineID, ImageID: 1, ImageName: longo[:80], Hostname: longo[:63], Building: longo[:200], Room: longo[:200],
		Unit: longo[:200], Person: longo[:120], Ticket: longo[:60], Reason: longo, CreatedAt: agora, CreatedBy: longo[:60]}, longo)
	_, _ = st.CreateProvisionOrder(ctx, provision.Order{Tombo: "41201", ImageID: 1, ImageName: longo[:80], Hostname: longo[:62], Unit: longo[:200], Person: longo[:120], ReplacesID: maq.MachineID, Replaces: longo[:245], CreatedAt: agora, CreatedBy: longo[:60]}, "")
	_, _ = st.ArriveProvisionOrder(ctx, 2, maq.MachineID, longo[:60], longo, agora)
	// Uma do Linux, em que o nome comprido vale: a simulação do pen drive aparece inteira (a ficha 4).
	defer func() {
		_, _, _ = st.SaveProvisionImage(ctx, provision.Image{Name: longo[:79], OS: provision.Linux, Kind: provision.KindUbuntu, Product: "ubuntu", Version: longo[:60], Arch: "amd64", Source: longo + longo[:45], Active: true, UpdatedAt: agora, UpdatedBy: longo[:60],
			Answer: provision.Answer{Account: "suporte"}})
		_, _ = st.CreateProvisionOrder(ctx, provision.Order{Tombo: "41204", Serial: longo[:100], ImageID: 2, ImageName: longo[:79], Hostname: longo[:60], CreatedAt: agora, CreatedBy: longo[:60]}, "")
		// E o que a ISO instala: a imagem 3, a sequência, a pasta e a ficha de quem está ligado nela.
		_, _, _ = st.SaveProvisionImage(ctx, provision.Image{Name: longo[:78], OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true, UpdatedAt: agora, UpdatedBy: longo[:60], Answer: provision.Answer{Own: true, Index: 1, Domain: longo[:60] + ".local"}})
		_, _ = st.SaveProvisionSequence(ctx, provision.Sequence{Name: longo[:80], ImageID: 3, File: longo[:79] + `\` + longo[:70] + ".wim", Drivers: true, Active: true, UpdatedAt: agora, UpdatedBy: longo[:60]})
		_, _ = st.SaveProvisionShare(ctx, provision.Share{Name: longo[:80], Path: `\\` + longo + `\` + longo[:80], Networks: []string{"192.0.2.0/24", "2001:db8:1111:2222:3333:4444:5555::/112"}, User: longo[:60] + `\` + longo[:60], Sealed: []byte{1}, Active: true, UpdatedAt: agora, UpdatedBy: longo[:60]})
		_, _ = st.CreateProvisionOrder(ctx, provision.Order{Tombo: "41205", Serial: "ISO41205", ImageID: 3, ImageName: longo[:78], Hostname: longo[:59], Building: longo[:200], Unit: longo[:200], Person: longo[:120], CreatedAt: agora, CreatedBy: longo[:60]}, "")
	}()
	// E uma autorizada, com o pen drive ligado no computador errado, e os programas do setor.
	grupo, _ := st.SaveStandardizationPolicy(ctx, store.StandardizationPolicy{Name: longo[:80], Description: longo + longo[:200], Enabled: true, Machines: []string{maq.MachineID}, Apps: []string{"7zip"}})
	_, _ = st.CreateProvisionOrder(ctx, provision.Order{Tombo: "41203", Serial: longo[:110], ImageID: 1, ImageName: longo[:80], Hostname: longo[:61], Standards: []int64{grupo}, CreatedAt: agora, CreatedBy: longo[:60]}, "")
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{ID: 3}); len(l) == 1 {
		_, _ = st.AuthorizeProvisionOrder(ctx, 3, l[0].UpdatedAt, longo[:60], longo, nil, agora, agora.Add(48*time.Hour))
	}
	_, h3 := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateProvisionToken(ctx, 3, h3, "ficha", agora.Add(72*time.Hour), 3)
	_, _, _, _ = st.StageProvisionOrder(ctx, h3, provision.Signal{Stage: provision.StageWrong, Detail: "série " + longo[:80]}, agora)
	_ = st.SaveProvisionPlaybook(ctx, provision.Playbook{Before: []string{longo[:200]}, After: []string{longo[:199], longo[:198]}, Terms: "{pessoa} " + longo + longo, UpdatedAt: agora, UpdatedBy: longo[:60]})
	_, _ = st.TickProvisionSteps(ctx, 2, []string{longo[:199]}, nil, longo[:60], agora)
	// Pendências das duas entradas de Atualizações, inclusive o instalador sem instalações.
	if err := st.SaveScan(ctx, maq.MachineID, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora,
		Scans: []protocol.ScanResult{{Source: "wua-default", Error: longo}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveThirdPartyPackage(ctx, store.ThirdPartyPackage{AppID: "7zip", WingetID: "7zip.7zip", Version: "26.04",
		Architecture: "x64", Type: "exe", URL: "https://exemplo.local", SHA256: strings.Repeat("a", 64), Size: 1 << 20, Arguments: "/S"}); err != nil {
		t.Fatal(err)
	}
	m := "/painel/maquinas/" + maq.MachineID
	paginas := []string{"/painel/", m, m + "?aba=hardware", m + "?aba=bios", m + "?aba=desempenho", m + "?aba=software", m + "?aba=pendencias",
		m + "?aba=tarefas", "/painel/parque", "/painel/frota", "/painel/inventario", "/painel/inventario/programas", "/painel/inventario/duplicados", "/painel/inventario/sem-agente", "/painel/inventario/sem-agente?ver=recuperacao",
		"/painel/inventario?so=windows", "/painel/patch?aba=geral", "/painel/patch?aba=fontes", "/painel/patch?aba=terceiros&instalador=pendentes&todos=1",
		"/painel/inventario/acesso-remoto", "/painel/buscar?q=PREDIOTESTE", "/painel/patch", "/painel/campanhas", "/painel/autoatendimento",
		"/painel/resumo", "/painel/servidores", "/painel/excecoes", "/painel/alertas/antivirus", "/painel/etiquetas",
		"/painel/shield", "/painel/alertas", "/painel/perguntas", "/painel/terminal", "/painel/aposentadas", "/painel/configuracao",
		"/painel/configuracao?aba=auditoria", "/painel/configuracao?aba=agente", "/painel/configuracao?aba=parametros", "/painel/configuracao?aba=acesso",
		"/painel/configuracao?aba=saude", "/painel/configuracao?aba=localizacoes",
		"/painel/descoberta", "/painel/ajuda", "/painel/jobs", "/painel/implantacao", "/painel/ao-vivo?pausa=1", "/painel/ao-vivo?pausa=1&tv=1",
		"/painel/provisionamento", "/painel/provisionamento/historico", "/painel/provisionamento/resultados", "/painel/provisionamento/lote", "/painel/imagens?nova=1", "/painel/provisionamento/autorizar", "/painel/provisionamento/etiquetas", "/painel/provisionamento/pendrive", "/painel/provisionamento/roteiro", "/painel/provisionamento/bancada?pausa=1", "/painel/provisionamento/bancada?pausa=1&tv=1", "/painel/provisionamento/1", "/painel/provisionamento/2", "/painel/provisionamento/3", "/painel/provisionamento/2/alterar", "/painel/provisionamento/1/simular", "/painel/provisionamento/4/simular", "/painel/provisionamento/4/simular?disco=apagar", "/painel/provisionamento/2/entrega", "/painel/provisionamento/nova?q=900001", "/painel/provisionamento/nova?q=PREDIOTESTE", "/painel/provisionamento/nova?q=900001&substitui=60ef97e4-0001", "/painel/provisionamento/nova?substitui=60ef97e4-0001", "/painel/imagens", "/painel/imagens/1",
		"/painel/bios", "/painel/bios?q=" + url.QueryEscape(longo[:20]), "/painel/bios?q=nao-existe", "/painel/bios/inicializacao", "/painel/bios/inicializacao?ver=disco", "/painel/bios/inicializacao?ver=sem", "/painel/bios/inicializacao?conferir=1&limite=10#lote", "/painel/bios/parametros", "/painel/bios/parametros?cfg=fastboot", "/painel/bios/parametros?cfg=fastboot&ver=enable&para=disable&limite=10#lote", "/painel/bios/parametros?cfg=secureboot",
		"/painel/bios/versoes", "/painel/bios/versoes?ver=atrasado", "/painel/bios/versoes?ver=em-dia", "/painel/bios/certificados", "/painel/bios/certificados?ver=erro", "/painel/bios/mudancas", "/painel/bios/mudancas?ver=todas", "/painel/bios/padrao", "/painel/bios/padrao?ver=usb.corrigir",
		"/painel/bios/padrao?objetivo=usb&limite=10", "/painel/bios/lote", "/painel/bios/rotacao", "/painel/configuracao?aba=bios", m + "/bios/iguais", m + "/bios/iguais?cfg=fastboot&limite=10#conferencia", m + "?aba=tempo&tipo=bios", "/painel/maquinas/" + igualID + "?aba=bios"}
	// Dois computadores ligados na ISO, com o código já escrito: um com ficha e outro sem.
	paginas = append(paginas, "/painel/provisionamento/iso", "/painel/provisionamento/iso/ajustes", "/painel/provisionamento/iso/ajustes?sequencia=1&pasta=1")
	for _, serie := range []string{"ISO41205", longo[:100]} {
		pc := pcDaISO(serie)
		pc["fabricante"], pc["modelo"] = longo[:60], longo[:100]
		pc["discos"].([]map[string]any)[0]["modelo"] = longo[:100]
		paginas = append(paginas, navegador{t, h}.codigo(sessaoAdmin, ligaISO(t, h, pc).Codigo))
	}
	// Uma conversa encerrada e uma aberta, com textos sem espaço. As mensagens da aberta ficam dentro da página dela: a lista espera por novidade.
	for i, texto := range []string{longo, "Bom dia"} {
		id, ok, err := st.OpenTalk(ctx, store.Talk{MachineID: maq.MachineID, OpenedBy: "thyago", OpenedAt: agora}, texto)
		if err != nil || !ok {
			t.Fatal("conversa: ", ok, err)
		}
		_, _ = st.MeetTalk(ctx, id, maq.MachineID, `EXEMPLO\`+longo[:60], longo[:80], true, false, agora)
		_, _ = st.SayTalk(ctx, id, protocol.TalkLine{At: agora, From: protocol.TalkPerson, By: longo[:60], Text: longo})
		_, _ = st.SayTalk(ctx, id, protocol.TalkLine{At: agora, From: protocol.TalkNote, Text: longo})
		if i == 0 {
			_, _ = st.CloseTalk(ctx, id, longo[:60], store.TalkSolved, agora)
		}
		paginas = append(paginas, fmt.Sprintf("/painel/conversas/%d", id))
	}
	// A senha da BIOS para digitar: a ficha que a oferece vem antes, na lista; aqui, a página da senha e a ficha que já a tem.
	paginas = append(paginas, "POST /painel/provisionamento/3/bios-senha", "/painel/provisionamento/3")
	return srv, paginas
}

// Com PATCHD_ACESSIBILIDADE_NAVEGADOR apontando o scripts/e2e/acessibilidade-navegador.js, o
// Chromium confere as mesmas páginas (rótulos, textos, contraste nos temas claro e escuro, foco
// visível). Sem a variável, o teste é pulado.
func TestAcessibilidadeDoPainel(t *testing.T) {
	script := os.Getenv("PATCHD_ACESSIBILIDADE_NAVEGADOR")
	if script == "" {
		t.Skip("defina PATCHD_ACESSIBILIDADE_NAVEGADOR (scripts/e2e/acessibilidade-navegador.js)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	srv, paginas := painelComNomesLongos(t, ctx)
	defer srv.Close()
	out, err := exec.CommandContext(ctx, "node", append([]string{script, srv.URL, sessaoAdmin}, paginas...)...).CombinedOutput() // #nosec G204 -- teste local, script informado por quem roda
	if err != nil {
		t.Fatalf("navegador: %v\n%s", err, out)
	}
	t.Logf("navegador: %s", strings.TrimSpace(string(out)))
}
