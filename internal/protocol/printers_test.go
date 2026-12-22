package protocol

import (
	"strings"
	"testing"
)

func TestCaminhoDaImpressora(t *testing.T) {
	for p, quer := range map[string]bool{
		`\\impressao.exemplo.local\sede-2a-cor`: true, `\\SRV01\HP LaserJet (2º andar)`: true, `\\192.0.2.10\fila`: true,
		``: false, `sede-2a`: false, `\\srv`: false, `\\srv\`: false, `\\srv\a\b`: false, `\\.\pipe\x`: false, `\\?\C:\x`: false, `\\-x\y`: false,
		`//srv/fila`: false, `\\srv\fila,x`: false, "\\\\srv\\fila\n": false, `\\srv com espaço\fila`: false, `\\srv@SSL\fila`: false, `\\srv\` + strings.Repeat("x", 81): false,
	} {
		if ValidPrinterPath(p) != quer {
			t.Errorf("%q", p)
		}
	}
	if err := CheckPrinter("Colorida", `\\srv\cor`, "Sede", "2º andar", "ao lado da copa"); err != nil {
		t.Error(err)
	}
	for _, c := range [][5]string{{"", `\\srv\cor`}, {"x", `\\srv\cor`}, {"Cor", "cor"}, {"Cor", `\\srv\cor`, strings.Repeat("p", 201)}, {"Cor", `\\srv\cor`, "", strings.Repeat("p", 201)}, {"Cor", `\\srv\cor`, "", "", strings.Repeat("p", 121)}} {
		if CheckPrinter(c[0], c[1], c[2], c[3], c[4]) == nil {
			t.Errorf("%q", c)
		}
	}
}
