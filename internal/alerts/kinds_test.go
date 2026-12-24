package alerts

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// Sem lista, valem os avisos de fábrica; com a lista vazia (o canal em que o robô manda todos os escolhidos), nenhum.
func TestListaVaziaNaoEADeFabrica(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	if _, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\bia`, AppID: "vlc", Version: "3.0", Action: "instalar"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kinds []string
		n     int
	}{{[]string{}, 0}, {[]string{KindHelp}, 0}, {nil, 1}} {
		w := &Watcher{Store: st, Mail: &caixa{}, Kinds: c.kinds, Now: time.Now}
		if l, err := w.Preview(ctx); err != nil || len(l) != c.n {
			t.Errorf("%#v: %+v %v", c.kinds, l, err)
		}
	}
}
