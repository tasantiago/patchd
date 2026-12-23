package diag

import (
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O que este Windows acha da saída para a internet: lido dele, sem mandar nada para fora.
func TestInternetDeVerdade(t *testing.T) {
	t0 := time.Now()
	got := winInternet(t.Context())
	t.Logf("%q em %v", got, time.Since(t0).Round(time.Millisecond))
	if got == "" {
		t.Skip("este Windows não disse")
	}
	if !slices.Contains([]string{protocol.DiagInternetOK, protocol.DiagInternetPortal, protocol.DiagInternetNone}, got) {
		t.Error(got)
	}
}
