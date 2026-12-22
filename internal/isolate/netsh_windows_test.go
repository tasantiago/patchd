package isolate

import (
	"context"
	"net/netip"
	"testing"

	"golang.org/x/sys/windows"
)

// O netsh de verdade aceita as regras como as escrevemos, troca uma leva pela outra e apaga tudo.
// As regras entram desligadas (enable=no): a rede de quem roda o teste não muda.
func TestNetshDeVerdade(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("precisa de administrador")
	}
	w := newFirewall().(winFirewall)
	ps, err := w.profiles()
	if err != nil || len(ps) != 3 {
		t.Fatalf("ler o firewall: %+v %v", ps, err)
	}
	t.Logf("firewall: %+v; recusa: %q", ps, w.Refusal())
	w.enable = "no"
	w.profiles = func() ([]winProfile, error) { return nil, nil } // nem liga o que estiver desligado
	ctx := t.Context()
	if w.Active(ctx) {
		t.Skip("esta máquina tem regras de isolamento: o teste não mexe nelas")
	}
	t.Cleanup(func() { _ = w.Remove(context.Background(), nil) })
	p := Plan{Servers: []netip.AddrPort{ap("192.0.2.10:8443"), ap("[2001:db8::10]:443")}, DNS: []netip.Addr{ip("192.0.2.53"), ip("2001:db8::53")}}.Normalize()
	for range 2 {
		if _, err := w.Apply(ctx, p); err != nil {
			t.Fatal(err)
		}
		if !w.Active(ctx) {
			t.Fatal("as regras não estão lá")
		}
	}
	if err := w.Remove(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if w.Active(ctx) {
		t.Fatal("as regras ficaram")
	}
}
