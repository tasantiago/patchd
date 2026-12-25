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
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/release"
)

// O .deb que o painel entrega, com o agente de verdade, posto pelo apt. O token acabou: o pacote fica instalado, diz por quê, e o computador entra
// sozinho quando alguém renova o token; tirar o pacote tira o agente. Muda a máquina: só num executor descartável, como root (.github/workflows).
func TestInstaladorDoLinuxDeVerdade(t *testing.T) {
	agente := os.Getenv("PATCHD_TEST_AGENTE")
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" || agente == "" || os.Geteuid() != 0 {
		t.Skip("instala o agente nesta máquina: só com PATCHD_TEST_CORRECOES=1 e PATCHD_TEST_AGENTE, como root")
	}
	if _, err := exec.LookPath("apt-get"); err != nil {
		t.Skip("sem o apt")
	}
	const instalado, dados = "/usr/local/sbin/patchd-agent", "/var/lib/patchd"
	for _, p := range []string{instalado, dados, "/etc/patchd"} {
		if _, err := os.Lstat(p); err == nil {
			t.Skipf("este computador já tem o agente (%s): o teste não mexe nele", p)
		}
	}
	exe, err := os.ReadFile(agente) // #nosec G304 -- o agente do teste
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	h, st, log := ambientePaginas(t, api.WithPublicURL(srv.URL), api.WithAgentCA(ca),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-linux-" + runtime.GOARCH: string(exe)})), "v0.90.0"))
	srv.Config.Handler = h

	b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Linux"}, "validade": {"24"}, "usos": {"1"}}).Body.String()
	token := regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	r := pagina(h, "POST", "/painel/configuracao/agente/linux", sessaoAdmin, url.Values{"token": {token}, "formato": {"deb"}, "processador": {runtime.GOARCH}})
	if rc := tentaRegistrar(t, h, token, "NOTE-01", "guid-do-outro"); rc != http.StatusCreated { // outro computador gastou o token
		t.Fatal(rc)
	}
	antes, _ := st.Machines(t.Context())
	pasta, err := os.MkdirTemp("", "patchd-deb") // o t.TempDir é só do root, e o apt lê o pacote como _apt
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(pasta)
	deb := filepath.Join(pasta, "patchd-agente_0.90.0_"+runtime.GOARCH+".deb")
	if err := os.WriteFile(deb, r.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	roda := func(args ...string) (string, error) {
		cmd := exec.CommandContext(t.Context(), args[0], args[1:]...) // #nosec G204 -- só no teste
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() {
		_ = exec.Command("apt-get", "-y", "remove", "patchd-agente").Run()
		_ = os.RemoveAll(dados)
		_ = os.RemoveAll("/etc/patchd")
	})
	diario := func() string {
		b, _ := os.ReadFile("/var/log/patchd-instalacao.log")
		s, _ := roda("journalctl", "-u", "patchd-agent", "--no-pager", "-n", "40")
		return "registro: " + string(b) + "\nagente: " + s + "\nservidor: " + log.String()
	}
	out, err := roda("apt-get", "-y", "install", deb)
	if err != nil {
		t.Fatalf("%v: %s\n%s", err, out, diario())
	}
	if !strings.Contains(out, "patchd: o agente está instalado, à espera do registro.") || !strings.Contains(strings.Join(strings.Fields(out), " "), "Renove o token no painel, em Configuração › Agente") || strings.Contains(out, token) {
		t.Errorf("o que o apt mostrou: %s", out)
	}
	if _, err := os.Lstat("/usr/lib/patchd-instalador/registro.token"); !os.IsNotExist(err) {
		t.Errorf("o token continua na pasta do instalador: %v", err)
	}
	if s, _ := roda("systemctl", "is-active", "patchd-agent"); strings.TrimSpace(s) != "active" {
		t.Fatalf("o serviço: %s\n%s", s, diario())
	}
	l, err := st.EnrollmentTokens(t.Context())
	if err != nil || len(l) != 1 {
		t.Fatal(len(l), err)
	}
	if r := pagina(h, "POST", fmt.Sprintf("/painel/configuracao/agente/token/%d/renovar", l[0].ID), sessaoAdmin, url.Values{"validade": {"24"}, "mais": {"1"}}); !strings.Contains(local(r), "renovado=") {
		t.Fatalf("renovar: %d %s", r.Code, local(r))
	}
	for fim := time.Now().Add(3 * time.Minute); ; time.Sleep(time.Second) {
		if ms, _ := st.Machines(t.Context()); len(ms) == len(antes)+1 {
			break
		}
		if time.Now().After(fim) {
			t.Fatalf("depois de renovar, o computador não entrou\n%s", diario())
		}
	}
	// O mesmo pacote de novo não muda nada; tirá-lo tira o agente, e a identidade fica.
	if out, err := roda("apt-get", "-y", "--reinstall", "install", deb); err != nil {
		t.Errorf("de novo: %v: %s\n%s", err, out, diario())
	}
	if ms, _ := st.Machines(t.Context()); len(ms) != len(antes)+1 {
		t.Errorf("de novo, outro registro: %d", len(ms))
	}
	if out, err := roda("apt-get", "-y", "remove", "patchd-agente"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Lstat(instalado); !os.IsNotExist(err) {
		t.Errorf("o agente continua no computador: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dados, "credential.json")); err != nil {
		t.Errorf("a identidade: %v", err)
	}
}
