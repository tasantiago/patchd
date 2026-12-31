package api

import "testing"

func TestMotivoQueNaoExplica(t *testing.T) {
	for _, s := range []string{".", "..........", "           ", "aaaaaaaaaaaa", "teste teste teste", "asdfg qwerty", "motivo qualquer", "dasdasdas dasdas", "xcvbn dfghjk", "1111111111", "ok ok ok ok ok", "acesso remoto a tela", "- - - - - - -", "preciso ver a tela", "kkkkkkkkkk kkk", "chamado chamado"} {
		if !weakReason(s, 2) {
			t.Errorf("%q passou", s)
		}
	}
	for _, s := range []string{"chamado 4821", "Chamado 1234, erro ao abrir o sistema", "OS 77120", "impressora não imprime", "conferir o teste da impressora nova", "trocar o cabo do projetor", "VPN não conecta"} {
		if weakReason(s, 2) {
			t.Errorf("%q foi recusado", s)
		}
	}
	for _, s := range []string{"chamado 4821", "TV da recepção"} { // a exceção pede mais: diz qual é o computador e por que ele é assim
		if !weakReason(s, 3) {
			t.Errorf("%q bastou para uma exceção", s)
		}
	}
	for _, s := range []string{"TV da recepção, painel de senhas", "Micro da TV do saguão mostra os gráficos, sem teclado"} {
		if weakReason(s, 3) {
			t.Errorf("%q foi recusado para uma exceção", s)
		}
	}
}
