package texto

import "testing"

func TestModeloSemRepetir(t *testing.T) {
	for _, c := range [][3]string{
		{"HP", "HP ProDesk 600 G5", "HP ProDesk 600 G5"}, {"Hewlett-Packard", "HP Compaq 6005 Pro", "HP Compaq 6005 Pro"}, {"Dell Inc.", "OptiPlex 7090", "Dell Inc. OptiPlex 7090"},
		{"LENOVO", "Lenovo V14", "Lenovo V14"}, {"LENOVO", "10T8S0AB00", "LENOVO 10T8S0AB00"}, {"", "Modelo X", "Modelo X"}, {"HP", "", "HP"}, {" ", " ", ""}, {"HP", "HPE ProLiant", "HP HPE ProLiant"},
	} {
		if g := Model(c[0], c[1]); g != c[2] {
			t.Errorf("%q + %q: %q, quero %q", c[0], c[1], g, c[2])
		}
	}
}
