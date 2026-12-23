package store

import (
	"context"
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A triagem dos duplicados no PostgreSQL: o mesmo programa com versões diferentes na mesma
// máquina volta; o x64 e o x86, o programa sozinho, os componentes do sistema e as máquinas de
// outro sistema não.
func TestTriagemDosDuplicadosNoBanco(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	pg := NewPostgres(pool)
	soft := []protocol.Software{
		{Name: "Java 8 Update 351 (64-bit)", Version: "8.0.3510.10", Publisher: "Oracle", Scope: "machine", Arch: "x64", Uninstall: "msi", Source: "k1", ProductCode: "{A}"},
		{Name: "Java 8 Update 361 (64-bit)", Version: "8.0.3610.9", Publisher: "Oracle", Scope: "machine", Arch: "x64", Uninstall: "msi", Source: "k2"},
		{Name: "Zoom Workplace (64-bit)", Version: "6.1.0", Publisher: "Zoom", Scope: "machine", Arch: "x64", Source: "z1"},
		{Name: "Zoom Workplace 6.2.5", Version: "6.2.5", Publisher: "Zoom", Scope: "user", Arch: "x64", Source: "z2", User: "S-1-5-21-1-2-3-1001"},
		{Name: "Microsoft Visual C++ 2015-2022 Redistributable (x64) - 14.38.33135", Version: "14.38.33135", Publisher: "Microsoft Corporation", Scope: "machine", Arch: "x64", Source: "vc64"},
		{Name: "Microsoft Visual C++ 2015-2022 Redistributable (x86) - 14.38.33135", Version: "14.38.33135", Publisher: "Microsoft Corporation", Scope: "machine", Arch: "x86", Source: "vc86"},
		{Name: "Office 16 Click-to-Run Extensibility Component", Version: "16.0.1", Publisher: "Microsoft Corporation", Scope: "machine", Arch: "x64", Source: "o1", SystemComponent: true},
		{Name: "Office 16 Click-to-Run Extensibility Component", Version: "16.0.2", Publisher: "Microsoft Corporation", Scope: "machine", Arch: "x64", Source: "o2", SystemComponent: true},
		{Name: "7-Zip 24.09 (x64)", Version: "24.09", Publisher: "Igor Pavlov", Scope: "machine", Arch: "x64", Source: "7z"},
	}
	if _, err := pg.SaveInventory(ctx, "win-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{Family: "windows", Hostname: "pc-1"}, Software: soft}); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.SaveInventory(ctx, "lnx-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "b", OS: protocol.OSInfo{Family: "linux", Hostname: "srv"}, Software: soft[:2]}); err != nil {
		t.Fatal(err)
	}
	// Os recibos dos instaladores do Mac se repetem a cada versão: não são programas duplicados.
	recibos := protocol.InventoryReport{SchemaVersion: 1, Hash: "c", OS: protocol.OSInfo{Family: "darwin", Hostname: "mac"}, Software: []protocol.Software{
		{Name: "com.exemplo.suite.2025", Version: "1", Scope: "machine", Source: protocol.SourceMacReceipt}, {Name: "com.exemplo.suite.2026", Version: "2", Scope: "machine", Source: protocol.SourceMacReceipt}}}
	mem := NewMemory()
	for nome, st := range map[string]interface {
		SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
		SoftwareDuplicates(ctx context.Context, osFamily string) ([]SoftwareEntry, error)
	}{"banco": pg, "memória": mem} {
		if _, err := st.SaveInventory(ctx, "mac-1", recibos); err != nil {
			t.Fatal(err)
		}
		if l, err := st.SoftwareDuplicates(ctx, "darwin"); err != nil || len(l) != 0 {
			t.Errorf("%s: recibos: %+v %v", nome, l, err)
		}
	}
	got, err := pg.SoftwareDuplicates(ctx, "windows")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got {
		if e.MachineID != "win-1" || e.Hostname != "pc-1" {
			t.Errorf("máquina: %+v", e)
		}
		names = append(names, e.Source)
	}
	slices.Sort(names)
	if want := []string{"k1", "k2", "z1", "z2"}; !slices.Equal(names, want) {
		t.Fatalf("triagem: %v, quer %v", names, want)
	}
	i := slices.IndexFunc(got, func(e SoftwareEntry) bool { return e.Source == "k1" })
	if e := got[i]; e.Version != "8.0.3510.10" || e.Scope != "machine" || e.Arch != "x64" || e.Uninstall != "msi" || e.ProductCode != "{A}" || e.Publisher != "Oracle" {
		t.Errorf("campos: %+v", e)
	}
	// Os pedidos em aberto, por máquina.
	open, err := pg.OpenJobPayloads(ctx, "desinstalar")
	if err != nil || len(open) != 0 {
		t.Errorf("sem jobs: %v %v", open, err)
	}
}
