package thirdparty

import "testing"

// A mais nova do Evergreen é a de versão legível mais alta, qualquer que seja a ordem das
// linhas: uma primeira linha de versão ilegível não pode ficar como "a mais nova".
func TestEvergreenMaisNovaComVersaoIlegivelNaFrente(t *testing.T) {
	row := func(v, uri string) map[string]any {
		return map[string]any{"Version": v, "URI": uri, "Type": "msi", "Architecture": "x64"}
	}
	for _, rows := range [][]map[string]any{
		{row("Nightly", "https://exemplo.local/n.msi"), row("2.1.0", "https://exemplo.local/2.1.msi"), row("2.10.1", "https://exemplo.local/2.10.msi")},
		{row("2.10.1", "https://exemplo.local/2.10.msi"), row("Nightly", "https://exemplo.local/n.msi"), row("2.1.0", "https://exemplo.local/2.1.msi")},
	} {
		in, err := PickEvergreen(rows, nil, "msi", "")
		if err != nil || in.Version != "2.10.1" {
			t.Errorf("a mais nova: %+v %v", in, err)
		}
	}
}
