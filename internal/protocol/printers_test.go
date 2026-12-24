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

// O endereço vira argumento de comando do agente, como root: só o que é de impressora, e o que falta se completa.
func TestEnderecoDaImpressora(t *testing.T) {
	for p, quer := range map[string]string{
		"ipp://192.0.2.10": "ipp://192.0.2.10/ipp/print", "ipp://192.0.2.10/": "ipp://192.0.2.10/ipp/print", "IPPS://Copa.Exemplo.Local:8631": "ipps://copa.exemplo.local:8631/ipp/print",
		"ipp://srv/printers/Colorida_3": "ipp://srv/printers/Colorida_3", "ipp://192.0.2.10/ipp/print/": "ipp://192.0.2.10/ipp/print",
	} {
		if !ValidPrinterURI(p) || PrinterPath(p) != quer || PrinterPath(PrinterPath(p)) != quer {
			t.Errorf("%q: %v %q", p, ValidPrinterURI(p), PrinterPath(p))
		}
		if !PrinterFits("linux", p) || PrinterFits("windows", p) || PrinterFits("darwin", p) {
			t.Errorf("%q: para quem?", p)
		}
		if err := CheckPrinter("Copa", p, "", "", ""); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{"", "ipp://", "ipp:///x", "http://192.0.2.10/ipp/print", "ipp://-x/ipp", "ipp://ana@srv/ipp", "ipp://ana:senha@srv/ipp", "ipp://srv/a?b=c", "ipp://srv/a#b", "ipp://srv/a b", "ipp://srv/%41",
		"ipp://srv/../x", "ipp://srv:123456/x", "ipp://srv/x\n", " ipp://srv/x", "-o", "file:/etc/passwd", "ipp://srv/" + strings.Repeat("x", 122)} {
		if ValidPrinterURI(p) || PrinterFits("linux", p) || PrinterPath(p) != p || CheckPrinter("Copa", p, "", "", "") == nil {
			t.Errorf("%q passou", p)
		}
	}
	if !PrinterFits("windows", `\\srv\cor`) || PrinterFits("linux", `\\srv\cor`) {
		t.Error("a fila é do Windows")
	}
}
