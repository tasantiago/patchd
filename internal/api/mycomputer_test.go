package api_test

import (
	"encoding/json"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O servidor só diz se a aba aparece e se o ícone avisa.
func TestMeuComputadorNaLoja(t *testing.T) {
	par := parametrosFixos{}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	for valor, quer := range map[string]string{"": "", "0": "", "ligado": protocol.MyComputerOn, "avisos": protocol.MyComputerBalloon, "tudo": ""} {
		par[api.MyComputerKey] = valor
		var cat protocol.SelfServiceCatalog
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
		if err := json.Unmarshal(envia(h, "POST", protocol.SelfServiceCatalogPath, cred, b).Body.Bytes(), &cat); err != nil || cat.MyComputer != quer {
			t.Errorf("%q: %q %v", valor, cat.MyComputer, err)
		}
	}
}
