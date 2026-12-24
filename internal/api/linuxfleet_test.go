package api_test

import (
	"context"
	"encoding/csv"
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

// A página do Linux: cada computador com o que ele precisa, até quando cada versão recebe correções e o que falta para cuidar de longe.
func TestPaginaDoLinux(t *testing.T) {
	ctx, agora := context.Background(), time.Now().UTC()
	_, priv, _ := jobs.GenerateKey()
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	item := func(id, corrigido string, explorado bool) protocol.PendingItem {
		return protocol.PendingItem{ID: id, Severity: "high", FixedIn: corrigido, Exploited: explorado}
	}
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: agora}, itens: map[string][]protocol.PendingItem{
		idLinux(5): {item("curl", "8.5", true), item("vim", "9.1", false)}, idLinux(6): {item("curl", "8.5", true)}, idLinux(4): {item("vim", "9.1", false)}}}
	for i := 1; i <= 9; i++ {
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: idLinux(i), State: "em_dia", LastSeenAt: agora})
	}
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithCompliance(src))
	if b := pagina(h, "GET", "/painel/linux", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Nenhum Linux no parque") || strings.Contains(b, `<a href="/painel/linux" class="sub-ativo"`) == false {
		t.Error("sem nenhum")
	}
	if _, err := st.ApprovePatch(ctx, store.PatchApproval{Item: "vim", FixedIn: "9.1", ApprovedBy: "ti", ApprovedAt: agora}); err != nil {
		t.Fatal(err)
	}
	sim, nao := true, false
	novo := []string{protocol.CapabilityJobs, protocol.CapabilityLinuxInstall}
	busca := func(reinicio bool, erro string) *protocol.PatchScanReport {
		boot := time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)
		r := &protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora, Scans: []protocol.ScanResult{{Source: "apt", Missing: []protocol.MissingUpdate{}, Error: erro}}, Reboot: &protocol.RebootStatus{Pending: &reinicio, LastBoot: &boot}}
		if erro != "" {
			r.Scans[0].Missing = nil
		}
		return r
	}
	for i, c := range []struct {
		host, so, versao string
		estado           *protocol.LinuxState
		caps             []string
		busca            *protocol.PatchScanReport
	}{
		{"quebrado", "Ubuntu", "24.04", &protocol.LinuxState{Desktop: "GNOME", Display: "wayland", CanTell: &sim, Domain: "exemplo.local", DomainBy: "sssd", Packages: &protocol.LinuxPackageTrouble{Broken: []string{"antigo"}}}, novo, busca(false, "")},
		{"sem-suporte", "Ubuntu", "20.04", &protocol.LinuxState{Pro: &nao, Desktop: "Xfce", CanTell: &nao}, novo, busca(false, "")},
		{"sem-busca", "Rocky Linux", "9.4", &protocol.LinuxState{SupportEnd: "2032-05-31"}, novo, nil},
		{"reinicia", "Debian GNU/Linux", "13", &protocol.LinuxState{Desktop: "KDE Plasma", CanTell: &nao}, novo, busca(true, "")},
		{"atualiza", "Rocky Linux", "9.9", &protocol.LinuxState{SupportEnd: "2032-05-31"}, novo, busca(false, "")},
		{"aprova", "Linux Mint", "22.1", nil, nil, busca(false, "")},
		{"em-dia", "Ubuntu", "24.04", &protocol.LinuxState{Desktop: "GNOME", CanTell: &sim}, novo, busca(false, "")},
		{"busca-falhou", "Fedora Linux", "44", &protocol.LinuxState{SupportEnd: "2027-06-02"}, novo, busca(false, "Error: Failed to download metadata for repo 'x'")},
		{"windows", "Windows 11 Pro", "25H2", nil, novo, nil},
	} {
		id := idLinux(i + 1)
		familia := "linux"
		if c.host == "windows" {
			familia = "windows"
		}
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: familia, Name: c.so, Version: c.versao, Hostname: c.host}}); err != nil {
			t.Fatal(err)
		}
		_ = st.SetMachineCapabilities(ctx, id, c.caps)
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{CollectedAt: agora, Linux: c.estado, Users: []protocol.LoggedUser{{Account: "ana", DisplayName: "Ana Souza", Session: protocol.SessionConsole, Active: true}}}, "192.0.2.10"); err != nil {
			t.Fatal(err)
		}
		if c.busca != nil {
			if err := st.SaveScan(ctx, id, *c.busca); err != nil {
				t.Fatal(err)
			}
		}
	}
	b := pagina(h, "GET", "/painel/linux", sessaoAdmin, nil).Body.String()
	for host, quer := range map[string]string{
		"quebrado":     `Precisa da TI</span> O gerenciador de pacotes está quebrado: instalação pela metade: antigo.`,
		"sem-suporte":  `Fim do suporte</span> Não recebe correções desde 29/05/2025; o Ubuntu Pro as estende até 23/04/2030.<br><small class="muted">Para cuidar de longe, falta: zenity, a janela de avisos</small>`,
		"sem-busca":    `Sem informação</span> Ainda não fez a busca de atualizações.`,
		"reinicia":     `Falta reiniciar</span> Atualizado, e esperando reiniciar. Ligado desde 03/11. Também falta uma correção aprovada.`,
		"atualiza":     `Falta atualizar</span> Falta uma correção aprovada, 1 com exploração conhecida.`,
		"aprova":       `Espera aprovação</span> 1 correção espera aprovação em Patch, 1 com exploração conhecida.<br><small class="muted">Para cuidar de longe, falta: agente atual</small>`,
		"em-dia":       `Em dia</span> Nada a instalar.`,
		"busca-falhou": `Precisa da TI</span> A última busca de atualizações falhou: Error: Failed to download metadata for repo &#39;x&#39;.`,
	} {
		i := strings.Index(b, ">"+host+"</a>")
		if i < 0 {
			t.Errorf("%s não aparece", host)
			continue
		}
		linha := b[i:]
		if linha = linha[:strings.Index(linha, "</tr>")]; !strings.Contains(linha, quer) {
			t.Errorf("%s:\n%s\nquero %s", host, linha, quer)
		}
	}
	for _, tr := range []string{
		`<span class="kpi-rot">Precisa da TI</span><span class="kpi-val v-vermelho">2</span>`, `<small class="muted">GNOME · Wayland · exemplo.local</small>`,
		`<a href="/painel/linux?sistema=Ubuntu&#43;20.04#lista">Ubuntu 20.04</a></td><td class="num">1</td><td><span class="nivel-pill grave">Acabou</span>`,
		`Rocky Linux 9</a></td><td class="num">2</td><td><span class="nivel-pill ok">Com suporte</span> recebe correções até 31/05/2032`,
		`href="/painel/campanhas?tipo=instalar&amp;programa=zenity#nova">Instalar em todos</a>`, `5 de 8 computadores prontos`,
		`<a href="/painel/maquinas/` + idLinux(1) + `?aba=diagnostico#correcoes">quebrado</a>`, "1–8 de 8", `49 programas prontos`} {
		if !strings.Contains(b, tr) {
			t.Errorf("faltou %s", tr)
		}
	}
	if strings.Contains(b, ">windows</a>") {
		t.Error("o Windows não é daqui")
	}
	// Quem precisa de alguém vem antes.
	if i, j := strings.Index(b, ">quebrado</a>"), strings.Index(b, ">em-dia</a>"); i > j {
		t.Error("ordem")
	}
	for q, quer := range map[string]string{"situacao=ti": "1–2 de 2", "sistema=" + url.QueryEscape("Rocky Linux 9"): "1–2 de 2", "falta=avisos": "1–2 de 2", "q=wayland": "1–1 de 1", "q=exemplo.local": "1–1 de 1", "situacao=x&falta=y&pagina=9": "1–8 de 8", "q=nao-ha": "Nada no filtro escolhido"} {
		if b := pagina(h, "GET", "/painel/linux?"+q, sessaoTeste, nil).Body.String(); !strings.Contains(b, quer) {
			t.Errorf("%s: quero %s", q, quer)
		}
	}
	// Quem só lê vê a página, sem o botão de campanha.
	if b := pagina(h, "GET", "/painel/linux", sessaoTeste, nil).Body.String(); strings.Contains(b, "Instalar em todos") {
		t.Error("quem só lê não faz campanha")
	}
	r := pagina(h, "GET", "/painel/linux.csv?situacao=fim", sessaoAdmin, nil)
	c := csv.NewReader(strings.NewReader(strings.TrimPrefix(r.Body.String(), "\ufeff")))
	c.Comma = ';'
	linhas, err := c.ReadAll()
	if r.Code != http.StatusOK || err != nil || len(linhas) != 2 || linhas[1][1] != "sem-suporte" || linhas[1][6] != "Acabou" || linhas[1][7] != "2025-05-29" || linhas[1][14] != "Xfce" {
		t.Errorf("CSV: %d %v %q", r.Code, err, linhas)
	}
	// Na página do computador, o quadro do sistema diz o mesmo.
	b = pagina(h, "GET", "/painel/maquinas/"+idLinux(1), sessaoTeste, nil).Body.String()
	for _, tr := range []string{"<dt>Suporte da distribuição</dt><dd>Recebe correções até 31/05/2029</dd>", "<dt>Área de trabalho</dt><dd>GNOME · Wayland</dd>", "<dt>Domínio</dt><dd>exemplo.local (pelo SSSD)</dd>"} {
		if !strings.Contains(b, tr) {
			t.Errorf("no resumo faltou %s", tr)
		}
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+idLinux(4), sessaoTeste, nil).Body.String(); !strings.Contains(b, "<dt>Avisos na tela</dt><dd>não aparecem: falta o zenity") {
		t.Error("sem o zenity")
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+idLinux(9), sessaoTeste, nil).Body.String(); strings.Contains(b, "Suporte da distribuição") {
		t.Error("no Windows não")
	}
}

