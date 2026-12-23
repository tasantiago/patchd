package deskapps

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const travada = "PATCHD_TESTE_JANELA"

// Com a variável, este mesmo executável é o programa travado: abre uma janela e nunca mais olha para ela.
func TestMain(m *testing.M) {
	if os.Getenv(travada) == "" {
		os.Exit(m.Run())
	}
	runtime.LockOSThread()
	classe, _ := windows.UTF16PtrFromString("STATIC")
	titulo, _ := windows.UTF16PtrFromString("Janela travada")
	const visivel = 0x10CF0000 // WS_OVERLAPPEDWINDOW | WS_VISIBLE
	r, _, _ := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(classe)), uintptr(unsafe.Pointer(titulo)), visivel, 50, 50, 300, 200, 0, 0, 0, 0)
	if r == 0 {
		os.Exit(3)
	}
	time.Sleep(time.Minute)
}

// abre um programa e espera a janela dele aparecer.
func abre(t *testing.T, exe string, c *exec.Cmd) {
	t.Helper()
	if err := c.Start(); err != nil {
		t.Skipf("sem o programa: %v", err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _, _ = c.Process.Wait() })
	if !espera(15*time.Second, func() bool { return tem(t, exe, false) }) {
		t.Skip("a janela não apareceu: este ambiente não tem área de trabalho")
	}
}

func tem(t *testing.T, exe string, hung bool) bool {
	t.Helper()
	l, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(l, func(a App) bool { return strings.EqualFold(a.Exe, exe) && a.Title != "" && (!hung || a.Hung) })
}

func espera(d time.Duration, ok func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return false
}

// O "Sobre o Windows", que é uma janela simples: aparece na lista, não se encerra à força e fecha como no X.
func TestFecharDeVerdade(t *testing.T) {
	const exe = "winver.exe"
	abre(t, exe, exec.Command(exe))
	l, _ := Open()
	t.Logf("abertos: %+v", l)
	if err := Kill(t.Context(), exe); !errors.Is(err, ErrAnswered) {
		t.Fatalf("quem responde não se encerra: %v", err)
	}
	if err := Close(t.Context(), "WINVER.exe"); err != nil {
		t.Fatalf("fechar: %v", err)
	}
	if err := Close(t.Context(), exe); !errors.Is(err, ErrNotOpen) {
		t.Errorf("já fechado: %v", err)
	}
}

// Travado, é reconhecido, não fecha com jeito, e é encerrado.
func TestTravadoDeVerdade(t *testing.T) {
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c, exe := exec.Command(me), filepath.Base(me)
	c.Env = append(os.Environ(), travada+"=1")
	abre(t, exe, c)
	if !espera(20*time.Second, func() bool { return tem(t, exe, true) }) {
		t.Fatal("o Windows não deu o programa por travado")
	}
	if l, _ := Open(); !l[0].Hung || l[0].Title != "Janela travada" {
		t.Errorf("os travados vêm na frente: %+v", l)
	}
	if err := Kill(t.Context(), exe); err != nil {
		t.Fatalf("encerrar: %v", err)
	}
	if tem(t, exe, false) {
		t.Error("continua aberto")
	}
}
