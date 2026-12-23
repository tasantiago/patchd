package errcode

import "testing"

// O Windows explica os códigos que não estão no dicionário, cada um da lista em que ele mora.
func TestOWindowsExplicaDeVerdade(t *testing.T) {
	for _, v := range []uint32{5, 0x80070005, 1603, 2221, 12029, 0xc0000022, 0xc0000005, 691, 0x80240022} {
		s := System(v)
		t.Logf("%d (0x%x): %s", v, v, s)
		if v < 0xc0000000 && v != 691 && v != 0x80240022 && len(s) < 5 { // os outros dependem da edição do Windows
			t.Errorf("0x%x: %q", v, s)
		}
	}
	for _, v := range []uint32{0x8abcdef1, 0xc0fffffe, 99999999} {
		if s := System(v); s != "" {
			t.Errorf("0x%x: inventou %q", v, s)
		}
	}
}
