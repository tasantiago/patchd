package softpolicy

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		r             Rule
		os, name, pub string
		quer          bool
	}{
		{Rule{Name: "AnyDesk"}, "windows", "AnyDesk 8.0", "AnyDesk Software GmbH", true},
		{Rule{Name: "anydesk"}, "linux", "anydesk", "", true},
		{Rule{Name: "AnyDesk"}, "windows", "MyAnyDeskTool", "", false},
		{Rule{Name: "VNC"}, "windows", "RealVNC VNC Viewer", "", true}, // a segunda ocorrência
		{Rule{Name: "VNC"}, "windows", "RealVNC", "", false},
		{Rule{Name: "*VNC*"}, "windows", "RealVNC", "", true},
		{Rule{Name: "TeamViewer*"}, "windows", "TeamViewer Host", "", true},
		{Rule{Name: "TeamViewer*"}, "windows", "Meu TeamViewer", "", false},
		{Rule{Name: "a*b*c"}, "windows", "a c b", "", false},
		{Rule{Name: "ab*ba"}, "windows", "aba", "", false}, // as pontas não se sobrepõem
		{Rule{Name: "µTorrent"}, "windows", "μTorrent", "", true},
		{Rule{Name: "Hola", OS: "windows"}, "darwin", "Hola", "", false},
		{Rule{Name: "Viewer", Publisher: "Exemplo"}, "windows", "Viewer", "Exemplo Ltda", true},
		{Rule{Name: "Viewer", Publisher: "Exemplo"}, "windows", "Viewer", "", false},
		{Rule{Name: "Ação"}, "windows", "AÇÃO 2", "", true},
		{Rule{Name: "abc"}, "windows", "ééabc\xff abc", "", true},
	} {
		if got := c.r.Match(c.os, c.name, c.pub); got != c.quer {
			t.Errorf("%+v em %q (%s): %v", c.r, c.name, c.pub, got)
		}
	}
}

func TestClean(t *testing.T) {
	r, err := Rule{Name: "  Any \n Desk ", Reason: " x  y "}.Clean()
	if err != nil || r.Name != "Any Desk" || r.Reason != "x y" {
		t.Errorf("%+v %v", r, err)
	}
	for _, r := range []Rule{{}, {Name: "***"}, {Name: "a*"}, {Name: "abc", OS: "plan9"}, {Name: "abc", Publisher: "*"}, {Name: strings.Repeat("a", 121)}, {Name: "abc", Reason: strings.Repeat("a", 301)}} {
		if _, err := r.Clean(); err == nil {
			t.Errorf("aceitou %+v", r)
		}
	}
}

func TestPresets(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Presets {
		if seen[p.ID] || p.Label == "" {
			t.Errorf("grupo %q", p.ID)
		}
		seen[p.ID] = true
		for _, n := range p.Names {
			r, err := Rule{Name: n, Reason: p.Reason}.Clean()
			if err != nil || !r.Match("windows", strings.ReplaceAll(n, "*", ""), "") || seen[strings.ToLower(n)] {
				t.Errorf("%s: %q %v", p.ID, n, err)
			}
			seen[strings.ToLower(n)] = true
		}
	}
	if _, ok := PresetByID("nada"); ok {
		t.Error("grupo inexistente")
	}
}

func FuzzMatch(f *testing.F) {
	f.Add("a*b", "ab")
	f.Add("µ", "\xff")
	f.Fuzz(func(t *testing.T, p, s string) { Rule{Name: p, Publisher: p}.Match("", s, s) })
}
