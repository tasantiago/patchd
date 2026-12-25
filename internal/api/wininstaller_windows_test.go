package api_test

import (
	"bytes"
	"encoding/pem"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/release"
)

// O instalador que o painel entrega, do começo ao fim, num Windows de verdade: o arquivo baixado, calado como na GPO, o agente de verdade e um
// servidor HTTPS com CA própria. Muda a máquina: só num executor descartável, como administrador (.github/workflows/scripts.yml).
func TestInstaladorDoWindowsDeVerdade(t *testing.T) {
	agente := os.Getenv("PATCHD_TEST_AGENTE")
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" || agente == "" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("instala o agente nesta máquina: só com PATCHD_TEST_CORRECOES=1 e PATCHD_TEST_AGENTE, como administrador")
	}
	instalado, dados := filepath.Join(os.Getenv("ProgramFiles"), "patchd", "patchd-agent.exe"), filepath.Join(os.Getenv("ProgramData"), "patchd")
	for _, p := range []string{instalado, dados} {
		if _, err := os.Lstat(p); err == nil {
			t.Skipf("este computador já tem o agente (%s): o teste não mexe nele", p)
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
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-" + runtime.GOARCH + ".exe": string(exe)})), "v0.90.0"))
	srv.Config.Handler = h
	antes, _ := st.Machines(t.Context())

	b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Windows"}, "validade": {"24"}, "usos": {"1"}, "onde": {"interna"}}).Body.String()
	token := regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	r := pagina(h, "POST", "/painel/configuracao/agente/windows", sessaoAdmin, url.Values{"token": {token}, "processador": {runtime.GOARCH}})
	instalador := filepath.Join(t.TempDir(), "patchd-agente-0.90.0.exe")
	if err := os.WriteFile(instalador, r.Body.Bytes(), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		out, err := exec.Command(agente, "service", "uninstall").CombinedOutput()
		t.Logf("desinstalar: %v: %s", err, out)
		_ = os.RemoveAll(dados)
	})
	diario := func() string { b, _ := os.ReadFile(filepath.Join(dados, "logs", "instalacao.log")); return string(b) }
	instala := func() {
		t.Helper()
		if out, err := exec.CommandContext(t.Context(), instalador, "/quiet").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s\nregistro: %s\nservidor: %s", err, out, diario(), log.String())
		}
	}
	instala()
	t.Logf("registro da instalação: %s", diario())
	ms, _ := st.Machines(t.Context())
	novo := slices.IndexFunc(ms, func(m protocol.MachineSummary) bool {
		return !slices.ContainsFunc(antes, func(a protocol.MachineSummary) bool { return a.ID == m.ID })
	})
	if len(ms) != len(antes)+1 || novo < 0 {
		t.Fatalf("o computador não se registrou: %d máquinas, e havia %d", len(ms), len(antes))
	}
	// O serviço fica de pé e fala com o servidor, pela CA que veio no arquivo, guardada na pasta dele.
	for fim := time.Now().Add(5 * time.Minute); ; time.Sleep(time.Second) {
		out, _ := exec.CommandContext(t.Context(), "sc.exe", "query", "patchd-agent").CombinedOutput()
		_, contou, _ := st.HostState(t.Context(), ms[novo].ID)
		if strings.Contains(string(out), "RUNNING") && contou {
			break
		}
		if time.Now().After(fim) {
			t.Fatalf("o serviço não falou com o servidor (%t):\n%s\nservidor: %s", contou, out, log.String())
		}
	}
	if b, err := os.ReadFile(filepath.Join(dados, credential.ServerCAFile)); err != nil || !bytes.Equal(b, ca) {
		t.Errorf("a CA guardada pelo agente: %v", err)
	}
	// O que fica no computador é o publicado, sem os dados da instalação.
	if b, err := os.ReadFile(instalado); err != nil || !bytes.Equal(b, exe) {
		t.Errorf("o agente instalado não é o publicado: %d bytes, e o publicado tem %d (%v)", len(b), len(exe), err)
	}
	if strings.Contains(diario(), token) {
		t.Error("o token ficou no registro da instalação")
	}
	// A GPO roda o mesmo arquivo a cada partida: nada muda, e o token, de um uso só, não faz falta.
	instala()
	if ms, _ := st.Machines(t.Context()); len(ms) != len(antes)+1 {
		t.Errorf("a segunda vez registrou de novo: %d máquinas", len(ms))
	}
}
