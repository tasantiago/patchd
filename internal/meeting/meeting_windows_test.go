package meeting

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// No Windows do CI, um uso de microfone gravado como o Windows grava aparece, e some quando
// termina. Só no CI: escreve (e apaga) uma chave na conta que roda o teste.
func TestInCallNoRegistro(t *testing.T) {
	_ = Presenting() // só não pode falhar
	if os.Getenv("CI") == "" {
		t.Skip("escreve no registro da conta: só no CI")
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if sid := u.User.Sid.String(); !userSID(sid) {
		t.Skipf("a conta do CI não é de pessoa: %s", sid)
	}
	const path = consentKey + `microphone\NonPackaged\C:#patchd-teste.exe`
	if InCall() {
		t.Skip("já há um microfone em uso nesta máquina")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path[1:], registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = registry.DeleteKey(registry.CURRENT_USER, path[1:]) }()
	defer k.Close()
	now := func() uint64 { return uint64(time.Now().UnixNano()/100) + 116444736000000000 }
	if err := k.SetQWordValue("LastUsedTimeStart", now()); err != nil {
		t.Fatal(err)
	}
	if err := k.SetQWordValue("LastUsedTimeStop", 0); err != nil {
		t.Fatal(err)
	}
	if !InCall() {
		t.Error("microfone em uso: não viu")
	}
	if err := k.SetQWordValue("LastUsedTimeStop", now()); err != nil {
		t.Fatal(err)
	}
	if InCall() {
		t.Error("o uso terminou, e ainda diz que há reunião")
	}
}
