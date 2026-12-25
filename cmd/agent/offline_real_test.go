package main

import (
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/store"
)

// O serviço só se instala com a identidade do computador, ou com o registro que ele mesmo vai fazer (install -offline).
func TestServicoSemIdentidade(t *testing.T) {
	dir := t.TempDir()
	if err := enrolledOrWaiting(dir); !errors.Is(err, credential.ErrNotEnrolled) {
		t.Errorf("pasta vazia: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, offlineFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := enrolledOrWaiting(dir); !errors.Is(err, credential.ErrNotEnrolled) {
		t.Errorf("preparação ilegível: %v", err)
	}
	if err := saveOffline(dir, offlineEnrollment{ServerURL: "https://patchd.exemplo:8443", Token: "patchd_enr_x", HoldImage: true}); err != nil {
		t.Fatal(err)
	}
	if err := enrolledOrWaiting(dir); err != nil {
		t.Errorf("à espera do servidor: %v", err)
	}
}

// A imagem padrão, do começo ao fim, neste sistema: a instalação sem falar com o servidor, o serviço à espera, o activate e o registro. Muda a
// máquina: só num executor descartável, como administrador (.github/workflows).
func TestImagemSemRedeDeVerdade(t *testing.T) {
	agente := os.Getenv("PATCHD_TEST_AGENTE")
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" || agente == "" || !requireAdmin(io.Discard) {
		t.Skip("instala o agente nesta máquina: só com PATCHD_TEST_CORRECOES=1 e PATCHD_TEST_AGENTE, como administrador")
	}
	dados := platform.DataDir()
	for _, p := range []string{installedPath(), dados} {
		if _, err := os.Lstat(p); err == nil {
			t.Skipf("este computador já tem o agente (%s): o teste não mexe nele", p)
		}
	}
	st := store.NewMemory()
	token, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(t.Context(), hash, "imagem", time.Time{}, 0); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(api.New(st, slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer server.Close()
	pasta := t.TempDir()
	ca, arq := filepath.Join(pasta, "ca.crt"), filepath.Join(pasta, "token.txt")
	if err := errors.Join(os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600), os.WriteFile(arq, []byte(token), 0o600)); err != nil {
		t.Fatal(err)
	}
	roda := func(args ...string) string {
		out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v: %s", args, err, out)
		}
		return string(out)
	}
	t.Cleanup(func() {
		out, err := exec.Command(agente, "service", "uninstall").CombinedOutput()
		t.Logf("desinstalar: %v: %s", err, out)
		_ = os.RemoveAll(dados)
	})
	estado := func() (bool, string) {
		cmd, quer := []string{"systemctl", "is-active", serviceName}, "active"
		switch runtime.GOOS {
		case "windows":
			cmd, quer = []string{"sc.exe", "query", serviceName}, "RUNNING"
		case "darwin":
			cmd, quer = []string{"/bin/launchctl", "print", "system/" + launchdLabel}, "state = running"
		}
		out, _ := exec.CommandContext(t.Context(), cmd[0], cmd[1:]...).CombinedOutput()
		diario, _ := os.ReadFile(filepath.Join(dados, "logs", "agent.log"))
		ok := strings.Contains(string(out), quer)
		if runtime.GOOS == "linux" { // "inactive" também contém "active"
			ok = strings.TrimSpace(string(out)) == quer
		}
		return ok, string(out) + "\n" + string(diario)
	}
	// O launchd leva alguns segundos para dizer que o serviço está de pé.
	dePe := func(quando string) {
		t.Helper()
		for fim := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second) {
			ok, mais := estado()
			if ok {
				return
			}
			if time.Now().After(fim) {
				t.Fatalf("%s: o serviço não está de pé: %s", quando, mais)
			}
		}
	}
	registradas := func() int { ms, _ := st.Machines(t.Context()); return len(ms) }
	for range 2 { // de novo, não muda nada
		t.Log(roda(agente, "install", "-offline", "-image", "-server", server.URL, "-enroll-token-file", arq, "-ca-file", ca))
	}
	dePe("a referência")
	time.Sleep(3 * time.Second)
	if n := registradas(); n != 0 {
		t.Fatalf("a referência se registrou: %d", n)
	}
	_ = os.RemoveAll(pasta) // os arquivos da preparação não fazem mais falta
	t.Log(roda(installedPath(), "activate"))
	for fim := time.Now().Add(2 * time.Minute); registradas() == 0; time.Sleep(time.Second) { // à espera do activate, o serviço olha de 30 em 30 segundos
		if time.Now().After(fim) {
			_, mais := estado()
			t.Fatalf("depois do activate, o computador não se registrou: %s", mais)
		}
	}
	for fim := time.Now().Add(20 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		if _, err := os.Lstat(filepath.Join(dados, offlineFile)); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(fim) {
			t.Fatal("o token da imagem continua no computador")
		}
	}
	dePe("no fim")
	if n := registradas(); n != 1 {
		t.Errorf("no fim: %d registradas", n)
	}
}
