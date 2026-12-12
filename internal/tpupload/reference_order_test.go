package tpupload

import (
	"context"
	"testing"

	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

type refStore struct {
	pkgs  []store.ThirdPartyPackage
	saved string
}

func (r *refStore) SaveThirdPartyPackage(context.Context, store.ThirdPartyPackage) (bool, error) {
	return true, nil
}
func (r *refStore) ThirdPartyPackages(context.Context) ([]store.ThirdPartyPackage, error) {
	return r.pkgs, nil
}
func (r *refStore) SaveThirdPartyVersion(_ context.Context, _, _, v, _ string) error {
	r.saved = v
	return nil
}

// A referência é a maior versão guardada, qualquer que seja a ordem: um instalador de versão
// ilegível na frente não fica como "a mais nova".
func TestReferenciaComVersaoIlegivelNaFrente(t *testing.T) {
	rule := thirdparty.App{ID: "exemplo", OS: "windows", Source: &thirdparty.Source{Type: thirdparty.SourceUpload, ID: "exemplo"}}
	for _, order := range [][]string{{"build-x", "2.1.0", "2.10.1"}, {"2.10.1", "build-x", "2.1.0"}, {"2.1.0", "2.10.1", "build-x"}} {
		st := &refStore{}
		for _, v := range order {
			st.pkgs = append(st.pkgs, store.ThirdPartyPackage{AppID: "exemplo", Version: v})
		}
		if err := SaveReference(context.Background(), st, rule); err != nil || st.saved != "2.10.1" {
			t.Errorf("%v: referência %q (%v)", order, st.saved, err)
		}
	}
}
