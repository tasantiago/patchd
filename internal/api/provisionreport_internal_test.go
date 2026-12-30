package api

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// bancoDaEntrega: o que a conferência lê do Vision One e da Padronização.
type bancoDaEntrega struct {
	*store.Memory
	visionOneStore
	conf     visionone.Config
	eps      []visionone.EndpointRow
	erro     error
	regras   []store.StandardizationPolicy
	situacao []store.StandardizationState
}

func (b *bancoDaEntrega) VisionOneConfig(context.Context) (visionone.Config, error) {
	return b.conf, nil
}
func (b *bancoDaEntrega) VisionOneEndpointsOf(context.Context, string) ([]visionone.EndpointRow, error) {
	return b.eps, b.erro
}
func (b *bancoDaEntrega) StandardizationPolicies(context.Context) ([]store.StandardizationPolicy, error) {
	return b.regras, nil
}
func (b *bancoDaEntrega) StandardizationStates(_ context.Context, id string) ([]store.StandardizationState, error) {
	return slices.DeleteFunc(slices.Clone(b.situacao), func(s store.StandardizationState) bool { return s.MachineID != id }), nil
}

// O antivírus na entrega: só onde o Vision One é usado, e sem culpar o computador que voltou depois da última leitura do console.
func TestAntivirusNaEntrega(t *testing.T) {
	voltou := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	antes, depois := voltou.Add(-time.Hour), voltou.Add(time.Hour)
	for nome, c := range map[string]struct {
		conf visionone.Config
		eps  int
		erro error
		quer string // vazio: a linha não aparece
	}{
		"desligado":          {visionone.Config{LastSync: &depois}, 0, nil, ""},
		"nunca sincronizou":  {visionone.Config{Enabled: true}, 0, nil, ""},
		"aparece":            {visionone.Config{Enabled: true, LastSync: &depois}, 1, nil, provision.Pass},
		"leitura de antes":   {visionone.Config{Enabled: true, LastSync: &antes}, 0, nil, provision.NotSeen},
		"não aparece":        {visionone.Config{Enabled: true, LastSync: &depois}, 0, nil, provision.Pending},
		"o banco não deixou": {visionone.Config{Enabled: true, LastSync: &depois}, 0, errors.New("fora"), provision.NotSeen},
	} {
		a := &api{visionOne: &visionone.Service{}, store: &bancoDaEntrega{Memory: store.NewMemory(), conf: c.conf, eps: make([]visionone.EndpointRow, c.eps), erro: c.erro}}
		got := ""
		a.antivirusItem(t.Context(), provision.Order{InstalledAt: &voltou}, "x", func(_, r, _ string) { got = r })
		if got != c.quer {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
		}
	}
}

// Os programas do setor na entrega: o que falta para qualquer das contas que já entraram nele conta, e o de outro computador não.
func TestProgramasDoSetorNaEntrega(t *testing.T) {
	app := func(nome, estado string) protocol.StandardAppState {
		return protocol.StandardAppState{App: nome, Name: nome, State: estado}
	}
	st := func(id string, apps ...protocol.StandardAppState) store.StandardizationState {
		return store.StandardizationState{MachineID: id, Plan: protocol.StandardizationPlan{Apps: apps}}
	}
	regra := []store.StandardizationPolicy{{}}
	for nome, c := range map[string]struct {
		regras   []store.StandardizationPolicy
		situacao []store.StandardizationState
		quer     string
	}{
		"sem regra nenhuma":    {nil, []store.StandardizationState{st("x", app("Editor", "falta"))}, ""},
		"ninguém entrou nele":  {regra, []store.StandardizationState{st("outro", app("Editor", "em_dia"))}, provision.NotSeen + " a Padronização confere quando a pessoa entra no computador"},
		"tudo em dia":          {regra, []store.StandardizationState{st("x", app("Editor", "em_dia"), app("Leitor", "em_dia"))}, provision.Pass + " 2 em dia"},
		"falta para uma conta": {regra, []store.StandardizationState{st("x", app("Leitor", "em_dia")), st("x", app("Leitor", "falta"), app("Agenda", "falta"))}, provision.Pending + " faltam: Agenda, Leitor"},
		"nenhum pedido a ele":  {regra, []store.StandardizationState{st("x")}, provision.Pass + " nenhum pedido para ele"},
	} {
		a := &api{store: &bancoDaEntrega{Memory: store.NewMemory(), regras: c.regras, situacao: c.situacao}}
		got := ""
		if err := a.standardItem(t.Context(), "x", func(_, r, texto string) { got = r + " " + texto }); err != nil || got != c.quer {
			t.Errorf("%s: %q, quero %q (%v)", nome, got, c.quer, err)
		}
	}
}
