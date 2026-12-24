package localapi

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestPedidoDasAtualizacoesDoSistema(t *testing.T) {
	agora := time.Now()
	for _, acao := range []string{protocol.SelfServiceWindows, protocol.SelfServiceOS} {
		if err := checkRequest(Request{Op: OpRequest, Action: acao}); err != nil {
			t.Fatalf("%s sem programa: %v", acao, err)
		}
		for nome, r := range map[string]Request{
			"com programa": {Op: OpRequest, Action: acao, App: "7zip"},
			"com hora":     {Op: OpRequest, Action: acao, At: &agora},
			"com fechar":   {Op: OpRequest, Action: acao, Close: true},
		} {
			if checkRequest(r) == nil {
				t.Errorf("%s %s: aceito", acao, nome)
			}
		}
	}
}
