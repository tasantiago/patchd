package api

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/store"
)

func TestAgrupamentoDosDuplicados(t *testing.T) {
	java := func(id, name, ver, scope, un, src string) store.SoftwareEntry {
		return store.SoftwareEntry{MachineID: id, Hostname: "pc-" + id, Name: name, Publisher: "Oracle Corporation", Version: ver, Scope: scope,
			Arch: "x64", Uninstall: un, Source: src}
	}
	entries := []store.SoftwareEntry{
		// m1: duas versões do Java (fica a 361) e o runtime em x64 e x86 (não é duplicado).
		java("m1", "Java 8 Update 351 (64-bit)", "8.0.3510.10", "machine", "msi", "k-351"),
		java("m1", "Java 8 Update 361 (64-bit)", "8.0.3610.9", "machine", "msi", "k-361"),
		{MachineID: "m1", Name: "Microsoft Visual C++ 2015-2022 Redistributable (x64) - 14.38.33135", Publisher: "Microsoft Corporation", Version: "14.38.33135", Scope: "machine", Arch: "x64", Uninstall: "quiet", Source: "vc64"},
		{MachineID: "m1", Name: "Microsoft Visual C++ 2015-2022 Redistributable (x86) - 14.38.33135", Publisher: "Microsoft Corporation", Version: "14.38.33135", Scope: "machine", Arch: "x86", Uninstall: "quiet", Source: "vc86"},
		// m2: o Java do usuário é mais novo, mas fica o da máquina; o do usuário não sai.
		java("m2", "Java 8 Update 401 (64-bit)", "8.0.4010.1", "user", "quiet", "k-u"),
		java("m2", "Java 8 Update 351 (64-bit)", "8.0.3510.10", "machine", "", "k-351"),
		// m3: só por usuário: nada fica no lugar.
		java("m3", "Java 8 Update 351 (64-bit)", "8.0.3510.10", "user", "quiet", "a"),
		java("m3", "Java 8 Update 361 (64-bit)", "8.0.3610.9", "user", "quiet", "b"),
		// m4: um só Java: não é duplicado.
		java("m4", "Java 8 Update 361 (64-bit)", "8.0.3610.9", "machine", "msi", "k"),
	}
	all := func(store.SoftwareEntry) (bool, string) { return true, "" }
	list := groupDuplicates("windows", entries, all)
	if len(list) != 1 {
		t.Fatalf("só o Java é duplicado: %+v", list)
	}
	p := list[0]
	if p.Name != "Java 8" || p.Arch != "64 bits" || len(p.Machines) != 3 || p.Extra != 3 || p.Removable != 1 {
		t.Fatalf("programa: %+v", p)
	}
	m1, m2, m3 := p.Machines[0], p.Machines[1], p.Machines[2]
	if m1.Keep == nil || m1.Keep.Source != "k-361" || len(m1.Others) != 1 || m1.Others[0].Source != "k-351" || !m1.Others[0].Removable {
		t.Errorf("m1: fica a mais nova: %+v", m1)
	}
	if m2.Keep == nil || m2.Keep.Scope != "machine" || len(m2.Others) != 1 || m2.Others[0].Scope != "user" || m2.Others[0].Removable ||
		!strings.Contains(m2.Others[0].Why, "instalação por usuário") {
		t.Errorf("m2: fica a da máquina: %+v", m2)
	}
	if m3.Keep != nil || len(m3.Others) != 2 || m3.Others[0].Removable || !strings.Contains(m3.Others[0].Why, "nenhuma instalação para a máquina toda") {
		t.Errorf("m3: nada fica no lugar: %+v", m3)
	}
	if c := combosText(p.Combos, 2); !strings.Contains(c, "8.0.3610.9 + 8.0.3510.10 (2)") {
		t.Errorf("combinações: %s", c)
	}
	// A regra de cada entrada decide (o agente, o pedido em aberto, o método).
	none := func(store.SoftwareEntry) (bool, string) {
		return false, "o agente desta máquina ainda não remove programas"
	}
	if l := groupDuplicates("windows", entries, none); l[0].Removable != 0 || l[0].Machines[0].Others[0].Why == "" {
		t.Errorf("sem agente que remove: %+v", l[0])
	}
}

func TestArquiteturaDoDuplicado(t *testing.T) {
	for in, quer := range map[store.SoftwareEntry]string{
		{Name: "App (x86)", Arch: "x86"}: "32 bits",
		{Name: "App", Arch: "x64"}:       "64 bits",
		{Name: "App (64-bit)"}:           "64 bits",
		{Name: "App (arm64)"}:            "arm64",
		{Name: "App"}:                    "",
		{Name: "App (x86)", Arch: "x64"}: "64 bits (32 bits no nome)",
	} {
		if got := dupArch(in); got != quer {
			t.Errorf("%+v: %q, quer %q", in, got, quer)
		}
	}
}