// Um derivado do Ubuntu ou do Debian diz de quem é feito, e o prazo é o de quem publica as correções dele.
func TestPaginaDoLinuxComDerivados(t *testing.T) {
	ctx, agora := context.Background(), time.Now().UTC()
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: agora}}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src))
	for i, c := range []struct{ host, so, versao, base string }{{"velho", "Zorin OS", "18", ""}, {"zorin", "Zorin OS", "18", "ubuntu/noble"}, {"lmde", "LMDE", "7", "debian/trixie"}, {"kali", "Kali GNU/Linux", "2026.4", ""}} {
		id := idLinux(i + 1)
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: id, State: "em_dia", LastSeenAt: agora})
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "linux", Name: c.so, Version: c.versao, Hostname: c.host}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{CollectedAt: agora, Linux: &protocol.LinuxState{Base: c.base, Desktop: "GNOME"}}, "192.0.2.10"); err != nil {
			t.Fatal(err)
		}
	}
	b := pagina(h, "GET", "/painel/linux", sessaoTeste, nil).Body.String()
	for _, quer := range []string{`<small class="muted">base Ubuntu 24.04 · GNOME</small>`, `<small class="muted">base Debian 13 · GNOME</small>`,
		`Zorin OS 18</a></td><td class="num">2</td><td><span class="nivel-pill ok">Com suporte</span> recebe as correções do Ubuntu 24.04 até 31/05/2029`,
		`Kali GNU/Linux</a></td><td class="num">1</td>`} {
		if !strings.Contains(b, quer) {
			t.Errorf("faltou %s", quer)
		}
	}
	if b := pagina(h, "GET", "/painel/linux?q=ubuntu+24.04", sessaoTeste, nil).Body.String(); !strings.Contains(b, "1–1 de 1") {
		t.Error("a busca acha pela base")
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+idLinux(3), sessaoTeste, nil).Body.String(); !strings.Contains(b, "<dt>Base</dt><dd>Debian 13</dd>") {
		t.Error("na página do computador")
	}
	if b := pagina(h, "GET", "/painel/linux.csv", sessaoTeste, nil).Body.String(); !strings.Contains(b, ";Debian 13") || !strings.Contains(b, ";base") {
		t.Errorf("CSV: %s", b)
	}
}

