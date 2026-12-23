package diskkey

import (
	"errors"
	"testing"

	"github.com/tasantiago/patchd/internal/machinebox"
)

const chave = "ABCD-1234-EFGH-5678-JKLM-90NP"

func TestGuardaDaChave(t *testing.T) {
	priv, _ := machinebox.Generate()
	pub, _ := machinebox.Public(priv)
	env, err := Seal(pub, "mac-1", chave)
	if err != nil {
		t.Fatal(err)
	}
	if k, err := Open(priv, "mac-1", env); err != nil || k != chave {
		t.Errorf("%q %v", k, err)
	}
	if k, err := Open(priv, "mac-2", env); !errors.Is(err, ErrOtherMachine) || k != "" {
		t.Errorf("de outro computador: %q %v", k, err)
	}
	outra, _ := machinebox.Generate()
	if _, err := Open(outra, "mac-1", env); !errors.Is(err, machinebox.ErrOpen) {
		t.Errorf("outra guarda: %v", err)
	}
	for nome, conteudo := range map[string]string{"sem o computador": chave, "não é uma chave": "mac-1\nx"} {
		e, _ := machinebox.Seal(pub, PurposeEscrow, []byte(conteudo))
		if _, err := Open(priv, "mac-1", e); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	for _, id := range []string{"", "mac\n1", "mac\x001"} {
		if _, err := Seal(pub, id, chave); err == nil {
			t.Errorf("aceitou o computador %q", id)
		}
	}
	for _, k := range []string{"", "ABCD-1234-EFGH-5678-JKLM", chave + "-ABCD", "abcd-1234-efgh-5678-jklm-90np", chave + "\n", " " + chave, "ABCD12-34-EFGH-5678-JKLM-90NP"} {
		if _, err := Seal(pub, "mac-1", k); !errors.Is(err, ErrFormat) {
			t.Errorf("aceitou a chave %q: %v", k, err)
		}
	}
}
