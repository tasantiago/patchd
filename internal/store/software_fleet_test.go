package store

import (
	"cmp"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoSoftwareParque interface {
	CreateEnrollmentToken(ctx context.Context, hash []byte, note string, expiresAt time.Time, maxUses int) (int64, error)
	Enroll(ctx context.Context, tokenHash []byte, nm identity.NewMachine) ([]protocol.IdentityLink, error)
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	FleetSoftware(ctx context.Context) ([]SoftwareRow, error)
	SoftwareInstalls(ctx context.Context, osFamily string, names []string, publisher string) ([]SoftwareInstall, error)
	MacPrograms(ctx context.Context) ([]MacProgramRow, error)
}

// Os programas do parque: do inventário atual de cada máquina, sem as aposentadas.
func testarSoftwareParque(t *testing.T, st contratoSoftwareParque) {
	ctx := context.Background()
	_, tok := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, tok, "t", time.Now().Add(time.Hour), 5); err != nil {
		t.Fatal(err)
	}
	inv := func(host string, sw ...protocol.Software) string {
		t.Helper()
		m, _ := novaMaquina()
		m.Evidence.InstallID = "guid-" + host
		if _, err := st.Enroll(ctx, tok, m); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveInventory(ctx, m.ID, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + host, CollectedAt: time.Now().UTC(),
			OS: protocol.OSInfo{Family: "windows", ID: "windows", Name: "Windows 11", Hostname: host}, Software: sw}); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	lo := protocol.Software{Name: "LibreOffice 26.8.3.1", Version: "26.8.3.1", Publisher: "The Document Foundation", Scope: "machine", Uninstall: "msi",
		ProductCode: "{11111111-2222-3333-4444-555555555555}", Source: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{11111111-2222-3333-4444-555555555555}`}
	inv("pc-a", lo, protocol.Software{Name: "KB123", Version: "1", Scope: "machine", IsUpdate: true})
	twice := protocol.Software{Name: "Repetido", Version: "3", Scope: "machine"}
	inv("pc-b", lo, twice, twice)
	inv("mac-a", protocol.Software{Name: "Leitor", Version: "2.0", Scope: "machine", Source: "/Applications/Leitor.app"},
		protocol.Software{Name: "com.exemplo.leitor", Version: "2.0.0.1", Scope: "machine", Source: protocol.SourceMacReceipt})
	velha := inv("pc-c", lo)
	if _, err := st.RetireMachine(ctx, velha, "teste", "t"); err != nil {
		t.Fatal(err)
	}
	rows, err := st.FleetSoftware(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SoftwareRow{}
	for _, r := range rows {
		got[r.Name] = r
	}
	if r := got["LibreOffice 26.8.3.1"]; r.Machines != 2 || r.OSFamily != "windows" || r.Uninstall != "msi" || r.System || r.Scope != "machine" {
		t.Errorf("LibreOffice: %+v", r)
	}
	if r := got["KB123"]; !r.System || r.Machines != 1 {
		t.Errorf("atualização: %+v", r)
	}
	if r := got["Repetido"]; r.Machines != 1 {
		t.Errorf("duas vezes na mesma máquina: %+v", r)
	}
	// O recibo do instalador do Mac não é programa: continua lá depois de ele sair.
	if app, recibo := got["Leitor"], got["com.exemplo.leitor"]; app.System || app.Machines != 1 || !recibo.System || recibo.Machines != 1 {
		t.Errorf("Mac: %+v %+v", app, recibo)
	}
	ins, err := st.SoftwareInstalls(ctx, "windows", []string{"LibreOffice 26.8.3.1"}, "The Document Foundation")
	if err != nil || len(ins) != 2 || ins[0].Hostname != "pc-a" || ins[1].Hostname != "pc-b" || ins[0].Uninstall != "msi" ||
		ins[0].ProductCode != lo.ProductCode || ins[0].Source != lo.Source {
		t.Fatalf("máquinas: %+v %v", ins, err)
	}
	if ins, _ := st.SoftwareInstalls(ctx, "windows", []string{"LibreOffice 26.8.3.1"}, "Outro"); len(ins) != 0 {
		t.Error("outro fabricante")
	}
}

// Os programas dos Macs pelo nome do arquivo: só os da pasta Aplicativos e das pastas de fabricante dentro dela, dos Macs da frota.
func testarProgramasDosMacs(t *testing.T, st contratoSoftwareParque) {
	ctx := context.Background()
	_, tok := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, tok, "t", time.Now().Add(time.Hour), 5); err != nil {
		t.Fatal(err)
	}
	inv := func(host, familia string, sw ...protocol.Software) string {
		t.Helper()
		m, _ := novaMaquina()
		m.Evidence.InstallID = "guid-" + host
		if _, err := st.Enroll(ctx, tok, m); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveInventory(ctx, m.ID, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + host, CollectedAt: time.Now().UTC(),
			OS: protocol.OSInfo{Family: familia, Hostname: host}, Software: sw}); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	app := func(nome, versao, caminho string) protocol.Software {
		return protocol.Software{Name: nome, Version: versao, Publisher: "Exemplo", Scope: "machine", Source: caminho}
	}
	inv("mac-a", "darwin", app("zoom", "7.3.0 (93366)", "/Applications/zoom.us.app"), app("Editor", "1.0", "/Applications/Fabricante 2026/Editor.app"),
		app("Calculadora", "11", "/System/Applications/Calculator.app"), app("Ajudante", "1.0", "/Applications/Editor.app/Contents/Ajudante.app"), app("Fundo", "1.0", "/Applications/A/B/Fundo.app"),
		app("Escondido", "1.0", "/Applications/.escondido.app"), app("Da pessoa", "1.0", "/Users/ana.souza/Applications/Da pessoa.app"),
		app("com.exemplo", "1.0", protocol.SourceMacReceipt), app("Sem ponto", "1.0", "/Applications/Leitorxapp"))
	inv("mac-b", "darwin", app("zoom", "7.3.0 (93366)", "/Applications/zoom.us.app"), app("Bearbeiter", "1.0", "/Applications/Fabricante 2026/Editor.app"))
	inv("pc-a", "windows", app("Intruso", "1.0", "/Applications/Intruso.app"))
	velho := inv("mac-c", "darwin", app("zoom", "7.3.0 (93366)", "/Applications/zoom.us.app"))
	if _, err := st.RetireMachine(ctx, velho, "teste", "t"); err != nil {
		t.Fatal(err)
	}
	rows, err := st.MacPrograms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(rows, func(x, y MacProgramRow) int { return cmp.Or(cmp.Compare(x.File, y.File), cmp.Compare(x.Name, y.Name)) })
	quer := []MacProgramRow{{"Editor", "Bearbeiter", "Exemplo", "1.0", 1}, {"Editor", "Editor", "Exemplo", "1.0", 1}, {"zoom.us", "zoom", "Exemplo", "7.3.0 (93366)", 2}}
	if !slices.Equal(rows, quer) {
		t.Errorf("%+v, e devia ser %+v", rows, quer)
	}
}

func TestSoftwareParqueMemoria(t *testing.T) {
	testarSoftwareParque(t, NewMemory())
	testarProgramasDosMacs(t, NewMemory())
}

func TestProgramasDosMacsPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarProgramasDosMacs(t, NewPostgres(pool))
}

func TestSoftwareParquePostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarSoftwareParque(t, NewPostgres(pool))
}
