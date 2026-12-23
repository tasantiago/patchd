package deskapps

import "testing"

func TestProgramasPorJanela(t *testing.T) {
	l := group([]window{{exe: "WINWORD.EXE", title: "Ofício"}, {exe: "chrome.exe", title: "Aba 1"}, {exe: "chrome.exe", title: "Aba 2"}, {exe: "excel.exe", title: "Pasta1"}, {exe: "EXCEL.EXE", title: "Folha", hung: true},
		{exe: "ApplicationFrameHost.exe", title: "Calculadora"}, {exe: "patchd-app.exe", title: "Central"}, {title: "sem permissão"}})
	if len(l) != 3 || l[0] != (App{"excel.exe", "Folha", true}) || l[1] != (App{"chrome.exe", "Aba 1", false}) || l[2].Exe != "WINWORD.EXE" {
		t.Errorf("%+v", l)
	}
	for exe, quer := range map[string]bool{"excel.exe": true, "Explorer.EXE": false, "Patchd-App.exe": false, "dwm.exe": false, "": false} {
		if Closable(exe) != quer {
			t.Errorf("%q: %v", exe, !quer)
		}
	}
}
