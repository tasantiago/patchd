package macupdate

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

var naTela = protocol.LoggedUser{Account: "ana.souza", Session: protocol.SessionConsole, Active: true}

// lembra pergunta de minuto em minuto, por tanto tempo, e devolve a quantos minutos cada lembrete saiu.
func (m *mac) lembra(k *Keeper, conta string, por time.Duration) (saiu []time.Duration) {
	ini := m.agora
	for m.agora.Sub(ini) < por {
		if k.Remind(context.Background(), conta) {
			saiu = append(saiu, m.agora.Sub(ini))
		}
		m.agora = m.agora.Add(10 * time.Minute)
	}
	return saiu
}

// Uma vez por dia; perto do prazo, mais vezes; depois dele, sem infernizar.
func TestLembretesAteOPrazo(t *testing.T) {
	m := &mac{arm: "1", usuarios: []protocol.LoggedUser{naTela}}
	k := novo(t, m)
	p := pedido(tahoe)
	prazo := m.agora.Add(5 * 24 * time.Hour)
	p.Deadline = &prazo
	encomenda(t, k, 1, p)
	if k.Remind(context.Background(), "ana.souza") {
		t.Fatal("lembrou antes de ser a vez dela")
	}
	confere(t, m.anda(k, 0), protocol.MacPerson)
	h := time.Hour
	quer := []time.Duration{0, 24 * h, 48 * h, 56 * h, 64 * h, 72 * h, 80 * h, 88 * h, 96 * h, 98 * h, 100 * h, 102 * h, 104 * h, 106 * h, 108 * h, 110 * h, 112 * h, 114 * h, 116 * h, 118 * h, 120 * h, 124 * h, 128 * h}
	if saiu := m.lembra(k, "ana.souza", 130*h); !slices.Equal(saiu, quer) {
		t.Errorf("lembretes em %v\nesperados    %v", saiu, quer)
	}
	if r := k.Report(); r.Reminded != len(quer) {
		t.Errorf("a conta que vai ao servidor: %d", r.Reminded)
	}
}

func TestLembreteEsperaAReuniaoEAPessoaCerta(t *testing.T) {
	m := &mac{arm: "1", usuarios: []protocol.LoggedUser{naTela, {Account: "suporte", Session: protocol.SessionConsole}}}
	k := novo(t, m)
	ctx := context.Background()
	encomenda(t, k, 1, pedido(tahoe))
	confere(t, m.anda(k, 0), protocol.MacPerson)
	if k.Remind(ctx, "suporte") {
		t.Error("lembrou quem está com a sessão atrás da outra")
	}
	m.reuniao = true
	if k.Remind(ctx, "ana.souza") {
		t.Error("lembrou no meio da reunião")
	}
	// Um programa que nunca deixa a tela apagar não cala o lembrete para sempre.
	m.agora = m.agora.Add(busyLimit)
	if !k.Remind(ctx, `EXEMPLO\Ana.Souza`) {
		t.Error("quatro horas de reunião: não lembrou")
	}
	m.reuniao = false
	if k.Remind(ctx, "ana.souza") {
		t.Error("lembrou duas vezes seguidas")
	}
	m.semUsers, m.agora = errors.New("o who falhou"), m.agora.Add(25*time.Hour)
	if !k.Remind(ctx, "ana.souza") {
		t.Error("sem saber quem está na tela, vale lembrar")
	}
}

func TestLembrarMaisTarde(t *testing.T) {
	m := &mac{arm: "1", usuarios: []protocol.LoggedUser{naTela}}
	k := novo(t, m)
	ctx := context.Background()
	encomenda(t, k, 1, pedido(tahoe))
	if k.Later(m.agora.Add(time.Hour)) {
		t.Error("adiou o que ainda não era a vez dela")
	}
	confere(t, m.anda(k, 0), protocol.MacPerson)
	if !k.Remind(ctx, "ana.souza") || k.Later(m.agora) || k.Later(m.agora.Add(49*time.Hour)) || !k.Later(m.agora.Add(time.Hour)) {
		t.Fatal("adiar")
	}
	volta := New(k.dir) // o Mac reiniciou no meio: o pedido dela continua valendo
	m.ligar(t, volta)
	if saiu := m.lembra(volta, "ana.souza", 30*time.Hour); !slices.Equal(saiu, []time.Duration{time.Hour, 25 * time.Hour}) {
		t.Errorf("lembretes em %v", saiu)
	}
}

func TestOQueAPessoaVe(t *testing.T) {
	m := &mac{arm: "1", usuarios: []protocol.LoggedUser{naTela}}
	k := novo(t, m)
	ctx := context.Background()
	if k.Mine(ctx, "ana.souza") != nil {
		t.Error("sem encomenda")
	}
	encomenda(t, k, 1, pedido(safari))
	if k.Mine(ctx, "ana.souza") != nil {
		t.Error("só o que não reinicia: a pessoa não precisa saber")
	}
	p := pedido(tahoe)
	ini := m.agora.Add(8 * time.Hour)
	p.Start = &ini
	encomenda(t, k, 2, p)
	m.anda(k, time.Minute)
	if v := k.Mine(ctx, "ana.souza"); v == nil || v.Start == nil || !v.Start.Equal(ini) || v.OnBattery == nil || *v.OnBattery || v.CanAuthorize == nil || !*v.CanAuthorize || v.Owners != nil {
		t.Errorf("antes da janela: %+v", v)
	}
	m.bateria = naBateria
	m.anda(k, 9*time.Hour)
	v := k.Mine(ctx, "suporte")
	if v.Start != nil || !*v.OnBattery || *v.CanAuthorize || !slices.Equal(v.Owners, []string{"ana.souza"}) {
		t.Errorf("quem não pode autorizar: %+v", v)
	}
	m.bateria = deMesa
	if v := k.Mine(ctx, "ana.souza"); v.OnBattery != nil {
		t.Errorf("Mac de mesa: %+v", v)
	}
	intel := &mac{arm: "0"}
	k = novo(t, intel)
	encomenda(t, k, 1, pedido(tahoe))
	if v := k.Mine(ctx, "suporte"); v.CanAuthorize != nil || v.AppleSilicon == nil || *v.AppleSilicon {
		t.Errorf("Intel: %+v", v)
	}
}

// Quem usa o Mac não pode autorizar, e há quem possa: a TI precisa saber, e a pessoa é avisada uma vez só.
func TestContaQueNaoPodeAutorizar(t *testing.T) {
	m := &mac{arm: "1", usuarios: []protocol.LoggedUser{{Account: "bruno.lima", Session: protocol.SessionConsole, Active: true}, {Account: "ana.souza", Session: protocol.SessionSSH}}}
	k := novo(t, m)
	encomenda(t, k, 1, pedido(tahoe))
	confere(t, m.anda(k, 0), protocol.MacPerson, protocol.MacBlockAccount)
	if saiu := m.lembra(k, "bruno.lima", 72*time.Hour); len(saiu) != 1 {
		t.Errorf("lembretes em %v", saiu)
	}
	m.usuarios = append(m.usuarios, naTela)
	confere(t, m.anda(k, 0), protocol.MacPerson)
	m.usuarios = nil // ninguém na tela: não há de quem dizer isso
	confere(t, m.anda(k, 11*time.Minute), protocol.MacPerson)
}
