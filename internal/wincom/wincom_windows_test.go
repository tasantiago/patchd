package wincom

import (
	"context"
	"testing"
	"time"
)

// Leituras seguidas, cada uma com a sua thread: a de agora não pode pegar o COM sendo
// desmontado pela anterior (CO_E_SERVER_STOPPING, visto no CI do Windows Server).
func TestLeiturasSeguidas(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for i := range 40 {
		err := Do(ctx, func() error {
			l, err := CreateDispatch("WbemScripting.SWbemLocator")
			if err == nil {
				l.Release()
			}
			return err
		})
		if err != nil {
			t.Fatalf("leitura %d: %v", i, err)
		}
	}
}
