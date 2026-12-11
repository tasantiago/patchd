package api

import (
	"strings"
	"testing"
)

// A mensagem de "desligado" aponta onde o parâmetro fica de verdade (cmd/server/params.go:
// grupo Agentes, "Vizinhos na rede"). Antes apontava um grupo "Descoberta" que não existe.
func TestVizinhosDesligadoApontaOParametro(t *testing.T) {
	var b pageBase
	neighborsFlash("vizinhos-desligado", &b)
	if !strings.Contains(b.Error, "Parâmetros › Agentes › Vizinhos na rede") {
		t.Errorf("mensagem = %q", b.Error)
	}
	for _, q := range []string{"varrendo", "vizinhos-sem-chave", "vizinhos-agente", "vizinhos-indisponivel"} {
		var b pageBase
		neighborsFlash(q, &b)
		if b.Flash == "" && b.Error == "" {
			t.Errorf("%s sem mensagem", q)
		}
	}
}
