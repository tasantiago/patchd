package totp

import (
	"strings"
	"testing"
	"time"
)

// Os vetores da RFC 6238 (apêndice B, SHA-1, 8 dígitos) e da RFC 4226 (apêndice D, 6 dígitos).
func TestVetoresDasRFCs(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, quer := range map[int64]string{59: "94287082", 1111111109: "07081804", 1111111111: "14050471",
		1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130"} {
		if c := code(secret, Step(time.Unix(unix, 0)), 8); c != quer {
			t.Errorf("T=%d: %s, quer %s", unix, c, quer)
		}
	}
	for step, quer := range []string{"755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"} {
		if c := Code(secret, int64(step)); c != quer {
			t.Errorf("contador %d: %s, quer %s", step, c, quer)
		}
	}
}

func TestConferencia(t *testing.T) {
	s := NewSecret()
	agora := time.Unix(1_900_000_000, 0)
	st := Step(agora)
	for d := int64(-1); d <= 1; d++ {
		if got, ok := Verify(s, Code(s, st+d), agora); !ok || got != st+d {
			t.Errorf("folga %d: %d %v", d, got, ok)
		}
	}
	if _, ok := Verify(s, Code(s, st+2), agora); ok {
		t.Error("dois passos à frente aceito")
	}
	if _, ok := Verify(s, Code(s, st-2), agora); ok {
		t.Error("dois passos atrás aceito")
	}
	c := Code(s, st)
	if _, ok := Verify(s, " "+c[:3]+" "+c[3:]+" ", agora); !ok {
		t.Error("com espaços recusado")
	}
	for _, ruim := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := Verify(s, ruim, agora); ok {
			t.Errorf("%q aceito", ruim)
		}
	}
}

func TestTextoEURI(t *testing.T) {
	s := []byte("12345678901234567890")
	if tx := Text(s); tx != "GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ" {
		t.Errorf("texto: %s", tx)
	}
	u := URI(s, "patchd", `EXEMPLO\ana.souza`)
	if !strings.HasPrefix(u, "otpauth://totp/patchd:EXEMPLO%5Cana.souza?") || !strings.Contains(u, "secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ") ||
		!strings.Contains(u, "issuer=patchd") || !strings.Contains(u, "digits=6") || !strings.Contains(u, "period=30") {
		t.Errorf("uri: %s", u)
	}
	if len(NewSecret()) != SecretLen {
		t.Error("tamanho do segredo")
	}
}
