package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

type runnerGravadorWin struct{ linhas []string }

func (r *runnerGravadorWin) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.linhas = append(r.linhas, name+" "+strings.Join(args, " | "))
	return nil, nil
}

func TestReinicioAgendadoWindows(t *testing.T) {
	r := &runnerGravadorWin{}
	if err := newRestart(r)(context.Background(), 7, 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(r.linhas) != 1 || !strings.HasSuffix(strings.SplitN(r.linhas[0], " ", 2)[0], `System32\shutdown.exe`) ||
		!strings.Contains(r.linhas[0], "/r | /t | 900 | /d | p:2:17 | /c | patchd (job 7): este computador vai reiniciar em 15 minuto(s)") {
		t.Errorf("%v", r.linhas)
	}
}

// saiCom é um *exec.ExitError de verdade com o código pedido.
func saiCom(t *testing.T, codigo int) error {
	t.Helper()
	if codigo == 0 {
		return nil
	}
	err := exec.Command("cmd", "/c", "exit", fmt.Sprint(codigo)).Run()
	if shutdownCode(err) != codigo {
		t.Fatalf("código %d: %v", codigo, err)
	}
	return fmt.Errorf("shutdown: %w", err)
}

type runnerComCodigos struct {
	t       *testing.T
	codigos []int
	linhas  []string
}

func (r *runnerComCodigos) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	r.linhas = append(r.linhas, strings.Join(args[:min(2, len(args))], " "))
	c := 0
	if len(r.codigos) > 0 {
		c, r.codigos = r.codigos[0], r.codigos[1:]
	}
	return nil, saiCom(r.t, c)
}

func TestReinicioQueParaNaBIOSWindows(t *testing.T) {
	const marca, cancela, limpa = "/r /fw", "/a", "/a /fw"
	for nome, c := range map[string]struct {
		codigos []int
		linhas  []string
		falha   bool
	}{
		"de primeira":                  {nil, []string{marca}, false},
		"a placa nunca recebeu recado": {[]int{203}, []string{marca, marca}, false},
		"já havia outro reinício":      {[]int{1190}, []string{marca, cancela, marca}, false},
		"os dois":                      {[]int{203, 1190}, []string{marca, marca, cancela, marca}, false},
		"a placa não aceita":           {[]int{203, 203, 1116}, []string{marca, marca, limpa}, true},
		"modo antigo, e o recado some": {[]int{1, 1116}, []string{marca, limpa}, true},
		"não saiu nem o recado: avisa": {[]int{1, 5}, []string{marca, limpa}, true},
	} {
		r := &runnerComCodigos{t: t, codigos: c.codigos}
		into, _ := newRestartInto(t.Context(), r)
		err := into(t.Context(), 7, 5*time.Minute, jobs.RebootIntoBIOS)
		if (err != nil) != c.falha || !slices.Equal(r.linhas, c.linhas) {
			t.Errorf("%s: %q %v", nome, r.linhas, err)
		}
	}
	r := &runnerGravadorWin{}
	into, out := newRestartInto(t.Context(), r)
	if err := into(t.Context(), 7, 5*time.Minute, "opcoes"); !errors.Is(err, jobs.ErrRefused) || len(r.linhas) != 0 {
		t.Errorf("outra tela: %v %v", err, r.linhas)
	}
	if err := errors.Join(into(t.Context(), 7, 5*time.Minute, jobs.RebootIntoBIOS), out(t.Context(), jobs.RebootIntoBIOS)); err != nil || len(r.linhas) != 2 ||
		!strings.Contains(r.linhas[0], "/r | /fw | /t | 300 | /d | p:2:4 | /c | patchd (job 7): este computador vai reiniciar em 5 minuto(s) e parar na tela da BIOS") {
		t.Errorf("%v %v", err, r.linhas)
	}
	// O cancelamento: não havia nada marcado, mas o recado saiu.
	_, out = newRestartInto(t.Context(), &runnerComCodigos{t: t, codigos: []int{1116}})
	if err := out(t.Context(), jobs.RebootIntoBIOS); err != nil {
		t.Error(err)
	}
	_, out = newRestartInto(t.Context(), &runnerComCodigos{t: t, codigos: []int{5}})
	if out(t.Context(), jobs.RebootIntoBIOS) == nil {
		t.Error("um erro de verdade tem de aparecer")
	}
}

// recado lê o OsIndications da placa: o bit 0 manda abrir a configuração na próxima partida.
func recado(t *testing.T) (ligado, aceita bool) {
	t.Helper()
	var tk windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tk); err != nil {
		t.Fatal(err)
	}
	defer tk.Close()
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeSystemEnvironmentPrivilege"), &p.Privileges[0].Luid); err != nil {
		t.Fatal(err)
	}
	if err := windows.AdjustTokenPrivileges(tk, false, &p, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	get := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetFirmwareEnvironmentVariableW")
	le := func(nome string) bool {
		var b [8]byte
		n, _, _ := get.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(nome))), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("{8be4df61-93ca-11d2-aa0d-00e098032b8c}"))),
			uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		return n > 0 && b[0]&1 == 1
	}
	return le("OsIndications"), le("OsIndicationsSupported")
}

// Num Windows de verdade (o do CI, descartável): marca o reinício para daqui a uma hora, confere o recado na placa, e cancela dos dois jeitos. No fim, a placa está limpa.
func TestParadaNaBIOSDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("mexe na placa e marca um reinício: só no executor do CI")
	}
	if _, aceita := recado(t); !aceita {
		t.Skip("a placa deste computador não recebe o recado")
	}
	run := platform.ExecRunner{}
	into, out := newRestartInto(t.Context(), run)
	t.Cleanup(func() { _ = out(context.Background(), jobs.RebootIntoBIOS) })
	for _, comoCancela := range []string{"pelo agente", "a pessoa cancelou antes"} {
		if err := into(t.Context(), 1, time.Hour, jobs.RebootIntoBIOS); err != nil {
			t.Fatal(err)
		}
		if on, _ := recado(t); !on {
			t.Error("marcou o reinício, e a placa não recebeu o recado")
		}
		if comoCancela != "pelo agente" {
			if err := newAbortRestart(run)(t.Context()); err != nil {
				t.Fatal(err)
			}
			if on, _ := recado(t); !on {
				t.Log("neste Windows, cancelar já apaga o recado")
			}
		}
		if err := out(t.Context(), jobs.RebootIntoBIOS); err != nil {
			t.Errorf("%s: %v", comoCancela, err)
		}
		if on, _ := recado(t); on {
			t.Errorf("%s: o recado ficou na placa", comoCancela)
		}
		if err := newAbortRestart(run)(t.Context()); shutdownCode(err) != shutdownNone {
			t.Errorf("%s: ainda havia um reinício marcado: %v", comoCancela, err)
		}
	}
	// Outro programa já tinha marcado um reinício.
	if _, err := run.Run(t.Context(), shutdownExe(), "/r", "/t", "3600"); err != nil {
		t.Fatal(err)
	}
	if err := into(t.Context(), 2, time.Hour, jobs.RebootIntoBIOS); err != nil {
		t.Errorf("não tomou o lugar do outro: %v", err)
	}
	if err := out(t.Context(), jobs.RebootIntoBIOS); err != nil {
		t.Error(err)
	}
	if on, _ := recado(t); on {
		t.Error("o recado ficou na placa")
	}
}
