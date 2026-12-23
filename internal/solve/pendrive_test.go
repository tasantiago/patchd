package solve

import (
	"testing"

	"github.com/tasantiago/patchd/internal/pendrive"
)

func TestPenDriveQueNaoAparece(t *testing.T) {
	com := func(l ...pendrive.Drive) *pendrive.State { return &pendrive.State{Read: true, Drives: l} }
	kingston := func(at, trouble string) pendrive.Drive {
		return pendrive.Drive{Name: "Kingston DataTraveler", At: at, Trouble: trouble}
	}
	confere(t, Stick, []caso{
		{nome: "nenhum", e: Evidence{Sticks: com()}, estado: Warn, cabeca: "não vê nenhum pen drive", tem: []string{"outra entrada", "foi ele que estragou"}},
		{nome: "bloqueado", e: Evidence{Sticks: &pendrive.State{Read: true, Blocked: true, Drives: []pendrive.Drive{kingston(`E:\`, "")}}}, estado: Bad, cabeca: "A TI não permite pen drive neste computador", tem: []string{"Não é defeito", "pasta da rede"}, naoTem: []string{"Kingston", "outra entrada"}},
		{nome: "aberto", e: Evidence{Sticks: com(kingston(`E:\`, ""))}, estado: OK, cabeca: "O computador vê o pen drive", tem: []string{`ok: Kingston DataTraveler está em E:\ | Abra Este Computador`}},
		{nome: "só leitura", e: Evidence{Sticks: &pendrive.State{Read: true, NoWrite: true, Drives: []pendrive.Drive{kingston(`E:\`, "")}}}, estado: Warn, cabeca: "o pen drive só pode ser lido", tem: []string{"regra da TI"}},
		{nome: "sem letra", e: Evidence{Sticks: com(kingston("", pendrive.Closed))}, estado: Warn, cabeca: "mas ele não está aberto", tem: []string{"Falta dar uma letra"}},
		{nome: "sem letra, no Linux", e: Evidence{OS: "linux", Sticks: com(kingston("", pendrive.Closed))}, estado: Warn, cabeca: "mas ele não está aberto", naoTem: []string{"letra"}},
		{nome: "ilegível", e: Evidence{Sticks: com(kingston(`E:\`, pendrive.Unread))}, estado: Bad, cabeca: "não consegue ler o que está nele", tem: []string{"Não clique em Formatar"}, naoTem: []string{"Reinicie"}},
		{nome: "com senha", e: Evidence{Sticks: com(kingston(`E:\`, pendrive.Sealed))}, estado: Warn, cabeca: "Kingston DataTraveler está protegido por senha"},
		{nome: "no Mac", e: Evidence{OS: "darwin", Sticks: com(pendrive.Drive{Name: "SanDisk"})}, estado: OK, cabeca: "O computador vê o pen drive", tem: []string{"ok: O computador vê SanDisk | Procure por ele na barra lateral do Finder"}},
		{nome: "de longe", e: Evidence{Sticks: &pendrive.State{Read: true, Remote: true}}, estado: Unknown, cabeca: "de longe"},
		{nome: "sem leitura", e: Evidence{}, estado: Unknown, cabeca: "Não deu para ver o que está ligado"},
	})
	if r := Judge(Stick, Evidence{Now: agora, OS: "windows", Sticks: com(kingston(`E:\`, ""))}); r.Checks[0].Act != `mostrar:E:\` {
		t.Errorf("%+v", r.Checks)
	}
	if r := Judge(Stick, Evidence{Now: agora, OS: "linux", Sticks: com(kingston("/media/ana/PEN", ""))}); r.Checks[0].Act != "mostrar:/media/ana/PEN/." {
		t.Errorf("%+v", r.Checks)
	}
	for _, busca := range []string{"o pen drive não aparece", "o computador não reconhece o pendrive", "hd externo"} {
		if l := Find(busca); len(l) == 0 || l[0].ID != Stick {
			t.Errorf("%q: %v", busca, l)
		}
	}
}