// Com o SELinux ligado, o agente anterior não consegue trocar a própria versão: a página diz quantos são e o comando que resolve.
func TestPaginaDoLinuxComOAgentePreso(t *testing.T) {
	ctx, agora := context.Background(), time.Now().UTC()
	const comando = `d=/var/lib/patchd/update; mkdir -p -m 700 $d &amp;&amp; chcon -t bin_t $d`
	novo := []string{protocol.CapabilityJobs, protocol.CapabilityLinuxInstall}
	for nome, c := range map[string]struct {
		sistemas [][2]string
		caps     []string
		quer     string
	}{
		"nenhum":                {[][2]string{{"Ubuntu", "24.04"}, {"Debian GNU/Linux", "13"}}, nil, ""},
		"um":                    {[][2]string{{"Ubuntu", "24.04"}, {"Rocky Linux", "9.4"}}, nil, "Um deles não se atualiza sozinho.</strong>"},
		"todos":                 {[][2]string{{"Fedora Linux", "43"}, {"Red Hat Enterprise Linux", "9.6"}, {"AlmaLinux", "10.0"}, {"Oracle Linux Server", "9.5"}, {"CentOS Stream", "9"}}, nil, "5 deles não se atualizam sozinhos.</strong>"},
		"já com o agente atual": {[][2]string{{"Rocky Linux", "9.4"}}, novo, ""},
	} {
		src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: agora}}
		h, st, _ := ambientePaginas(t, api.WithCompliance(src))
		for i, so := range c.sistemas {
			id := idLinux(i + 1)
			src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: id, State: "em_dia", LastSeenAt: agora})
			if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "linux", Name: so[0], Version: so[1], Hostname: "pc-4" + id[7:8]}}); err != nil {
				t.Fatal(err)
			}
			estado := &protocol.MachineState{CollectedAt: agora}
			if c.caps != nil {
				estado.Linux = &protocol.LinuxState{}
				_ = st.SetMachineCapabilities(ctx, id, c.caps)
			}
			if err := st.SaveHostState(ctx, id, estado, "192.0.2.10"); err != nil {
				t.Fatal(err)
			}
		}
		b := pagina(h, "GET", "/painel/linux", sessaoTeste, nil).Body.String()
		if tem := strings.Contains(b, comando); tem != (c.quer != "") || !strings.Contains(b, c.quer) {
			t.Errorf("%s: comando na página: %v; quero %q", nome, tem, c.quer)
		}
	}
}

func idLinux(i int) string { return fmt.Sprintf("0000%04d-0000-4000-8000-00000000%04d", i, i) }
