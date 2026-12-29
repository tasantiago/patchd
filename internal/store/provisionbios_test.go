package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
)

// A senha que o técnico digita (docs/bios-senha.md, seção 15): uma por ficha, que passa para a guarda uma vez só, no computador que voltou.
func testarSenhaDaFicha(t *testing.T, st contratoProvisionamento) {
	ctx, agora := context.Background(), time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"bios-velho", "bios-novo", "bios-outro"} {
		_, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: id}})
		ok(err)
	}
	img, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Windows da BIOS", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true, UpdatedAt: agora, UpdatedBy: "ana"})
	ok(err)
	ficha := func(serie, nome, maquina string) int64 {
		t.Helper()
		id, err := st.CreateProvisionOrder(ctx, provision.Order{Serial: serie, MachineID: maquina, ImageID: img, ImageName: "Windows da BIOS", Hostname: nome, CreatedAt: agora, CreatedBy: "ana"}, "")
		ok(err)
		return id
	}
	senha := func(o int64, env string, at time.Time) ProvisionBIOS {
		return ProvisionBIOS{OrderID: o, Escrow: []byte(env), EscrowKeyID: "0123456789ab", CreatedAt: at, CreatedBy: "rui"}
	}
	a := ficha("BIOS-1", "PC-BIOS-1", "bios-velho")
	if _, tem, err := st.ProvisionBIOS(ctx, a); tem || err != nil {
		t.Fatal("ficha sem senha:", tem, err)
	}
	b, criada, err := st.CreateProvisionBIOS(ctx, senha(a, "um", agora), 0)
	if err != nil || !criada || string(b.Escrow) != "um" || b.CreatedBy != "rui" || !b.CreatedAt.Equal(agora) || b.GuardID != 0 || b.ClosedAt != nil || b.MachineID != "" {
		t.Fatalf("%+v %t %v", b, criada, err)
	}
	if b, criada, err = st.CreateProvisionBIOS(ctx, senha(a, "dois", agora), 0); err != nil || criada || string(b.Escrow) != "um" {
		t.Errorf("dois cliques: vale a primeira: %+v %t %v", b, criada, err)
	}
	if l, err := st.OpenProvisionBIOS(ctx, ""); err != nil || len(l) != 0 {
		t.Errorf("ele ainda não voltou: %+v %v", l, err)
	}
	// Cancelada, vale o computador de antes; e outra ficha dele encontra a mesma senha.
	_, err = st.CancelProvisionOrder(ctx, a, "ana", "desistiram", agora)
	ok(err)
	if l, _ := st.OpenProvisionBIOS(ctx, "bios-velho"); len(l) != 1 || l[0].MachineID != "bios-velho" || l[0].OrderID != a {
		t.Errorf("cancelada: %+v", l)
	}
	c := ficha("BIOS-1", "PC-BIOS-1", "")
	if r, achou, err := st.ReusableProvisionBIOS(ctx, c); err != nil || !achou || r.OrderID != a {
		t.Fatalf("a mesma série: %+v %t %v", r, achou, err)
	}
	d := ficha("BIOS-2", "PC-BIOS-2", "bios-outro")
	if r, achou, err := st.ReusableProvisionBIOS(ctx, d); err != nil || achou {
		t.Errorf("outro computador: %+v %v", r, err)
	}
	if _, criada, err = st.CreateProvisionBIOS(ctx, senha(c, "tres", agora.Add(time.Hour)), a); err != nil || !criada {
		t.Fatal(criada, err)
	}
	if b, _, _ = st.ProvisionBIOS(ctx, a); b.ClosedAt == nil {
		t.Error("a ficha de antes ainda responde pela senha")
	}
	if l, _ := st.OpenProvisionBIOS(ctx, "bios-velho"); len(l) != 0 {
		t.Errorf("passou para a outra: %+v", l)
	}
	// Voltou: vai para a guarda, já vista, uma vez só.
	if feito, err := st.ArriveProvisionOrder(ctx, c, "bios-novo", "", "voltou", agora.Add(2*time.Hour)); err != nil || !feito {
		t.Fatal(feito, err)
	}
	if l, _ := st.OpenProvisionBIOS(ctx, ""); len(l) != 1 || l[0].MachineID != "bios-novo" {
		t.Fatalf("voltou: %+v", l)
	}
	na := BIOSPassword{MachineID: "bios-novo", Escrow: []byte("guarda"), EscrowKeyID: "0123456789ab", CreatedAt: agora.Add(3 * time.Hour), CreatedBy: "rui", Result: "digitada"}
	g, feita, err := st.AdoptProvisionBIOS(ctx, c, na)
	if err != nil || !feita || g.State != BIOSActive || g.Reveals != 1 || g.LastRevealedBy != "rui" {
		t.Fatalf("%+v %t %v", g, feita, err)
	}
	if _, feita, err := st.AdoptProvisionBIOS(ctx, c, na); feita || err != nil {
		t.Error("duas vezes:", feita, err)
	}
	if l, _ := st.BIOSPasswords(ctx, "bios-novo"); len(l) != 1 || l[0].State != BIOSActive || l[0].Reveals != 1 || l[0].LastRevealedAt == nil || l[0].Result != "digitada" {
		t.Errorf("a guarda: %+v", l)
	}
	if b, _, _ = st.ProvisionBIOS(ctx, c); b.GuardID != g.ID || b.ClosedAt != nil || b.MachineID != "bios-novo" {
		t.Errorf("a ficha: %+v", b)
	}
	if _, achou, _ := st.ReusableProvisionBIOS(ctx, a); achou {
		t.Error("a que já está na guarda não é reaproveitada")
	}
	ok(st.CloseProvisionBIOS(ctx, c, agora.Add(4*time.Hour)))
	if l, _ := st.OpenProvisionBIOS(ctx, ""); len(l) != 0 {
		t.Errorf("trocada: %+v", l)
	}
	// Quem já tem uma na guarda não perde a dela, e a da ficha não some.
	_, _, err = st.CreateProvisionBIOS(ctx, senha(d, "quatro", agora), 0)
	ok(err)
	na.MachineID = "bios-novo"
	if _, feita, err := st.AdoptProvisionBIOS(ctx, d, na); feita || err != nil {
		t.Error("por cima da que está lá:", feita, err)
	}
	if b, _, _ = st.ProvisionBIOS(ctx, d); b.GuardID != 0 || b.ClosedAt != nil {
		t.Errorf("a da ficha some: %+v", b)
	}
}
