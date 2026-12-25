package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/coverage"
)

type contratoLista interface {
	SaveCoverageList(ctx context.Context, l CoverageList) error
	CoverageList(ctx context.Context) (CoverageList, bool, error)
	DeleteCoverageList(ctx context.Context) (bool, error)
}

// Uma lista só: a nova toma o lugar da anterior, e apagar deixa sem nenhuma.
func testarLista(t *testing.T, st contratoLista) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	if _, ok, err := st.CoverageList(ctx); ok || err != nil {
		t.Fatal(ok, err)
	}
	uso := agora.AddDate(0, 0, -3)
	for _, l := range []CoverageList{
		{Items: []coverage.Item{{Name: "PC-1"}, {Tombo: "77001"}}, Source: "ad.csv", By: "ana", At: agora.Add(-time.Hour), Disabled: 4},
		{Items: []coverage.Item{{Name: "PC-2", Serial: "PF3X9K2", System: "Windows 11", LastUsed: &uso}}, Columns: "Name, LastLogonDate", By: "rui.lima", At: agora},
	} {
		if err := st.SaveCoverageList(ctx, l); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := st.CoverageList(ctx); !ok || err != nil || !reflect.DeepEqual(got, l) {
			t.Errorf("gravei %+v, veio %+v %t %v", l, got, ok, err)
		}
	}
	for _, havia := range []bool{true, false} {
		if ok, err := st.DeleteCoverageList(ctx); ok != havia || err != nil {
			t.Errorf("apagar: %t %v", ok, err)
		}
	}
	if _, ok, err := st.CoverageList(ctx); ok || err != nil {
		t.Error(ok, err)
	}
}

func TestListaDeConferenciaMemoria(t *testing.T) { testarLista(t, NewMemory()) }

func TestListaDeConferenciaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarLista(t, NewPostgres(pool))
}
