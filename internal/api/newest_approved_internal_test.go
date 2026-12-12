package api

import (
	"testing"

	"github.com/tasantiago/patchd/internal/store"
)

// A aprovada mais nova mostrada no painel não depende da ordem (nem fica presa a uma
// versão ilegível na frente).
func TestAprovadaMaisNovaSemDependerDaOrdem(t *testing.T) {
	for _, order := range [][]string{{"beta", "2.1.0", "2.10.1"}, {"2.10.1", "beta", "2.1.0"}} {
		var l []store.ThirdPartyApproval
		for _, v := range order {
			l = append(l, store.ThirdPartyApproval{AppID: "exemplo", Version: v})
		}
		if got := newestApproved(l, "exemplo"); got != "2.10.1" {
			t.Errorf("%v: %q", order, got)
		}
	}
}
