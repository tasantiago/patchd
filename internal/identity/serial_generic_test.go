package identity

import "testing"

// Variantes dos textos genéricos que o dmidecode mostra em placas sem serial gravado: elas não
// identificam o computador, e duas placas assim viravam "a mesma máquina" no aviso de identidade.
func TestSerialGenericoVariantes(t *testing.T) {
	for _, s := range []string{"To be filled by OEM", "Fill By OEM", "fill by o.e.m.", "Not Available", "Default", "System Serial", "Chassis Serial"} {
		if v, ok := NormalizeSerial(s); ok {
			t.Errorf("%q aceito como serial (%q)", s, v)
		}
	}
	for _, s := range []string{"5CD1234XYZ", "PF3ABCDE", "VMware-56 4d 12 34"} {
		if _, ok := NormalizeSerial(s); !ok {
			t.Errorf("serial de verdade recusado: %q", s)
		}
	}
}
