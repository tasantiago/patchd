package api

import (
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A situação de cada Mac, nos casos em que duas coisas valem ao mesmo tempo.
func TestSituacaoDoMac(t *testing.T) {
	agora := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	a := &api{now: func() time.Time { return agora }}
	sim, nao := true, false
	semDono := protocol.MacState{AppleSilicon: &sim, Owners: []string{}}
	falta := []jobs.MacUpdate{{Label: "macOS Tahoe 26.7.5-25G450", Version: "26.7.5"}}
	pedido := func(m protocol.MacState, fase string, blockers ...string) protocol.MacState {
		m.Update = &protocol.MacUpdate{Phase: fase, Since: agora, Blockers: blockers}
		return m
	}
	for nome, c := range map[string]struct {
		m               macRow
		situacao, texto string
	}{
		"sem contato há 15 dias":               {macRow{HasScan: true, Offered: "26.7.5", Updates: falta, Silent: 15 * 24 * time.Hour}, macUnknown, "Sem contato há 15 dias."},
		"sem contato há 13 dias":               {macRow{HasScan: true, Offered: "26.7.5", Updates: falta, Approved: 1, Silent: 13 * 24 * time.Hour}, macToAsk, "Falta o macOS 26.7.5: 1 CVE aprovada."},
		"ninguém autoriza, e nada falta":       {macRow{HasScan: true, State: semDono}, macCurrent, "Nada a instalar."},
		"não se sabe quem autoriza":            {macRow{HasScan: true, Offered: "26.7.5", Updates: falta, Approved: 1, State: protocol.MacState{AppleSilicon: &sim}}, macToAsk, "Falta o macOS 26.7.5: 1 CVE aprovada."},
		"Intel sem token seguro":               {macRow{HasScan: true, Offered: "26.7.5", Updates: falta, Approved: 1, State: protocol.MacState{AppleSilicon: &nao, Owners: []string{}}}, macToAsk, "Falta o macOS 26.7.5: 1 CVE aprovada."},
		"agente anterior, e nada falta":        {macRow{HasScan: true, Old: true}, macCurrent, "Nada a instalar."},
		"agente anterior, só o Safari":         {macRow{HasScan: true, Old: true, Small: falta, SmallNames: []string{"Safari 27.3.1"}}, macNeedsIT, "O agente deste Mac ainda não cuida da atualização do macOS: atualize o agente."},
		"na vez da pessoa, sem quem autorize":  {macRow{State: pedido(semDono, protocol.MacPerson, protocol.MacBlockNoOwner)}, macNeedsIT, "É a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS (agora). Antes, falta uma conta que possa autorizar (nenhuma deste Mac tem o token seguro)."},
		"quem usa não pode, e outra conta sim": {macRow{State: pedido(protocol.MacState{AppleSilicon: &sim}, protocol.MacPerson, protocol.MacBlockAccount)}, macOnPerson, "É a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS (agora). Antes, falta uma pessoa que possa autorizar (a conta de quem está usando não pode)."},
		"o pedido vale mais que a lista velha": {macRow{State: pedido(protocol.MacState{}, protocol.MacWaiting, protocol.MacBlockBattery), Silent: 30 * 24 * time.Hour}, macWorking, "Espera o Mac na tomada (agora)."},
	} {
		if a.judgeMac(&c.m); c.m.Situation != c.situacao || c.m.Text != c.texto {
			t.Errorf("%s: %s %q\nquero %s %q", nome, c.m.Situation, c.m.Text, c.situacao, c.texto)
		}
	}
}

func TestLinhaDoMac(t *testing.T) {
	a := &api{now: time.Now}
	sim, nao := true, false
	if l := a.macListRow(macRow{Version: "26.7.3", Offered: "26.7.5", Newest: "26.7.5"}); l.Newest != "" || l.Chip != "" || l.Notes != nil {
		t.Errorf("a mesma linha não é outra versão principal, e sem estado não há o que dizer: %+v", l)
	}
	l := a.macListRow(macRow{Version: "26.7.3", Newest: "27.3.1", State: protocol.MacState{AppleSilicon: &nao, Auto: &protocol.MacAuto{Security: &nao, Check: &nao}}})
	if l.Newest != "27.3.1" || l.Chip != "Intel" || !slices.Equal(l.Notes, []string{"proteções rápidas da Apple desligadas", "não procura atualização sozinho"}) {
		t.Errorf("linha: %+v", l)
	}
	if l := a.macListRow(macRow{State: protocol.MacState{Auto: &protocol.MacAuto{Security: &sim, Check: &sim}}}); l.Notes != nil {
		t.Errorf("ligadas, e reclamou: %v", l.Notes)
	}
}

// A vez da pessoa não resolve nada quando quem está na frente do Mac não autoriza a atualização. A sessão por fora (SSH) não conta.
func TestQuemUsaOMacNaoAutoriza(t *testing.T) {
	u := func(conta, sessao string) protocol.LoggedUser {
		return protocol.LoggedUser{Account: conta, Session: sessao}
	}
	for nome, c := range map[string]struct {
		quem []protocol.LoggedUser
		quer bool
	}{
		"ninguém":                        {nil, false},
		"autoriza":                       {[]protocol.LoggedUser{u("ana.souza", protocol.SessionConsole)}, false},
		"autoriza, do domínio":           {[]protocol.LoggedUser{u(`EXEMPLO\Ana.Souza`, protocol.SessionConsole)}, false},
		"não autoriza":                   {[]protocol.LoggedUser{u(`EXEMPLO\rui.lima`, protocol.SessionConsole)}, true},
		"dois, e um autoriza":            {[]protocol.LoggedUser{u("rui.lima", protocol.SessionConsole), u("ana.souza", protocol.SessionConsole)}, false},
		"só por fora":                    {[]protocol.LoggedUser{u("rui.lima", protocol.SessionSSH)}, false},
		"quem autoriza está só por fora": {[]protocol.LoggedUser{u("ana.souza", protocol.SessionSSH), u("rui.lima", protocol.SessionConsole)}, true},
	} {
		s := &protocol.MachineState{Users: c.quem, Mac: &protocol.MacState{Owners: []string{"ana.souza", "suporte"}}}
		if got := macStranger(s); got != c.quer {
			t.Errorf("%s: %t", nome, got)
		}
	}
}
