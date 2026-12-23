package api

import (
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/softpolicy"
	"github.com/tasantiago/patchd/internal/store"
)

// No Mac, o recibo do instalador fica depois de o programa sair: ele não acusa ninguém. O aplicativo, sim.
func TestReciboDoMacNaoAcusa(t *testing.T) {
	regra := []store.SoftwareRule{{Rule: softpolicy.Rule{ID: 1, Name: "AnyDesk"}}}
	recibo := protocol.Software{Name: "com.exemplo.anydesk", Version: "8", Source: protocol.SourceMacReceipt}
	if l := matchSoftware(regra, "m", "darwin", []protocol.Software{recibo}); len(l) != 0 {
		t.Errorf("o programa já saiu: %+v", l)
	}
	app := protocol.Software{Name: "AnyDesk", Version: "8", Source: "/Applications/AnyDesk.app"}
	if l := matchSoftware(regra, "m", "darwin", []protocol.Software{recibo, app}); len(l) != 1 || l[0].Software.Source != app.Source {
		t.Errorf("com o aplicativo: %+v", l)
	}
}
