package api_test

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/release"
)

// O instalador que o painel entrega, do começo ao fim, num Mac de verdade: o arquivo baixado, o installer do macOS, o agente de
// verdade e um servidor HTTPS com CA própria. Muda a máquina: só num executor descartável, como root (mac-root.sh).
func TestInstaladorDoPainelDeVerdade(t *testing.T) {
	agente := os.Getenv("PATCHD_TEST_AGENTE")
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" || os.Geteuid() != 0 || agente == "" {
		t.Skip("instala o agente nesta máquina: só com PATCHD_TEST_CORRECOES=1 e PATCHD_TEST_AGENTE, como root")
	}
	const instalado, dados, servico = "/usr/local/sbin/patchd-agent", "/Library/Application Support/patchd", "system/io.github.tasantiago.patchd.agent"
	for _, p := range []string{instalado, dados} {
		if _, err := os.Lstat(p); err == nil {
			t.Skipf("este Mac já tem o agente (%s): o teste não mexe nele", p)
		}
	}
	exe, err := os.ReadFile(agente)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	h, st, log := ambientePaginas(t, api.WithPublicURL(srv.URL), api.WithAgentCA(ca),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-darwin-amd64": string(exe), "patchd-agent-darwin-arm64": string(exe)})), "v0.90.0"))
	srv.Config.Handler = h

	b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Macs"}, "validade": {"24"}, "usos": {"1"}}).Body.String()
	token := regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	r := pagina(h, "POST", "/painel/configuracao/agente/mac", sessaoAdmin, url.Values{"token": {token}})
	if rc := tentaRegistrar(t, h, token, "NOTE-01", "guid-do-outro"); rc != http.StatusCreated { // outro computador gastou o token
		t.Fatal(rc)
	}
	antes, _ := st.Machines(t.Context())
	pkg := filepath.Join(t.TempDir(), "patchd-0.90.0.pkg")
	if err := os.WriteFile(pkg, r.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	roda := func(args ...string) (string, error) {
		out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	// Como o navegador o deixa.
	if out, err := roda("/usr/bin/xattr", "-w", "com.apple.quarantine", "0083;00000000;Safari;", pkg); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Cleanup(func() {
		out, err := exec.Command(instalado, "service", "uninstall").CombinedOutput()
		t.Logf("desinstalar: %v: %s", err, out)
		_ = os.RemoveAll(dados)
	})
	out, err := roda("/usr/sbin/installer", "-pkg", pkg, "-target", "/")
	diario, _ := os.ReadFile("/Library/Logs/patchd-instalacao.log")
	if err != nil {
		t.Fatalf("%v: %s\nregistro: %s\nservidor: %s", err, out, diario, log.String())
	}
	t.Logf("registro da instalação: %s", diario)
	// O token acabou: o agente fica instalado, à espera, e o Mac entra sozinho quando alguém renova o token no painel.
	if !strings.Contains(string(diario), "registro: aguardando. O servidor recusou o token") {
		t.Fatalf("não ficou à espera; servidor: %s", log.String())
	}
	if l, err := st.EnrollmentTokens(t.Context()); err != nil || len(l) != 1 {
		t.Fatal(len(l), err)
	} else if r := pagina(h, "POST", fmt.Sprintf("/painel/configuracao/agente/token/%d/renovar", l[0].ID), sessaoAdmin, url.Values{"validade": {"24"}, "mais": {"1"}}); !strings.Contains(local(r), "renovado=") {
		t.Fatalf("renovar: %d %s", r.Code, local(r))
	}
	ms, _ := st.Machines(t.Context())
	for fim := time.Now().Add(3 * time.Minute); len(ms) == len(antes) && time.Now().Before(fim); time.Sleep(time.Second) {
		ms, _ = st.Machines(t.Context())
	}
	novo := slices.IndexFunc(ms, func(m protocol.MachineSummary) bool {
		return !slices.ContainsFunc(antes, func(a protocol.MachineSummary) bool { return a.ID == m.ID })
	})
	if len(ms) != len(antes)+1 || novo < 0 {
		t.Fatalf("o Mac não se registrou: %d máquinas, e havia %d", len(ms), len(antes))
	}
	// O serviço fica de pé e conta o estado do Mac ao servidor, pela CA que veio no pacote, guardada na pasta dele.
	for fim := time.Now().Add(5 * time.Minute); ; time.Sleep(time.Second) {
		out, _ := roda("/bin/launchctl", "print", servico)
		hs, contou, _ := st.HostState(t.Context(), ms[novo].ID)
		contou = contou && hs.State != nil && hs.State.Mac != nil
		if strings.Contains(out, "state = running") && contou {
			break
		}
		if time.Now().After(fim) {
			diario, _ := os.ReadFile(filepath.Join(dados, "logs", "agent.log"))
			t.Fatalf("o serviço não falou com o servidor (%t):\n%s\nagente: %s\nservidor: %s", contou, out, diario, log.String())
		}
	}
	if b, err := os.ReadFile(filepath.Join(dados, credential.ServerCAFile)); err != nil || string(b) != string(ca) {
		t.Errorf("a CA guardada pelo agente: %v", err)
	}
	// O pacote só roda um script: não deixa recibo, que ficaria no Mac para sempre com um número velho.
	if out, _ := roda("/usr/sbin/pkgutil", "--pkgs=com.patchd.agente.instalador"); out != "" {
		t.Errorf("recibo do instalador: %q", out)
	}
}
