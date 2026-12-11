package protocol

import (
	"strings"
	"testing"
)

// Os casos que a conferência das configurações da BIOS recusa, um a um, e o que aceita.
func TestConferenciaDasConfiguracoesDaBIOS(t *testing.T) {
	ok := BIOSSetting{Name: "Boot Mode", Kind: BIOSKindEnum, Value: "UEFI", Possible: []string{"UEFI", "Legacy"}}
	fw := func(l ...BIOSSetting) Firmware { return Firmware{Interface: FirmwareHP, Settings: l} }
	if err := fw(ok, BIOSSetting{Name: "Asset", Kind: BIOSKindString, Value: strings.Repeat("ç", 128)}).Check(); err != nil {
		t.Fatalf("aceitável recusado: %v", err)
	}
	muitos := make([]BIOSSetting, MaxBIOSSettings+1)
	for i := range muitos {
		muitos[i] = BIOSSetting{Name: strings.Repeat("n", i%100+1) + string(rune('a'+i/100)), Kind: BIOSKindString}
	}
	opcoes := make([]string, MaxBIOSPossible+1)
	for i := range opcoes {
		opcoes[i] = strings.Repeat("v", i+1)
	}
	casos := map[string][]BIOSSetting{
		"configurações demais":   muitos,
		"nome vazio":             {{Kind: BIOSKindString}},
		"nome longo":             {{Name: strings.Repeat("n", MaxBIOSName+1), Kind: BIOSKindString}},
		"nome com controle":      {{Name: "a\tb", Kind: BIOSKindString}},
		"repetida":               {ok, ok},
		"valor de várias linhas": {{Name: "x", Kind: BIOSKindString, Value: "a\nb"}},
		"caminho longo":          {{Name: "x", Kind: BIOSKindString, Path: strings.Repeat("p", MaxBIOSValue+1)}},
		"opções demais":          {{Name: "x", Kind: BIOSKindEnum, Possible: opcoes}},
		"opções fora de escolha": {{Name: "x", Kind: BIOSKindString, Possible: []string{"a"}}},
		"tipo desconhecido":      {{Name: "x", Kind: "outro"}},
		"opção vazia":            {{Name: "x", Kind: BIOSKindEnum, Possible: []string{""}}},
		"opção com controle":     {{Name: "x", Kind: BIOSKindEnum, Possible: []string{"a\x7f"}}},
	}
	for nome, l := range casos {
		if err := fw(l...).Check(); err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
	if err := (Firmware{Settings: []BIOSSetting{ok}}).Check(); err == nil {
		t.Error("configurações sem a interface do fabricante: aceitas")
	}
}
