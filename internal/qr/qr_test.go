package qr

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func bitsOf(c *Code) string {
	var b strings.Builder
	for y := range c.Size {
		for x := range c.Size {
			if c.Dark(x, y) {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
	}
	return b.String()
}

// TestIgualAReferencia: as matrizes batem módulo a módulo com uma implementação de referência
// independente (python-qrcode, nível M, a mesma máscara). Na escrita do pacote, a comparação
// cobriu as versões 1 a 10 com as 8 máscaras; aqui ficam três, pelo resumo SHA-256.
func TestIgualAReferencia(t *testing.T) {
	for _, c := range []struct {
		data       string
		mask, ver  int
		sha256Bits string
	}{
		{"patchd", 2, 1, "5a00ea03cd9cff00d3916621c96cd1094e85af9944ade874582d7e8d835957ad"},
		{"otpauth://totp/patchd:EXEMPLO%5Cana.souza?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=patchd", 5, 6, "828dbd3f80cfff100a801f1580273d9bc2f642c1782f64d8dcd81d9d7502644b"},
		{strings.Repeat("q", MaxBytes), 6, 10, "7b9eca918ad27c539569301fbc83173e27cbee5f7c86be1d518b9371634046fc"},
	} {
		q, err := encode([]byte(c.data), c.mask)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(bitsOf(q)))
		if q.Version != c.ver || q.Size != c.ver*4+17 || hex.EncodeToString(sum[:]) != c.sha256Bits {
			t.Errorf("%d bytes, máscara %d: versão %d, resumo %x", len(c.data), c.mask, q.Version, sum)
		}
	}
}

func TestLimitesEMascara(t *testing.T) {
	if _, err := Encode([]byte(strings.Repeat("x", MaxBytes+1))); err == nil {
		t.Error("passou do máximo")
	}
	q, err := Encode([]byte("otpauth://totp/patchd:ana?secret=JBSWY3DPEHPK3PXP&issuer=patchd"))
	if err != nil || q.Mask < 0 || q.Mask > 7 {
		t.Fatalf("%v %+v", err, q)
	}
	// A máscara escolhida é a de menor penalidade.
	best := -1
	for m := range 8 {
		c, _ := encode([]byte("otpauth://totp/patchd:ana?secret=JBSWY3DPEHPK3PXP&issuer=patchd"), m)
		if p := c.penalty(); best < 0 || p < best {
			best = p
		}
	}
	if q.penalty() != best {
		t.Errorf("penalidade %d, a menor é %d", q.penalty(), best)
	}
}

func TestSVG(t *testing.T) {
	q, _ := Encode([]byte("patchd"))
	s := q.SVG("QR do autenticador")
	if !strings.HasPrefix(s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 29 29"`) || strings.Contains(s, "style") ||
		!strings.Contains(s, "<title>QR do autenticador</title>") || !strings.HasSuffix(s, `"/></svg>`) {
		t.Errorf("svg: %s", s)
	}
}
