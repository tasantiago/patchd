package api

import (
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/store"
)

// A comparação das versões de terceiros é uma ordem (ordenar não depende da entrada): misturar
// versão legível e ilegível ("1.5-1", uma data) fazia ciclos (1.9 < 1.10 < 1.5-1 < 1.9).
func TestOrdemDasVersoesDeTerceiros(t *testing.T) {
	a, b, c := "1.9", "1.10", "1.5-1"
	if compareTPVersion(a, b) < 0 && compareTPVersion(b, c) < 0 && compareTPVersion(c, a) < 0 {
		t.Fatalf("ciclo: %s < %s < %s < %s", a, b, c, a)
	}
	vs := []string{"1.5-1", "1.10", "2022-12-02", "1.9", "", "1.10.1", "Auto Updatable"}
	sorted := slices.Clone(vs)
	slices.SortFunc(sorted, compareTPVersion)
	for i := range 20 {
		perm := slices.Clone(vs)
		for j := range perm { // embaralha de um jeito determinístico
			k := (j*7 + i) % len(perm)
			perm[j], perm[k] = perm[k], perm[j]
		}
		slices.SortFunc(perm, compareTPVersion)
		if !slices.Equal(perm, sorted) {
			t.Fatalf("a ordem depende da entrada: %q × %q", perm, sorted)
		}
	}
	if compareTPVersion("1.10", "1.9") <= 0 || compareTPVersion("1.9", "2022-12-02") <= 0 {
		t.Errorf("legível: por número, e acima da ilegível")
	}
}

// Nos duplicados, com alguma versão que o patchd não sabe comparar, nada sai: ele não sabe qual
// é a mais nova (antes, a ordem misturada podia deixar a antiga e remover a nova).
func TestDuplicadoComVersaoIlegivelNaoRemove(t *testing.T) {
	e := func(ver, src string) store.SoftwareEntry {
		return store.SoftwareEntry{MachineID: "m1", Hostname: "pc-m1", Name: "Exemplo App " + ver, Publisher: "Exemplo", Version: ver,
			Scope: "machine", Arch: "x64", Uninstall: "msi", Source: src}
	}
	all := func(store.SoftwareEntry) (bool, string) { return true, "" }
	list := groupDuplicates("windows", []store.SoftwareEntry{e("1.9", "a"), e("1.10", "b"), e("1.5-1", "c")}, all)
	if len(list) != 1 {
		t.Fatalf("duplicado: %+v", list)
	}
	if list[0].Removable != 0 {
		t.Errorf("removeu com versão ilegível no grupo: %+v", list[0].Machines[0])
	}
	for _, o := range list[0].Machines[0].Others {
		if o.Removable || o.Why == "" {
			t.Errorf("sem o motivo: %+v", o)
		}
	}
	// Todas legíveis: fica a mais nova (1.10) e as outras saem.
	list = groupDuplicates("windows", []store.SoftwareEntry{e("1.9", "a"), e("1.10", "b"), e("1.2", "c")}, all)
	if m := list[0].Machines[0]; m.Keep == nil || m.Keep.Version != "1.10" || list[0].Removable != 2 {
		t.Errorf("todas legíveis: fica %+v, sai %d", m.Keep, list[0].Removable)
	}
}

// FuzzOrdemDasVersoesDeTerceiros: antissimétrica e transitiva para quaisquer três versões.
func FuzzOrdemDasVersoesDeTerceiros(f *testing.F) {
	f.Add("1.9", "1.10", "1.5-1")
	f.Add("2022-12-02", "", "140.0esr")
	f.Fuzz(func(t *testing.T, a, b, c string) {
		ab, ba := compareTPVersion(a, b), compareTPVersion(b, a)
		if (ab > 0) != (ba < 0) || (ab == 0) != (ba == 0) {
			t.Fatalf("não antissimétrica: %q %q (%d, %d)", a, b, ab, ba)
		}
		if ab <= 0 && compareTPVersion(b, c) <= 0 && compareTPVersion(a, c) > 0 {
			t.Fatalf("não transitiva: %q ≤ %q ≤ %q, mas %q > %q", a, b, c, a, c)
		}
	})
}
