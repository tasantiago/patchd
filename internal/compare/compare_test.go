package compare

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestNomeSemVersao(t *testing.T) {
	for _, c := range [][3]string{{"Java 8 Update 411 (8.0.4110.9)", "8.0.4110.9", "java 8 update 411"}, {"Navegador (x64 pt-BR)", "128.0", "navegador pt-br"}, {"7-Zip 24.08 (x64)", "24.08", "7-zip"},
		{"Editor 64-bit v2.1", "2.1.0", "editor"}, {"12.5", "12.5", ""}} {
		if got := Key(c[0], c[1]); got != c[2] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
	if Key("7-Zip 24.08 (x64)", "24.08") != Key("7-Zip 23.01 (x64)", "23.01") {
		t.Error("versões do mesmo programa não casaram")
	}
}

func lado(software []protocol.Software) Side {
	return Side{Inventory: protocol.InventoryReport{Software: software, Hardware: &protocol.Hardware{}}}
}

func achaSecao(t *testing.T, l []Section, titulo string) Section {
	t.Helper()
	for _, s := range l {
		if s.Title == titulo {
			return s
		}
	}
	t.Fatalf("sem %q", titulo)
	return Section{}
}

func textoDe(s Section) string {
	out := ""
	for _, r := range s.Rows {
		out += fmt.Sprintf("%s: %s | %s\n", r.What, r.A, r.B)
	}
	return out
}

func TestSoAsDiferencas(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	sim, nao, antes := true, false, agora.Add(-40*24*time.Hour)
	a := lado([]protocol.Software{{Name: "Editor 2.0", Version: "2.0"}, {Name: "Igual", Version: "1"}, {Name: "Só aqui", Version: "3"}, {Name: "Peça", SystemComponent: true}, {Name: "KB1", IsUpdate: true}, {Name: "com.exemplo.editor", Source: protocol.SourceMacReceipt}})
	b := lado([]protocol.Software{{Name: "Editor 2.1", Version: "2.1"}, {Name: "Igual", Version: "1"}, {Name: "Só lá"}})
	a.Inventory.Hardware.MemoryBytes, b.Inventory.Hardware.MemoryBytes = 8<<30, 16<<30
	a.Scan = &protocol.PatchScanReport{Reboot: &protocol.RebootStatus{Pending: &sim, LastBoot: &antes}, Scans: []protocol.ScanResult{{Missing: []protocol.MissingUpdate{{ID: "x", KBs: []string{"5001"}, Title: "Correção de dezembro"}, {ID: "v", Title: "Vacina", Classification: "definition"}}}, {Error: "falhou"}}}
	b.Scan = &protocol.PatchScanReport{Reboot: &protocol.RebootStatus{Pending: &nao, LastBoot: &agora}, Scans: []protocol.ScanResult{{Missing: []protocol.MissingUpdate{}}}}
	a.State = &protocol.MachineState{Disks: []protocol.Disk{{Mount: "C:", TotalBytes: 100, FreeBytes: 4}, {Mount: "X:"}}, Services: &protocol.RunningServices{Names: []string{"Spooler", "CDPUserSvc_3f2a1"}}}
	b.State = &protocol.MachineState{Disks: []protocol.Disk{{Mount: "C:", TotalBytes: 100, FreeBytes: 40}}, Services: &protocol.RunningServices{Names: []string{"spooler", "CDPUserSvc_99aa0", "Licenca", "session-3.scope"}}}
	a.Checks, b.Checks = []Check{{"Firewall", "ok"}, {"SMB1", "exposto"}, {"Só num", "ok"}}, []Check{{"Firewall", "ok"}, {"SMB1", "ok"}}
	l := Compare(a, b, agora)
	for titulo, quer := range map[string]string{
		"Situação agora":          "Reinício pendente: sim | não\nReiniciou pela última vez: há 40 dias | hoje\nDiscos quase cheios: C: com 4% livre | nenhum\n",
		"Programas":               "Editor 2.0: 2.0 | 2.1\nSó lá: não tem | sem versão\nSó aqui: 3 | não tem\n",
		"Atualizações do sistema": "Correção de dezembro: falta instalar | não falta\n",
		"Serviços em execução":    "Licenca: parado ou não tem | rodando\n",
		"Segurança":               "SMB1: exposto | ok\n",
		"Sistema e equipamento":   "Memória: 8 GB | 16 GB\n",
	} {
		if got := textoDe(achaSecao(t, l, titulo)); got != quer {
			t.Errorf("%s:\n%s\nqueria:\n%s", titulo, got, quer)
		}
	}
	if s := achaSecao(t, l, "Programas"); s.Same != 1 {
		t.Errorf("iguais: %d", s.Same)
	}
	if l[0].Title != "Situação agora" {
		t.Error("ordem")
	}
	for _, s := range Compare(a, a, agora) {
		if len(s.Rows) != 0 {
			t.Errorf("com ele mesmo: %+v", s)
		}
	}
}

// Dado que falta é "não se sabe", e não diferença.
func TestSemDados(t *testing.T) {
	for _, s := range Compare(Side{}, lado([]protocol.Software{{Name: "x"}}), time.Now()) {
		if len(s.Rows) > 0 || s.Title != "Situação agora" && s.Note == "" {
			t.Errorf("%+v", s)
		}
	}
	var muitos []protocol.Software
	for i := range maxRows + 7 {
		muitos = append(muitos, protocol.Software{Name: strings.Repeat("a", i+1)})
	}
	if s := achaSecao(t, Compare(lado(muitos), lado([]protocol.Software{}), time.Now()), "Programas"); len(s.Rows) != maxRows || s.More != 7 {
		t.Errorf("%d %d", len(s.Rows), s.More)
	}
}
