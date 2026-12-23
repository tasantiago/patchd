package solve

import (
	"testing"

	"github.com/tasantiago/patchd/internal/screens"
)

func TestAOutraTela(t *testing.T) {
	note := screens.Screen{Own: true, Active: true}
	proj := screens.Screen{Name: "EPSON PJ", Plug: "HDMI"}
	ligado, sem := proj, screens.Screen{Active: true}
	ligado.Active = true
	st := func(mode string, set bool, l ...screens.Screen) *screens.State {
		return &screens.State{Screens: l, Mode: mode, CanSet: set}
	}
	confere(t, Display, []caso{
		{nome: "só uma", e: Evidence{Screens: st("", true, note)}, estado: Warn, cabeca: "O computador só vê uma tela", tem: []string{"botão da entrada", "Windows+P", "outro cabo"}},
		{nome: "vê e não usa", e: Evidence{Screens: st("", true, note, proj)}, estado: Warn, cabeca: "vê a outra tela (EPSON PJ, pelo HDMI), mas não a está usando", tem: []string{"continuação desta"}},
		{nome: "vê e não usa, no Linux", e: Evidence{OS: "linux", Screens: st("", false, note, proj)}, estado: Warn, cabeca: "não a está usando", tem: []string{"Super+P"}, naoTem: []string{"continuação"}},
		{nome: "só o fundo", e: Evidence{Screens: st(screens.Extend, true, note, ligado)}, estado: Warn, cabeca: "A outra tela (EPSON PJ, pelo HDMI) está ligada, como continuação desta", tem: []string{"mostra só o fundo"}},
		{nome: "a mesma imagem", e: Evidence{Screens: st(screens.Repeat, true, ligado, note)}, estado: OK, cabeca: "falta ela mostrar", tem: []string{"ok: As duas telas mostram a mesma imagem", "botão da entrada"}},
		{nome: "sem saber o modo", e: Evidence{OS: "linux", Screens: st("", false, note, sem)}, estado: OK, cabeca: "falta ela mostrar", tem: []string{"ok: O computador está usando a outra tela |"}},
		{nome: "no Mac", e: Evidence{OS: "darwin", Screens: st(screens.Extend, false, note, ligado)}, estado: Warn, cabeca: "como continuação desta", tem: []string{"Ajustes do Sistema › Telas"}},
		{nome: "de longe", e: Evidence{Screens: &screens.State{Remote: true}}, estado: Unknown, cabeca: "de longe"},
		{nome: "sem leitura", e: Evidence{}, estado: Unknown, cabeca: "Não deu para ver as telas"},
	})
	r := Judge(Display, Evidence{Now: agora, OS: "windows", Screens: st("", true, note, proj)})
	if r.Checks[0].Act != "tela:repetir" || r.Checks[1].Act != "tela:estender" || !r.Offers("tela:estender") || r.Offers("tela:apagar") {
		t.Errorf("%+v", r.Checks)
	}
	if r := Judge(Display, Evidence{Now: agora, Screens: st(screens.Extend, false, note, ligado)}); r.Checks[0].Act != "" {
		t.Error("não dá para trocar daqui")
	}
	for texto, id := range map[string]string{"o projetor não aparece": Display, "a tela da reunião está preta": Display, "datashow": Display} {
		if l := Find(texto); len(l) == 0 || l[0].ID != id {
			t.Errorf("%q: %+v", texto, l)
		}
	}
}
