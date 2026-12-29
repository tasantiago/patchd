package api_test

import (
	"bytes"
	"encoding/pem"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/descoberta"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/release"
)

// O instalador que o painel entrega, do começo ao fim, num Windows de verdade: o .msi baixado, posto pelo msiexec como na GPO, o agente de verdade e
// um servidor HTTPS com CA própria. Muda a máquina: só num executor descartável, como administrador (.github/workflows/scripts.yml).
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

	baixa := func() (token string, msi []byte) {
		b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Windows"}, "validade": {"24"}, "usos": {"1"}}).Body.String()
		token = regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
		return token, pagina(h, "POST", "/painel/configuracao/agente/windows", sessaoAdmin, url.Values{"token": {token}, "processador": {runtime.GOARCH}}).Body.Bytes()
	}
	token, msi := baixa()
	instalador := filepath.Join(t.TempDir(), "patchd-agente-0.90.0.msi")
	if err := os.WriteFile(instalador, msi, 0o700); err != nil {
		t.Fatal(err)
	}
	limpa := func() {
		out, err := exec.Command(agente, "service", "uninstall").CombinedOutput()
		t.Logf("desinstalar: %v: %s", err, out)
		_ = os.RemoveAll(dados)
	}
	t.Cleanup(limpa)
	registro := filepath.Join(t.TempDir(), "msiexec.log")
	diario := func() string { b, _ := os.ReadFile(filepath.Join(dados, "logs", "agent.log")); return string(b) }
	doWindows := func() string { // o registro do Windows Installer, em UTF-16
		b, _ := os.ReadFile(registro)
		return strings.ReplaceAll(string(b), "\x00", "")
	}
	instala := func() {
		t.Helper()
		if err := exec.CommandContext(t.Context(), "msiexec.exe", "/i", instalador, "/qn", "/l*v", registro).Run(); err != nil {
			t.Fatalf("%v\nWindows Installer: %s\nagente: %s\nservidor: %s", err, doWindows(), diario(), log.String())
		}
	}
	guardados := func() []string {
		l, _ := filepath.Glob(filepath.Join(os.Getenv("SystemRoot"), "Installer", "*.msi"))
		return l
	}
	comeco := time.Now()
	foi := func(passo string) { t.Logf("%5.1fs %s", time.Since(comeco).Seconds(), passo) }
	antesGuardados := guardados()
	instala()
	foi("instalado")
	var ms []protocol.MachineSummary
	novo := -1
	for fim := time.Now().Add(time.Minute); novo < 0; time.Sleep(500 * time.Millisecond) { // quem registra é o serviço, logo depois
		ms, _ = st.Machines(t.Context())
		novo = slices.IndexFunc(ms, func(m protocol.MachineSummary) bool {
			return !slices.ContainsFunc(antes, func(a protocol.MachineSummary) bool { return a.ID == m.ID })
		})
		if novo < 0 && time.Now().After(fim) {
			t.Fatalf("o computador não se registrou: %d máquinas, e havia %d\nagente: %s\nservidor: %s", len(ms), len(antes), diario(), log.String())
		}
	}
	foi("registrado")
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
	foi("falou com o servidor")
	if b, err := os.ReadFile(filepath.Join(dados, credential.ServerCAFile)); err != nil || !bytes.Equal(b, ca) {
		t.Errorf("a CA guardada pelo agente: %v", err)
	}
	// O que fica no computador é o publicado. O token não fica em lugar nenhum, nem na cópia que o Windows guardaria se o produto fosse registrado.
	if b, err := os.ReadFile(instalado); err != nil || !bytes.Equal(b, exe) {
		t.Errorf("o agente instalado não é o publicado: %d bytes, e o publicado tem %d (%v)", len(b), len(exe), err)
	}
	if l := guardados(); len(l) != len(antesGuardados) {
		t.Errorf("o Windows guardou uma cópia do instalador: %q", l)
	}
	sobra, _ := filepath.Glob(filepath.Join(filepath.Dir(instalado), "*", "*"))
	sobra = slices.DeleteFunc(sobra, func(p string) bool {
		return p == filepath.Join(filepath.Dir(instalado), "recuperacao", "patchd-agent.exe")
	}) // docs/recuperacao.md: a cópia guardada
	if len(sobra) > 0 || strings.Contains(diario()+doWindows(), token) {
		t.Errorf("o token ficou no computador: %q", sobra)
	}
	// O serviço volta sozinho quando cai.
	if out, _ := exec.CommandContext(t.Context(), "sc.exe", "qfailure", "patchd-agent").CombinedOutput(); strings.Count(string(out), "RESTART") != 3 {
		t.Errorf("o que o Windows faz quando o serviço cai: %s", out)
	}
	// A GPO roda o mesmo arquivo a cada partida: nada muda, o serviço nem para, e o token, de um uso só, não faz falta.
	processo := func() string {
		out, _ := exec.CommandContext(t.Context(), "sc.exe", "queryex", "patchd-agent").CombinedOutput()
		return regexp.MustCompile(`PID\s*:\s*\d+`).FindString(string(out))
	}
	era := processo()
	instala()
	if p := processo(); era == "" || p != era {
		t.Errorf("a segunda vez mexeu no serviço: %q virou %q", era, p)
	}
	if ms, _ := st.Machines(t.Context()); len(ms) != len(antes)+1 {
		t.Errorf("a segunda vez registrou de novo: %d máquinas", len(ms))
	}

	foi("instalado de novo")

	// O instalar.cmd da GPO (docs/recuperacao.md): não abre o instalador onde o agente está inteiro, e conserta onde sumiram o programa e o serviço.
	gpo := filepath.Join(t.TempDir(), "instalar.cmd")
	partida := func() (abriu bool) {
		t.Helper()
		if err := os.WriteFile(gpo, []byte(strings.ReplaceAll(descoberta.StartupScript(instalador), "\n", "\r\n")+" /l*v \""+registro+"\"\r\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(registro)
		if out, err := exec.CommandContext(t.Context(), "cmd.exe", "/c", gpo).CombinedOutput(); err != nil {
			t.Errorf("o instalar.cmd: %v: %s\n%s", err, out, doWindows())
		}
		_, err := os.Stat(registro)
		return err == nil
	}
	if partida() {
		t.Error("com o agente inteiro, a GPO abriu o instalador")
	}
	if p := processo(); p != era {
		t.Errorf("a GPO mexeu no serviço: %q virou %q", era, p)
	}
	for _, c := range [][]string{{"stop", "patchd-recovery"}, {"delete", "patchd-recovery"}, {"stop", "patchd-agent"}, {"delete", "patchd-agent"}} {
		out, err := exec.CommandContext(t.Context(), "sc.exe", c...).CombinedOutput()
		t.Logf("sc %v: %v %s", c, err, bytes.TrimSpace(out))
	}
	for fim := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		err1, err2 := os.RemoveAll(filepath.Join(filepath.Dir(instalado), "recuperacao")), os.Remove(instalado)
		out, _ := exec.CommandContext(t.Context(), "sc.exe", "query", "patchd-agent").CombinedOutput()
		if _, err := os.Lstat(instalado); err != nil && strings.Contains(string(out), "1060") {
			break
		}
		if time.Now().After(fim) {
			t.Fatalf("não deu para tirar o agente: %v %v %s", err1, err2, out)
		}
	}
	if !partida() {
		t.Error("sem o programa e sem o serviço, a GPO não abriu o instalador")
	}
	if b, err := os.ReadFile(instalado); err != nil || !bytes.Equal(b, exe) || processo() == "" || processo() == "PID : 0" {
		t.Errorf("a GPO não consertou: %v %q\n%s", err, processo(), doWindows())
	}
	if ms, _ := st.Machines(t.Context()); len(ms) != len(antes)+1 {
		t.Errorf("o conserto registrou outro computador: %d", len(ms))
	}
	foi("consertado pela GPO")

	// A instalação automática da Descoberta leva o mesmo arquivo pela entrada do comando. O que o WinRM faria aqui é o cmd.
	limpa()
	daEstacao := func(cmd string, entrada []byte) int {
		t.Helper()
		c := exec.CommandContext(t.Context(), "cmd.exe")
		c.SysProcAttr, c.Stdin = &syscall.SysProcAttr{CmdLine: "cmd.exe /c " + cmd}, bytes.NewReader(entrada)
		out, err := c.CombinedOutput()
		if err != nil && c.ProcessState == nil {
			t.Fatal(err)
		}
		if len(out) > 0 {
			t.Logf("o comando da estação disse: %s", out)
		}
		if l, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramData"), "patchd-instalador-*")); len(l) > 0 {
			t.Errorf("a pasta do instalador, com o token, ficou: %q", l)
		}
		return c.ProcessState.ExitCode()
	}
	_, msi = baixa()
	if saiu := daEstacao(descoberta.WindowsCommand(msi), msi[:len(msi)-1]); saiu != 1 {
		t.Errorf("o instalador que chegou pela metade: saiu com %d", saiu)
	}
	if _, err := os.Lstat(instalado); err == nil {
		t.Error("o instalador que chegou pela metade instalou")
	}
	foi("recusado o que veio pela metade")
	if saiu := daEstacao(descoberta.WindowsCommand(msi), msi); saiu != 0 {
		t.Fatalf("o comando da Descoberta saiu com %d\nagente: %s\nservidor: %s", saiu, diario(), log.String())
	}
	if _, err := os.Lstat(filepath.Join(dados, credential.FileName)); err != nil {
		t.Errorf("o comando da Descoberta não esperou o registro: %v", err)
	}
	foi("instalado e registrado pelo comando da Descoberta")

	// E pela rede, como a Descoberta faz: o WinRM com HTTPS que o CI liga (.github/workflows/winrm.ps1).
	estacao := os.Getenv("PATCHD_TEST_WINRM")
	if estacao == "" {
		t.Log("sem um WinRM com HTTPS para provar a instalação pela rede")
		return
	}
	limpa()
	_, msi = baixa()
	err = descoberta.InstallWindows(t.Context(), descoberta.WindowsInstall{IP: estacao, Username: os.Getenv("PATCHD_TEST_WINRM_USUARIO"), Password: os.Getenv("PATCHD_TEST_WINRM_SENHA"), Package: msi})
	if err != nil {
		t.Fatalf("pelo WinRM: %v (%v)\nagente: %s\nservidor: %s", err, errors.Unwrap(err), diario(), log.String())
	}
	foi("instalado e registrado pelo WinRM")
	if l, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramData"), "patchd-instalador-*")); len(l) > 0 {
		t.Errorf("a pasta do instalador, com o token, ficou: %q", l)
	}
	if _, err := os.Lstat(filepath.Join(dados, credential.FileName)); err != nil {
		t.Errorf("pelo WinRM, sem o registro: %v", err)
	}
}
