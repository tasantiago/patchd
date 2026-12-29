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

// deVerdade é este computador, com um servidor de teste. Muda a máquina: só num executor descartável, como administrador (.github/workflows).
type deVerdade struct {
	agente, dados, pasta, ca, token string // ca e token: os arquivos
	st                              *store.Memory
	tokenID                         int64
	url                             string
}

func esteComputador(t *testing.T, vence time.Time, usos int) *deVerdade {
	t.Helper()
	d := &deVerdade{agente: os.Getenv("PATCHD_TEST_AGENTE"), dados: platform.DataDir(), st: store.NewMemory(), pasta: t.TempDir()}
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" || d.agente == "" || !requireAdmin(io.Discard) {
		t.Skip("instala o agente nesta máquina: só com PATCHD_TEST_CORRECOES=1 e PATCHD_TEST_AGENTE, como administrador")
	}
	for _, p := range []string{installedPath(), d.dados} {
		if _, err := os.Lstat(p); err == nil {
			t.Skipf("este computador já tem o agente (%s): o teste não mexe nele", p)
		}
	}
	token, hash := identity.NewSecret(identity.EnrollmentPrefix)
	var err error
	if d.tokenID, err = d.st.CreateEnrollmentToken(t.Context(), hash, "imagem", vence, usos); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(api.New(d.st, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(server.Close)
	d.url, d.ca, d.token = server.URL, filepath.Join(d.pasta, "ca.crt"), filepath.Join(d.pasta, "token.txt")
	if err := errors.Join(os.WriteFile(d.ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600), os.WriteFile(d.token, []byte(token), 0o600)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		out, err := exec.Command(d.agente, "service", "uninstall").CombinedOutput()
		t.Logf("desinstalar: %v: %s", err, out)
		for fim := time.Now().Add(20 * time.Second); ; time.Sleep(time.Second) { // o Windows só solta o registro do serviço quando ele acaba de sair
			if err := os.RemoveAll(d.dados); err == nil {
				return
			} else if time.Now().After(fim) {
				t.Errorf("a pasta de dados ficou, e o próximo teste não rodaria: %v", err)
				return
			}
		}
	})
	return d
}

func (d *deVerdade) roda(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v: %s", args, err, out)
	}
	t.Logf("%s", out)
	return string(out)
}

func (d *deVerdade) estado(t *testing.T) (bool, string) {
	cmd, quer := []string{"systemctl", "is-active", serviceName}, "active"
	switch runtime.GOOS {
	case "windows":
		cmd, quer = []string{"sc.exe", "query", serviceName}, "RUNNING"
	case "darwin":
		cmd, quer = []string{"/bin/launchctl", "print", "system/" + launchdLabel}, "state = running"
	}
	out, _ := exec.CommandContext(t.Context(), cmd[0], cmd[1:]...).CombinedOutput()
	diario, _ := os.ReadFile(filepath.Join(d.dados, "logs", "agent.log"))
	ok := strings.Contains(string(out), quer)
	if runtime.GOOS == "linux" { // "inactive" também contém "active"
		ok = strings.TrimSpace(string(out)) == quer
		log, _ := exec.CommandContext(t.Context(), "journalctl", "-u", serviceName, "-n", "30", "--no-pager", "-o", "cat").CombinedOutput()
		diario = append(diario, log...)
	}
	return ok, string(out) + "\n" + string(diario)
}

// dePe: o serviço está rodando. O launchd leva alguns segundos para dizer.
func (d *deVerdade) dePe(t *testing.T, quando string) {
	t.Helper()
	for fim := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second) {
		ok, mais := d.estado(t)
		if ok {
			return
		}
		if time.Now().After(fim) {
			t.Fatalf("%s: o serviço não está de pé: %s", quando, mais)
		}
	}
}

func (d *deVerdade) registradas(t *testing.T) int {
	ms, _ := d.st.Machines(t.Context())
	return len(ms)
}

// entrou espera o serviço registrar o computador e tirar dele o token que esperava.
func (d *deVerdade) entrou(t *testing.T, quando string) {
	t.Helper()
	for fim := time.Now().Add(2 * time.Minute); d.registradas(t) == 0; time.Sleep(time.Second) {
		if time.Now().After(fim) {
			_, mais := d.estado(t)
			t.Fatalf("%s, o computador não se registrou: %s", quando, mais)
		}
	}
	for fim := time.Now().Add(20 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		if _, err := os.Lstat(filepath.Join(d.dados, offlineFile)); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(fim) {
			t.Fatal("o token continua no computador")
		}
	}
	d.dePe(t, "no fim")
	if n := d.registradas(t); n != 1 {
		t.Errorf("no fim: %d registradas", n)
	}
}

// A imagem padrão, do começo ao fim, neste sistema: a instalação sem falar com o servidor, o serviço à espera, o activate e o registro.
func TestImagemSemRedeDeVerdade(t *testing.T) {
	d := esteComputador(t, time.Time{}, 0)
	for range 2 { // de novo, não muda nada
		d.roda(t, d.agente, "install", "-offline", "-image", "-server", d.url, "-enroll-token-file", d.token, "-ca-file", d.ca)
	}
	d.dePe(t, "a referência")
	time.Sleep(3 * time.Second)
	if n := d.registradas(t); n != 0 {
		t.Fatalf("a referência se registrou: %d", n)
	}
	_ = os.RemoveAll(d.pasta) // os arquivos da preparação não fazem mais falta
	d.roda(t, installedPath(), "activate")
	d.entrou(t, "depois do activate") // à espera dele, o serviço olha de 30 em 30 segundos
}

// O instalador com o token vencido, neste sistema: o agente fica instalado, e entra sozinho quando alguém renova o token no painel.
func TestRegistroQueEsperaDeVerdade(t *testing.T) {
	d := esteComputador(t, time.Now().Add(-time.Hour), 1)
	instala := func() string {
		return d.roda(t, d.agente, "install", "-"+identity.WaitEnrollFlag, "-server", d.url, "-enroll-token-file", d.token, "-ca-file", d.ca)
	}
	if out := instala(); !strings.Contains(out, waitLine+"O servidor recusou o token") {
		t.Fatal("não disse que ficou à espera")
	}
	d.dePe(t, "recusado")
	if l, err := d.st.RefusedEnrollments(t.Context()); err != nil || len(l) != 1 || d.registradas(t) != 0 {
		t.Fatalf("no painel: %+v %v", l, err)
	}
	if ok, err := d.st.RenewEnrollmentToken(t.Context(), d.tokenID, time.Now().Add(time.Hour), 1); err != nil || !ok {
		t.Fatal(ok, err)
	}
	d.entrou(t, "depois de renovar o token")
	if l, err := d.st.RefusedEnrollments(t.Context()); err != nil || len(l) != 0 {
		t.Errorf("continua entre os recusados: %+v %v", l, err)
	}
	if out := instala(); !strings.Contains(out, "já registrada como") {
		t.Error("de novo, não era para mudar nada")
	}
}
