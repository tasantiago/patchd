package telaremota

import (
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O INPUT do Windows: 40 bytes em 64 bits, 28 em 32 (o SendInput recusa outro tamanho).
func TestTamanhoDoInput(t *testing.T) {
	want := uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 28
	}
	if got := unsafe.Sizeof(input{}); got != want {
		t.Fatalf("INPUT com %d bytes, esperado %d", got, want)
	}
	if unsafe.Sizeof(keybdInput{}) > unsafe.Sizeof(mouseInput{}) {
		t.Fatal("KEYBDINPUT maior que o espaço do INPUT")
	}
}

// Toda tecla da lista do painel tem código.
func TestTodaTeclaTemCodigo(t *testing.T) {
	for _, k := range protocol.ScreenKeys {
		if _, vk, _, ok := vkOf(k); !ok || vk == 0 {
			t.Errorf("tecla %q sem código", k)
		}
	}
	if mods, vk, _, _ := vkOf("ctrl+c"); len(mods) != 1 || mods[0] != 0x11 || vk != 'C' {
		t.Errorf("ctrl+c: %v %x", mods, vk)
	}
	if mods, vk, _, _ := vkOf("ctrl+shift+esc"); len(mods) != 2 || mods[1] != 0x10 || vk != 0x1B {
		t.Errorf("ctrl+shift+esc: %v %x", mods, vk)
	}
}

func TestArgumentosDoAuxiliar(t *testing.T) {
	p := jobs.ScreenParams{By: "EXEMPLO\\ana souza", Mode: jobs.ScreenView, Until: time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)}
	a := HelperArgs(p)
	if strings.Join(a, "|") != "tela-auxiliar|-por|EXEMPLO\\ana souza|-modo|ver|-ate|2026-12-10T15:00:00Z" {
		t.Fatalf("%q", a)
	}
}
