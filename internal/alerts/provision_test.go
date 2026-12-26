package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// Um e-mail por situação da ficha: a que espera autorização, a que voltou, a entregue; a cancelada e a velha não saem; não repete.
func TestAvisoDoProvisionamento(t *testing.T) {
	ctx := context.Background()
	st, cx, agora := store.NewMemory(), &caixa{}, time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindProvision}, PublicURL: "https://patchd.exemplo.local", Now: func() time.Time { return agora }}
	if _, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Imagem", OS: provision.Windows, Kind: provision.KindWindows, UpdatedAt: agora}); err != nil {
		t.Fatal(err)
	}
	abre := func(nome, tombo string, at time.Time) int64 {
		t.Helper()
		id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: tombo, ImageID: 1, ImageName: "Windows 11 Pro", Hostname: nome, Unit: "PROTOCOLO", Reason: "motivo que fica no painel", CreatedAt: at}, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := abre("PC-1", "1", agora)
	abre("PC-VELHO", "2", agora.Add(-10*24*time.Hour))
	c := abre("PC-CANCELADO", "3", agora)
	if ok, err := st.CancelProvisionOrder(ctx, c, "ana", "desistiu", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}
	passa := func(quer int) string {
		t.Helper()
		antes := len(cx.msgs)
		if n, err := w.Step(ctx); n != quer || err != nil {
			t.Fatalf("%d avisos, %v", n, err)
		}
		return strings.Join(cx.msgs[antes:], "\n")
	}
	m := passa(1)
	for _, quer := range []string{"PC-1: espera autorização para formatar · Windows 11 Pro · PROTOCOLO", "https://patchd.exemplo.local/painel/provisionamento"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q:\n%s", quer, m)
		}
	}
	for _, nao := range []string{"PC-VELHO", "PC-CANCELADO", "motivo que fica"} {
		if strings.Contains(m, nao) {
			t.Errorf("com %q:\n%s", nao, m)
		}
	}
	passa(0)
	if ok, err := st.ArriveProvisionOrder(ctx, a, "m1", "", "", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if m := passa(1); !strings.Contains(m, "PC-1: voltou formatado, falta entregar") {
		t.Errorf("a volta:\n%s", m)
	}
	passa(0)
}
