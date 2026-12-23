package ease

import (
	"os"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// No Windows de verdade do CI, que some no fim: cada recurso é ligado como o atalho o ligaria, lido e desligado; e o
// teclado é trocado pelo do Brasil.
func TestDesligaDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("muda as configurações da conta: só no CI")
	}
	ctx := t.Context()
	turnedOff := func(what string) {
		if !Read(ctx).Has(what) {
			t.Errorf("%s: ligado, e a leitura não vê", what)
		}
		if err := Off(ctx, what); err != nil || Read(ctx).Has(what) {
			t.Errorf("%s: não desligou: %v", what, err)
		}
	}
	for what, x := range switches {
		b, err := parameters(x.get, x.words)
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		b[1] |= 1
		if r, _, err := procParams.Call(uintptr(x.get+1), uintptr(b[0]), uintptr(unsafe.Pointer(&b[0])), tellThem); r == 0 {
			t.Logf("%s: este Windows não deixou ligar: %v", what, err)
			continue
		}
		turnedOff(what)
	}
	if r, _, err := procParams.Call(setButtonSwap, 1, 0, tellThem); r == 0 {
		t.Logf("os botões: %v", err)
	} else {
		turnedOff(Swapped)
	}
	id, _ := windows.UTF16PtrFromString("00010416")
	h, _, err := user32.NewProc("LoadKeyboardLayoutW").Call(uintptr(unsafe.Pointer(id)), 0)
	s := Read(ctx)
	t.Logf("carregado %x (%v): %+v e %+v", h, err, s.Layout, s.Others)
	i := slices.IndexFunc(s.Others, func(l Layout) bool { return l.Name == "Português (Brasil ABNT2)" && l.Ours })
	if h == 0 || i < 0 {
		t.Skip("este Windows não carregou o teclado do Brasil")
	}
	want := s.Others[i]
	if err := Use(ctx, want.ID); err != nil {
		t.Errorf("trocar: %v", err)
	}
	if s = Read(ctx); s.Layout == nil || *s.Layout != want {
		t.Logf("a janela em uso não trocou (no CI pode não haver uma): %+v", s.Layout)
	}
}
