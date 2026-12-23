package api

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func relatorioCom(t *testing.T, sw ...protocol.Software) (r timelineReport) {
	t.Helper()
	b, err := json.Marshal(protocol.InventoryReport{OS: protocol.OSInfo{Name: "Windows 11 Pro", Version: "25H2"}, Software: sw})
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// O que mudou entre dois inventários: entrou, saiu, trocou de versão (mesmo com a versão no
// nome) e a segunda versão lado a lado; as entradas de atualização não contam.
func TestDiferencaDosInventarios(t *testing.T) {
	p := func(n, v string) protocol.Software { return protocol.Software{Name: n, Version: v} }
	a := relatorioCom(t, p("LibreOffice 25.2.1.1", "25.2.1.1"), p("Zoom", "6.0"), p("Editor", "1.0"), p("Runtime", "8.0"), p("Igual", ""), protocol.Software{Name: "KB1", IsUpdate: true})
	b := relatorioCom(t, p("LibreOffice 25.8.0.4", "25.8.0.4"), p("Runtime", "8.0"), p("Runtime", "9.0"), p("AnyDesk", "8.1"), p("Igual", ""), p("editor novo", ""))
	quer := reportDiff{Added: []string{"AnyDesk 8.1", "editor novo", "Runtime 9.0"}, Removed: []string{"Editor", "Zoom"}, Changed: []string{"LibreOffice (25.2.1.1 → 25.8.0.4)"},
		names: map[string]string{"AnyDesk 8.1": "AnyDesk", "editor novo": "editor novo", "Runtime 9.0": "Runtime", "Editor": "Editor", "Zoom": "Zoom", "LibreOffice (25.2.1.1 → 25.8.0.4)": "LibreOffice"}}
	if d := diffReports(a, b); !reflect.DeepEqual(d, quer) {
		t.Errorf("%+v", d)
	}
	if d := diffReports(b, b); !reflect.DeepEqual(d, reportDiff{}) {
		t.Errorf("iguais: %+v", d)
	}
	if s := clipNames(strings.Split("a b c d e f g h i j", " ")); s != "a; b; c; d; e; f; g; h e mais 2" {
		t.Error(s)
	}
}

// historicoFalso: vários inventários e buscas da mesma máquina (o banco em memória só guarda o último).
type historicoFalso struct {
	Store
	at  time.Time
	rep map[string][]any // do mais novo para o mais velho
}

func (h historicoFalso) MachineReportHistory(_ context.Context, _, kind string, _ int64) ([]store.MachineReportRecord, error) {
	var out []store.MachineReportRecord
	for i := range h.rep[kind] {
		out = append(out, store.MachineReportRecord{ID: int64(i), At: h.at.Add(-time.Duration(i) * 24 * time.Hour)})
	}
	return out, nil
}

func (h historicoFalso) MachineReportByID(_ context.Context, _, kind string, id int64) (json.RawMessage, error) {
	return json.Marshal(h.rep[kind][id])
}

func TestLinhaDoTempoDosRelatorios(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	inv := func(build string, sw ...string) protocol.InventoryReport {
		r := protocol.InventoryReport{OS: protocol.OSInfo{Name: "Windows 11 Pro", Build: build}}
		for _, n := range sw {
			r.Software = append(r.Software, protocol.Software{Name: n, Version: "1"})
		}
		return r
	}
	busca := func(boot time.Time) protocol.PatchScanReport {
		return protocol.PatchScanReport{Reboot: &protocol.RebootStatus{LastBoot: &boot}}
	}
	boot := agora.Add(-3 * time.Hour)
	a := &api{now: func() time.Time { return agora }, store: historicoFalso{Store: store.NewMemory(), at: agora, rep: map[string][]any{
		"inventario": {inv("2", "A", "B", "C"), inv("1", "A"), inv("1", "A", "Z")},
		"buscas":     {busca(boot), busca(boot.Add(40 * time.Second)), busca(boot.Add(-72 * time.Hour)), protocol.PatchScanReport{}}}}}
	l, err := a.timeline(t.Context(), "m", true)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range l {
		got = append(got, fmt.Sprintf("%s %s|%s", x.At.Format("02 15"), x.Title, x.Text))
	}
	quer := []string{"22 12 Programas instalados (2)|B 1; C 1", "22 12 Sistema atualizado|Windows 11 Pro 1 → Windows 11 Pro 2", "22 09 O computador iniciou|",
		"21 12 Programa removido|Z", "19 09 O computador iniciou|"}
	if !reflect.DeepEqual(got, quer) {
		t.Errorf("%q", got)
	}
}

// As anotações fixadas vêm antes, na ordem delas; as outras, depois, na ordem delas.
func TestAnotacoesFixadasPrimeiro(t *testing.T) {
	a := &api{store: store.NewMemory(), now: time.Now}
	l := []store.MachineNote{{ID: 4}, {ID: 3, Pinned: true}, {ID: 2}, {ID: 1, Pinned: true}}
	var ids []int64
	for _, n := range a.noteRows(l, false) {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []int64{3, 1, 4, 2}) || len(a.noteRows(l, true)) != 2 {
		t.Errorf("%v", ids)
	}
}
