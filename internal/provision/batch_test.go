package provision

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlanilhaDoLote(t *testing.T) {
	l, err := ParseBatch("Patrimônio;Nº de série;Nome na rede;Setor;Prédio;Sala;Quem vai usar;Chamado;Imagem;Coluna à toa\n0041200;abc 1200;PC-041200;Protocolo;Sede;712;Ana de Souza;CH-1;Windows 11 Pro 25H2;x\n;;;Só o setor;;;;;;\n;ZZZ9;;;;;;;;\n")
	if err != nil || len(l) != 2 {
		t.Fatalf("%v %+v", err, l)
	}
	if q := (BatchRow{Line: 2, Tombo: "41200", Serial: "abc 1200", Hostname: "PC-041200", Building: "Sede", Room: "712", Unit: "Protocolo", Person: "Ana de Souza", Ticket: "CH-1", Image: "Windows 11 Pro 25H2"}); l[0] != q {
		t.Errorf("%+v", l[0])
	}
	if l[1].Serial != "ZZZ9" || l[1].Line != 4 {
		t.Errorf("%+v", l[1])
	}
	// Copiado da planilha, vem com tabulação; sem cabeçalho, é um por linha.
	if l, err = ParseBatch("Tombo\tSetor\n41200\tProtocolo, 2º andar\n"); err != nil || len(l) != 1 || l[0].Unit != "Protocolo, 2º andar" {
		t.Errorf("%v %+v", err, l)
	}
	if l, err = ParseBatch("41200\n\nPC-041201\nABC1202"); err != nil || len(l) != 3 || l[1].Any != "PC-041201" {
		t.Errorf("%v %+v", err, l)
	}
	muitos := strings.Builder{}
	for i := range MaxBatch + 1 {
		fmt.Fprintf(&muitos, "%d\n", 1000+i)
	}
	for nome, s := range map[string]string{"vazia": " \n", "sem o computador": "Setor;Sala\nA;1", "colunas sem nome": "41200;PROTOCOLO\n", "só cabeçalho": "Tombo;Setor\n", "longa": muitos.String()} {
		if l, err := ParseBatch(s); err == nil {
			t.Errorf("%s: aceitou %+v", nome, l)
		}
	}
}
