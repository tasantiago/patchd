package netshare

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Abre de verdade, com o token de quem roda o teste: o compartilhamento administrativo desta máquina, um que
// não existe, e a leitura das unidades mapeadas do Registro.
func TestPastaDeRedeDeVerdade(t *testing.T) {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, &tok); err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	if p, d := openAs(t.Context(), tok, `\\127.0.0.1\patchd-nao-existe`); p != protocol.ShareGone {
		t.Errorf("pasta que não existe: %q %q", p, d)
	}
	if p, d := openAs(t.Context(), tok, `\\127.0.0.1\C$`); p != "" && p != protocol.ShareDenied {
		t.Errorf("C$: %q %q", p, d) // sem ser administrador, o Windows recusa: também é resposta
	}
	u, err := tok.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := u.User.Sid.String()
	if _, err := mapped("p", sid); err != nil {
		t.Errorf("as mapeadas: %v", err)
	}
	if os.Getenv("PATCHD_TEST_CORRECOES") == "" {
		t.Skip("PATCHD_TEST_CORRECOES não definido: grava uma unidade de teste no Registro (só no CI)")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Network\Q`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, `Network\Q`)
	err = k.SetStringValue("RemotePath", `\\arq01.exemplo.local\dados`)
	_ = k.Close()
	if err != nil {
		t.Fatal(err)
	}
	l, err := mapped("p", sid)
	if err != nil || len(l) != 1 || l[0].Drive != "Q:" || l[0].Host != "arq01.exemplo.local" {
		t.Errorf("%+v %v", l, err)
	}
}

// A Central lê as unidades da própria conta e liga de novo a letra que ficou desligada. No CI, com uma
// unidade de teste apontada para o compartilhamento administrativo desta máquina.
func TestPastasDaPropriaContaDeVerdade(t *testing.T) {
	if _, err := ReadOwn(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := Reconnect("X:"); err == nil {
		t.Error("uma letra que a pessoa não mapeou")
	}
	if os.Getenv("PATCHD_TEST_CORRECOES") == "" {
		t.Skip("PATCHD_TEST_CORRECOES não definido: grava uma unidade de teste no Registro (só no CI)")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Network\T`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, `Network\T`)
	err = k.SetStringValue("RemotePath", `\\127.0.0.1\C$`)
	_ = k.Close()
	if err != nil {
		t.Fatal(err)
	}
	l, err := ReadOwn(t.Context())
	if err != nil || len(l) != 1 || l[0].Drive != "T:" || !l[0].Off {
		t.Fatalf("a letra desligada: %+v %v", l, err)
	}
	if l[0].Problem != "" {
		t.Skipf("este computador não abre o próprio C$ (%s): não há o que ligar", l[0].Problem)
	}
	if err := Reconnect("T:"); err != nil {
		t.Fatalf("ligar de novo: %v", err)
	}
	defer func() {
		if out, err := exec.Command("net", "use", "T:", "/delete", "/y").CombinedOutput(); err != nil {
			t.Errorf("desligar a unidade de teste: %v %s", err, out)
		}
	}()
	if l, err := ReadOwn(t.Context()); err != nil || len(l) != 1 || l[0].Off || l[0].Problem != "" {
		t.Errorf("ligada: %+v %v", l, err)
	}
	if err := Reconnect("T:"); err != nil {
		t.Errorf("ligar a que já está ligada não é erro: %v", err)
	}
}
