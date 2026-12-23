package store

import (
	"context"
	"testing"
	"time"
)

func testarSenhaDeHoje(t *testing.T, st interface {
	MacSupportPassword(ctx context.Context, account string) (MacSupportPassword, bool, error)
	SetMacSupportPassword(ctx context.Context, m MacSupportPassword) error
	DeleteMacSupportPassword(ctx context.Context, account string) (bool, error)
}) {
	ctx, agora := t.Context(), time.Now().UTC().Truncate(time.Microsecond)
	le := func(conta, quer string) {
		t.Helper()
		m, ok, err := st.MacSupportPassword(ctx, conta)
		if err != nil || ok != (quer != "") || string(m.Escrow) != quer || ok && (m.Account != conta || m.SetBy != "ana" || !m.SetAt.Equal(agora) || m.EscrowKeyID != "k1") {
			t.Errorf("%s: %+v %v %v, quero %q", conta, m, ok, err, quer)
		}
	}
	le("suporte", "")
	for _, x := range [][2]string{{"suporte", "um"}, {"ti", "outra"}, {"suporte", "dois"}} {
		if err := st.SetMacSupportPassword(ctx, MacSupportPassword{Account: x[0], Escrow: []byte(x[1]), EscrowKeyID: "k1", SetAt: agora, SetBy: "ana"}); err != nil {
			t.Fatal(err)
		}
	}
	le("suporte", "dois")
	for _, quer := range []bool{true, false} {
		if ok, err := st.DeleteMacSupportPassword(ctx, "suporte"); err != nil || ok != quer {
			t.Errorf("apagar: %v %v", ok, err)
		}
	}
	le("suporte", "")
	le("ti", "outra")
}

func TestSenhaDeHojeMemoria(t *testing.T) { testarSenhaDeHoje(t, NewMemory()) }

func TestSenhaDeHojePostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarSenhaDeHoje(t, NewPostgres(pool))
}
