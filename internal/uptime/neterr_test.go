package uptime

import (
	"net"
	"net/url"
	"strings"
	"syscall"
	"testing"
)

// traduzido é o erro como o Windows em português o escreve: só o número diz qual é.
type traduzido struct{ syscall.Errno }

func (traduzido) Error() string {
	return "Nenhuma conexão pôde ser feita porque a máquina de destino as recusou ativamente."
}
func (e traduzido) Unwrap() error { return e.Errno }

func TestFalhaDeRedePeloNumero(t *testing.T) {
	quer := map[failure]Result{
		refused: {Step: StepConnect, Reason: "recusou a conexão: o serviço parece parado", Answered: true},
		noPath:  {Step: StepConnect, Reason: "não há caminho de rede até ele"},
		cut:     {Step: StepAnswer, Reason: "fechou a conexão sem responder", Answered: true},
		blocked: {Step: StepBlocked, Reason: "o firewall desta máquina não deixou a conexão sair"},
	}
	c := daqui(nil)
	for k, r := range quer {
		if len(netFailures[k]) == 0 {
			t.Errorf("sem os números de %v neste sistema", r.Reason)
		}
		for _, n := range netFailures[k] {
			err := &url.Error{Op: "Get", URL: "https://intranet.exemplo.local/", Err: &net.OpError{Op: "dial", Net: "tcp", Err: traduzido{n}}}
			if got := c.fault(err); got != r {
				t.Errorf("%d: %+v", n, got)
			}
		}
	}
	// O que não se conhece vai como o sistema escreveu, sem o endereço.
	if got := c.fault(&url.Error{Op: "Get", URL: "https://intranet.exemplo.local/", Err: traduzido{syscall.Errno(1)<<20 | 7}}); got.Step != StepConnect || !strings.HasPrefix(got.Reason, "não respondeu: Nenhuma conexão") || strings.Contains(got.Reason, "intranet") {
		t.Errorf("%+v", got)
	}
}
