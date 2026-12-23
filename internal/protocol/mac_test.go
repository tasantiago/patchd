package protocol

import (
	"slices"
	"strings"
	"testing"
)

// O estado vem da máquina: o que passa do limite é cortado, e quebra de linha não entra em lista, CSV nem aviso.
func TestEstadoDoMacCortado(t *testing.T) {
	longo := strings.Repeat("a", 2000)
	s := MachineState{Mac: &MacState{Owners: slices.Repeat([]string{"ana\nsouza"}, 60), MDM: new("mdm.exemplo.local\n" + longo), FullDisk: new(false),
		FileVault: &MacFileVault{Waiting: "outra coisa", Problem: "não\ndeu " + longo},
		Update:    &MacUpdate{Title: "macOS\n" + longo, Version: longo, Phase: longo, Detail: " a \n\n b " + longo, Blockers: slices.Repeat([]string{longo}, 20), Percent: 900, Size: -1, Free: -1, Need: -1}}}
	s.NormalizeTexts()
	m := s.Mac
	if len(m.Owners) != 50 || m.Owners[49] != "ana souza" {
		t.Errorf("quem autoriza: %d %q", len(m.Owners), m.Owners[len(m.Owners)-1])
	}
	if len(*m.MDM) != 200 || !strings.HasPrefix(*m.MDM, "mdm.exemplo.local a") || m.FullDisk == nil || *m.FullDisk {
		t.Errorf("mdm %q, disco %v", *m.MDM, m.FullDisk)
	}
	if f := m.FileVault; f.Waiting != "" || strings.Contains(f.Problem, "\n") || len(f.Problem) > 500 {
		t.Errorf("filevault: %+v", f)
	}
	u := m.Update
	if len(u.Title) != 200 || strings.Contains(u.Title, "\n") || len(u.Version) != 40 || len(u.Phase) != 20 || !strings.HasPrefix(u.Detail, "a b a") || len(u.Detail) != 500 ||
		len(u.Blockers) != 10 || len(u.Blockers[0]) != 20 || u.Percent != 100 || u.Size != 0 || u.Free != 0 || u.Need != 0 {
		t.Errorf("atualização: %+v", u)
	}

	// O que não veio continua sem resposta: não vira "nenhum" nem "não".
	vazio := MachineState{Mac: &MacState{}}
	vazio.NormalizeTexts()
	if v := vazio.Mac; v.Owners != nil || v.MDM != nil || v.FullDisk != nil || v.Update != nil {
		t.Errorf("vazio: %+v", v)
	}
	sem := MachineState{}
	sem.NormalizeTexts()
}

// O nome do arquivo é o mesmo em qualquer idioma; só o de um programa inteiro.
func TestMacBundle(t *testing.T) {
	for caminho, quer := range map[string]string{
		"/Applications/zoom.us.app":                                    "zoom.us",
		"/Applications/Utilities/Leitor.app":                           "Leitor",
		"/Applications/\u200eWhatsApp.app":                             "\u200eWhatsApp",
		"/Users/ana.souza/Applications/Leitor.app":                     "Leitor",
		"/Applications/Leitor.app/Contents/Library/Login/Ajudante.app": "",
		"/Applications/Leitor":                                         "",
		"":                                                             "",
		"Leitor.app":                                                   "",
		SourceMacReceipt:                                               "",
		`HKLM\Software\Microsoft\Windows\CurrentVersion\Uninstall\Zoom.app`: "",
	} {
		if got := (Software{Name: "Outro nome", Source: caminho}).MacBundle(); got != quer {
			t.Errorf("%q: %q, e devia ser %q", caminho, got, quer)
		}
	}
}

func TestMacApp(t *testing.T) {
	for _, p := range []string{"/Applications/Leitor.app", "/Applications/Fabricante 2026/Leitor 2026.app", "/Applications/Utilities/Leitor.app", "/Applications/\u200eWhatsApp.app", "/Applications/a..b.app"} {
		if !MacApp(p) {
			t.Errorf("recusou %q", p)
		}
	}
	for _, p := range []string{"", "/Applications", "/Applications/", "/Applications/.app", "/Applications/..app", "/Applications/Leitor", "/Applications/.escondido.app", "/Applications//Leitor.app",
		"/Applications/../Leitor.app", "/Applications/../../Users/ana.souza/Leitor.app", "/Applications/./Leitor.app", "/Applications/Leitor.app/", "/Applications/A.app/B.app", "/Applications/A/B/C.app",
		"/Applications/A.app/Contents/B.app", "/System/Applications/Calculator.app", "/Users/ana.souza/Applications/Leitor.app", "Applications/Leitor.app", "/applications/Leitor.app",
		"/Applications/Lei\ntor.app", "/Applications/Lei\x00tor.app", "/Applications/" + strings.Repeat("a", 500) + ".app", "pkgutil (recibo de instalação)"} {
		if MacApp(p) {
			t.Errorf("aceitou %q", p)
		}
	}
}
