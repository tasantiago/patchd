package localadmin

import (
	"context"
	"os"
	"testing"
)

// Só da sonda: põe a senha de verdade na conta, no computador em que roda.
func TestSondaConta(t *testing.T) {
	if os.Getenv("SONDA_CONTA") == "" {
		t.Skip()
	}
	d, err := linux.set(context.Background(), os.Getenv("SONDA_CONTA"), os.Getenv("SONDA_PW"), nil)
	t.Logf("resultado: %q erro: %v recusa geral: %q", d, err, linux.refusal())
}
