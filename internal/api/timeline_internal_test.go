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
	recibo := func(n, v string) protocol.Software { // no Mac, cada instalador deixa um: não é programa
		return protocol.Software{Name: n, Version: v, Source: protocol.SourceMacReceipt}
	}
	a := relatorioCom(t, p("LibreOffice 25.2.1.1", "25.2.1.1"), p("Zoom", "6.0"), p("Editor", "1.0"), p("Runtime", "8.0"), p("Igual", ""), protocol.Software{Name: "KB1", IsUpdate: true}, recibo("com.exemplo.zoom", "6.0"), recibo("com.exemplo.saiu", "1"))
	b := relatorioCom(t, recibo("com.exemplo.zoom", "6.1"), recibo("com.exemplo.entrou", "1"), p("LibreOffice 25.8.0.4", "25.8.0.4"), p("Runtime", "8.0"), p("Runtime", "9.0"), p("AnyDesk", "8.1"), p("Igual", ""), p("editor novo", ""))
	quer := reportDiff{Added: []string{"AnyDesk 8.1", "editor novo", "Runtime 9.0"}, Removed: []string{"Editor", "Zoom"}, Changed: []string{"LibreOffice (25.2.1.1 → 25.8.0.4)"},
		names: map[string]string{"AnyDesk 8.1": "AnyDesk", "editor novo": "editor novo", "Runtime 9.0": "Runtime", "Editor": "Editor", "Zoom": "Zoom", "LibreOffice (25.2.1.1 → 25.8.0.4)": "LibreOffice"}}
	diferenca := func(old, now timelineReport) (d reportDiff) {
		d.compare(old.byOwner()[""], now.byOwner()[""], nil)
		d.tidy()
		return d
	}
	if d := diferenca(a, b); !reflect.DeepEqual(d, quer) {
		t.Errorf("%+v", d)
	}
	if d := diferenca(b, b); !reflect.DeepEqual(d, reportDiff{}) {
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

// O que uma pessoa instalou só para ela sai do inventário quando ela sai da sessão e volta no dia seguinte: não é
// programa removido nem instalado. E a leitura que falhou no meio não tira programa do computador.
func TestProgramasDaContaComASessaoFechada(t *testing.T) {
	const ana, bia = "S-1-5-21-1-2-3-1001", "S-1-5-21-1-2-3-1002"
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	p := func(nome, versao, dono, data string) protocol.Software {
		return protocol.Software{Name: nome, Version: versao, User: dono, InstallDate: data}
	}
	inv := func(erro string, sw ...protocol.Software) protocol.InventoryReport {
		r := protocol.InventoryReport{OS: protocol.OSInfo{Name: "Windows 11 Pro"}, Software: append([]protocol.Software{p("Editor", "1", "", "")}, sw...)}
		if erro != "" {
			r.Errors = []string{"hardware: sem bateria", "software: " + erro}
		}
		return r
	}
	tempo := func(rep ...any) string {
		t.Helper()
		a := &api{now: func() time.Time { return agora }, store: historicoFalso{Store: store.NewMemory(), at: agora, rep: map[string][]any{"inventario": rep}}}
		l, err := a.timelineSoftware(t.Context(), "m", agora.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range l {
			out = append(out, x.At.Format("02")+" "+x.Title+"|"+x.Text)
		}
		return strings.Join(out, "\n")
	}
	zoom := p("Zoom", "6.0", ana, "2025-01-10")
	for _, c := range []struct {
		nome, quer string
		rep        []any // do mais novo para o mais velho, um por dia
	}{
		{"todo dia, a sessão fecha e abre", "", []any{inv("", zoom), inv(""), inv("", zoom), inv(""), inv("", zoom)}},
		{"mudou entre uma sessão e outra", "22 Programa atualizado|Zoom (6.0 → 6.1)\n22 Programa removido|Teams",
			[]any{inv("", p("Zoom", "6.1", ana, "")), inv(""), inv(""), inv("", zoom, p("Teams", "1", ana, ""))}},
		{"o primeiro programa da conta", "22 Programa instalado|Notas 1.0", []any{inv("", zoom, p("Notas", "1.0", ana, "2026-12-21")), inv(""), inv("")}},
		{"o mesmo nas duas contas", "22 Programa atualizado|Zoom (6.0 → 6.1)",
			[]any{inv("", p("Zoom", "6.1", ana, ""), p("Zoom", "6.1", bia, "")), inv("", zoom, p("Zoom", "6.0", bia, ""))}},
		{"a leitura do meio falhou", "", []any{inv("", p("Loja", "1", "", "")), protocol.InventoryReport{Software: []protocol.Software{}, Errors: []string{"software: context deadline exceeded"}}, inv("", p("Loja", "1", "", ""))}},
		{"não leu os programas", "", []any{inv(""), protocol.InventoryReport{Errors: []string{"software: acesso negado"}}, inv("")}},
		{"falha sempre igual: compara o resto", "22 Programa instalado|Loja 1", []any{inv("chave X", p("Loja", "1", "", "")), inv("chave X")}},
	} {
		if got := tempo(c.rep...); got != c.quer {
			t.Errorf("%s:\ntem   %q\nquero %q", c.nome, got, c.quer)
		}
	}
}

// No Linux o inventário tem mil pacotes: os programas aparecem pelo nome do menu, e o resto numa linha só, com o que costuma explicar um
// problema na frente. O agente anterior não lia as lojas nem o menu: a primeira leitura do novo não é um monte de programas instalados.
func TestLinhaDoTempoDoLinux(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	p := func(nome, titulo, versao string) protocol.Software {
		return protocol.Software{Name: nome, Title: titulo, Version: versao, Source: protocol.SourceDpkg}
	}
	snap := func(nome, titulo, versao string, peca bool) protocol.Software {
		return protocol.Software{Name: nome, Title: titulo, Version: versao, Source: "snap:" + nome, SystemComponent: peca}
	}
	inv := func(sw ...protocol.Software) protocol.InventoryReport {
		return protocol.InventoryReport{OS: protocol.OSInfo{Family: "linux", Name: "Ubuntu", Version: "24.04"}, Software: sw}
	}
	tempo := func(rep ...any) string {
		t.Helper()
		a := &api{now: func() time.Time { return agora }, store: historicoFalso{Store: store.NewMemory(), at: agora, rep: map[string][]any{"inventario": rep}}}
		l, err := a.timelineSoftware(t.Context(), "m", agora.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range l {
			out = append(out, x.At.Format("02")+" "+x.Title+"|"+x.Text)
		}
		return strings.Join(out, "\n")
	}
	gimp, base := p("gimp", "Editor de Imagens GIMP", "2.10.36-3"), p("bash", "", "5.2")
	for _, c := range []struct {
		nome, quer string
		rep        []any // do mais novo para o mais velho, um por dia
	}{
		{"o agente se atualizou", "", []any{inv(gimp, base, snap("firefox", "Navegador Firefox", "147", false), snap("core24", "", "1", true)), inv(p("gimp", "", "2.10.36-3"), base)}},
		{"agente anterior nos dois", "22 Pacotes do sistema: 1 atualizado|gimp (2.10.36-3 → 2.10.38-1)", []any{inv(p("gimp", "", "2.10.38-1"), base), inv(p("gimp", "", "2.10.36-3"), base)}},
		{"o primeiro programa de uma loja", "22 Programa instalado|VLC 3.0.21", []any{inv(gimp, snap("vlc", "VLC", "3.0.21", false)), inv(gimp)}},
		{"o pacote de transição e o Snap têm o mesmo nome", "22 Programa atualizado|Navegador Firefox (147 → 148)",
			[]any{inv(p("firefox", "", "1:1snap1"), snap("firefox", "Navegador Firefox", "148", false)), inv(p("firefox", "", "1:1snap1"), snap("firefox", "Navegador Firefox", "147", false))}},
		{"uma atualização do sistema", "22 Programa atualizado|Editor de Imagens GIMP (2.10.36-3 → 2.10.38-1)\n22 Programa removido|Notas\n" +
			"22 Pacotes do sistema: 3 atualizados, 1 instalado e 2 removidos|linux-image-6.8.0-50-generic 6.8.0-50.51 instalado; mesa-vulkan-drivers (24.0 → 24.2); apport (1 → 2); core24 (Snap) (1 → 2); " +
			"libfoo removido; python3.12 removido",
			[]any{inv(p("gimp", "Editor de Imagens GIMP", "2.10.38-1"), p("apport", "", "2"), p("mesa-vulkan-drivers", "", "24.2"), p("linux-image-6.8.0-50-generic", "", "6.8.0-50.51"), snap("core24", "", "2", true)),
				inv(gimp, p("notas", "Notas", "1"), p("apport", "", "1"), p("mesa-vulkan-drivers", "", "24.0"), p("python3.12", "", "3.12.3"), p("libfoo", "", "1"), snap("core24", "", "1", true))}},
	} {
		if got := tempo(c.rep...); got != c.quer {
			t.Errorf("%s:\ntem   %q\nquero %q", c.nome, got, c.quer)
		}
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
