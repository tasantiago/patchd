//go:build !windows

package sensor

import "testing"

// O Mac sem pasta compartilhada não é erro; com o Compartilhamento de Arquivos desligado, as
// pastas aparecem como paradas.
func TestPastasDoMacLigadoOuNao(t *testing.T) {
	vazio := novoMac(nil)
	vazio.resp["/usr/sbin/sharing -l"] = struct {
		out  string
		code int
	}{"", 1}
	if l, err := macSharesWith(vazio.run); err != nil || len(l.Shares) != 0 {
		t.Fatalf("sem pastas: %+v %v", l, err)
	}
	desligado := novoMac(map[string]string{"/usr/sbin/sharing -l": sharingL,
		"/bin/launchctl print-disabled system": "disabled services = {\n\t\"com.apple.smbd\" => disabled\n}\n"})
	l, err := macSharesWith(desligado.run)
	if err != nil || len(l.Shares) != 3 || len(l.Stopped) != 1 {
		t.Fatalf("desligado: %+v %v", l, err)
	}
	ligado := novoMac(map[string]string{"/usr/sbin/sharing -l": sharingL,
		"/bin/launchctl print-disabled system": "disabled services = {\n\t\"com.apple.smbd\" => enabled\n}\n"})
	if l, err := macSharesWith(ligado.run); err != nil || len(l.Stopped) != 0 {
		t.Fatalf("ligado: %+v %v", l, err)
	}
	quebrado := novoMac(nil)
	quebrado.resp["/usr/sbin/sharing -l"] = struct {
		out  string
		code int
	}{"algo inesperado", 2}
	if _, err := macSharesWith(quebrado.run); err == nil {
		t.Fatal("saída com erro e texto inesperado virou lista vazia")
	}
}
