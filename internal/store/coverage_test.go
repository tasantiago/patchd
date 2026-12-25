package store

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/coverage"
)

type contratoLista interface {
	SaveCoverageList(ctx context.Context, l CoverageList) error
	CoverageList(ctx context.Context) (CoverageList, bool, error)
	DeleteCoverageList(ctx context.Context) (bool, error)
	SaveCoverageExemption(ctx context.Context, e CoverageExemption) (bool, error)
	CoverageExemptions(ctx context.Context) ([]CoverageExemption, error)
	DeleteCoverageExemption(ctx context.Context, name string) (bool, error)
}

// Os dispensados: em ordem, um por nome, com teto.
func testarDispensados(t *testing.T, st contratoLista) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	dispensa := func(nome, motivo string) bool {
		t.Helper()
		ok, err := st.SaveCoverageExemption(ctx, CoverageExemption{Name: nome, Reason: motivo, By: "ana", At: agora})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for i := range MaxCoverageExemptions {
		if nome := fmt.Sprintf("srv-%04d", MaxCoverageExemptions-i); !dispensa(nome, "") {
			t.Fatalf("%s não coube", nome)
		}
	}
	if dispensa("totem", "") || !dispensa("srv-0002", strings.Repeat("ç", 300)) { // um a mais não cabe; o motivo novo de quem já está, sim
		t.Error("o teto")
	}
	l, err := st.CoverageExemptions(ctx)
	if err != nil || len(l) != MaxCoverageExemptions || l[0].Name != "srv-0001" || !reflect.DeepEqual(l[1], CoverageExemption{Name: "srv-0002", Reason: strings.Repeat("ç", 100), By: "ana", At: agora}) {
		t.Fatalf("%d na lista, %+v %v", len(l), l[:min(2, len(l))], err)
	}
	for _, havia := range []bool{true, false} {
		if ok, err := st.DeleteCoverageExemption(ctx, "srv-0002"); ok != havia || err != nil {
			t.Errorf("voltar a contar: %t %v", ok, err)
		}
	}
	if !dispensa("srv-*", "servidores") {
		t.Error("sobrou lugar")
	}
	if l, err := st.CoverageExemptions(ctx); err != nil || len(l) != MaxCoverageExemptions || l[0].Name != "srv-*" {
		t.Errorf("a ordem: %+v %v", l[0], err)
	}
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

func TestListaDeConferenciaMemoria(t *testing.T) {
	testarLista(t, NewMemory())
	testarDispensados(t, NewMemory())
}

func TestListaDeConferenciaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarLista(t, NewPostgres(pool))
	testarDispensados(t, NewPostgres(pool))
}
