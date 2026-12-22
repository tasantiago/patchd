package netshare

import (
	"os"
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
