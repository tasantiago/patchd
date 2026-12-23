package lostfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/wincom"
)

// O próprio Windows escreve o atalho; o pacote lê o que ele escreveu.
func TestAtalhoDeVerdade(t *testing.T) {
	dir := t.TempDir()
	alvo, lnk := filepath.Join(dir, "Relatório de teste.txt"), filepath.Join(dir, "atalho.lnk")
	if err := os.WriteFile(alvo, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := wincom.Do(t.Context(), func() error {
		sh, err := wincom.CreateDispatch("WScript.Shell")
		if err != nil {
			return err
		}
		defer sh.Release()
		s, err := wincom.CallObject(sh, "CreateShortcut", lnk)
		if err != nil {
			return err
		}
		defer s.Release()
		if err := wincom.Put(s, "TargetPath", alvo); err != nil {
			return err
		}
		_, err = wincom.Call(s, "Save")
		return err
	})
	if err != nil {
		t.Skipf("sem o WScript.Shell: %v", err)
	}
	b, err := os.ReadFile(lnk)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := parseLink(b)
	a, err1 := os.Stat(alvo)
	x, err2 := os.Stat(l.Target)
	t.Logf("%q %+v", l.Target, l)
	if !ok || l.Remote || l.Dir || err1 != nil || err2 != nil || !os.SameFile(a, x) {
		t.Errorf("%+v %v %v %v", l, ok, err1, err2)
	}
}

// Sem atalho nenhum, o Windows não está guardando o que se abre: é "não sei", e não "nada foi aberto".
func TestListaDosAbertosDesligada(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	win, office := filepath.Join(base, `Microsoft\Windows\Recent`), filepath.Join(base, `Microsoft\Office\Recent`)
	for _, d := range []string{win, office} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := recentLinks(t.Context()); err == nil || len(l) != 0 {
		t.Errorf("sem atalhos: %v %v", l, err)
	}
	lnk := atalho(0x20, bloco(1, false, map[int][]byte{0x10: []byte("C:\\ata.txt\x00"), 0x18: {0}}))
	if err := os.WriteFile(filepath.Join(win, "ata.lnk"), lnk, 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := recentLinks(t.Context()); len(l) != 1 || (err != nil) != untracked() {
		t.Errorf("com um do Windows: %v %v (desligada: %v)", l, err, untracked())
	}
	if err := os.WriteFile(filepath.Join(office, "ata.lnk"), lnk, 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := recentLinks(t.Context()); len(l) != 2 || err != nil {
		t.Errorf("o Office guarda os dele: %v %v", l, err)
	}
}

func TestLetraQueNaoExiste(t *testing.T) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 26 {
		path := string(rune('A'+i)) + `:\ata.txt`
		if got, quer := unplugged(path, os.ErrNotExist), mask&(1<<i) == 0; got != quer {
			t.Errorf("%s: %v", path, got)
		}
	}
	if !unplugged(`C:\ata.txt`, windows.ERROR_NOT_READY) {
		t.Error("a leitora sem o cartão")
	}
}

type shFileOp struct {
	hwnd     uintptr
	fn       uint32
	from, to *uint16
	flags    uint16
	aborted  int32
	names    uintptr
	title    *uint16
}

// E o que ele manda para a Lixeira.
func TestLixeiraDeVerdade(t *testing.T) {
	alvo := filepath.Join(t.TempDir(), "Apagado no teste do patchd.txt")
	if err := os.WriteFile(alvo, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	from, _ := windows.UTF16FromString(alvo)
	from = append(from, 0)
	const del, undo, quiet = 3, 0x40, 0x4 | 0x10 | 0x400
	op := shFileOp{fn: del, from: &from[0], flags: undo | quiet}
	if r, _, _ := shell32.NewProc("SHFileOperationW").Call(uintptr(unsafe.Pointer(&op))); r != 0 {
		t.Skipf("a Lixeira não aceitou: %#x", r)
	}
	l, err := recycleBin(t.Context())
	t.Logf("%d na Lixeira (%v)", len(l), err)
	for _, f := range l {
		if f.Name != filepath.Base(alvo) {
			continue
		}
		t.Logf("%+v", f)
		if time.Since(f.At).Abs() > time.Hour || f.Folder == "" {
			t.Errorf("%+v", f)
		}
		esvazia(t, f.Name)
		return
	}
	t.Skip("neste computador o arquivo não passou pela Lixeira")
}

// esvazia tira da Lixeira só o arquivo deste teste.
func esvazia(t *testing.T, nome string) {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	achados, _ := filepath.Glob(`C:\$Recycle.Bin\` + u.User.Sid.String() + `\$I*`)
	for _, i := range achados {
		b, _ := os.ReadFile(i)
		if p, _, ok := parseRecycled(b); ok && filepath.Base(p) == nome {
			_ = os.Remove(i)
			_ = os.Remove(filepath.Join(filepath.Dir(i), "$R"+filepath.Base(i)[2:]))
		}
	}
}
