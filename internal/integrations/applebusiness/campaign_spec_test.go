package applebusiness

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A conferência da campanha Apple, recusa por recusa: nome e Blueprint, lote e observação,
// quantidade e repetição de dispositivos, prazo (inclusive o vencido e o de mais de 90 dias),
// versão e build, e piloto ou exceção fora dos alvos. Toda recusa é mensagem para o usuário.
func TestConferenciaDaCampanhaApple(t *testing.T) {
	agora := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	boa := func() CampaignSpec {
		return CampaignSpec{Name: "macOS 26.1 no PREDIO TESTE", BlueprintID: "bp-0001", MinimumVersion: "26.1", MinimumBuild: "25B78",
			StartsAt: agora, Deadline: agora.Add(7 * 24 * time.Hour), DeviceIDs: []string{"dev-1", "dev-2", "dev-3"},
			PilotIDs: []string{"dev-1"}, ExceptionIDs: []string{"dev-3"}, BatchSize: 10, ObserveHours: 24}
	}
	if err := boa().Validate(agora); err != nil {
		t.Fatalf("campanha boa recusada: %v", err)
	}
	casos := map[string]func(c *CampaignSpec){
		"sem nome":                 func(c *CampaignSpec) { c.Name = "  " },
		"nome longo":               func(c *CampaignSpec) { c.Name = strings.Repeat("n", 101) },
		"Blueprint inválido":       func(c *CampaignSpec) { c.BlueprintID = "../bp" },
		"lote zero":                func(c *CampaignSpec) { c.BatchSize = 0 },
		"lote grande":              func(c *CampaignSpec) { c.BatchSize = 101 },
		"observação negativa":      func(c *CampaignSpec) { c.ObserveHours = -1 },
		"observação longa":         func(c *CampaignSpec) { c.ObserveHours = 721 },
		"sem dispositivos":         func(c *CampaignSpec) { c.DeviceIDs, c.PilotIDs, c.ExceptionIDs = nil, nil, nil },
		"dispositivos demais":      func(c *CampaignSpec) { c.DeviceIDs = make([]string, 10001) },
		"prazo antes do início":    func(c *CampaignSpec) { c.Deadline = c.StartsAt },
		"prazo vencido":            func(c *CampaignSpec) { c.StartsAt, c.Deadline = agora.Add(-48*time.Hour), agora.Add(-time.Hour) },
		"prazo de mais de 90 dias": func(c *CampaignSpec) { c.Deadline = c.StartsAt.Add(91 * 24 * time.Hour) },
		"sem versão":               func(c *CampaignSpec) { c.MinimumVersion, c.MinimumBuild = "", "" },
		"versão inválida":          func(c *CampaignSpec) { c.MinimumVersion = "26.x" },
		"build inválida":           func(c *CampaignSpec) { c.MinimumBuild = "beta" },
		"dispositivo repetido":     func(c *CampaignSpec) { c.DeviceIDs = append(c.DeviceIDs, "dev-2") },
		"dispositivo inválido":     func(c *CampaignSpec) { c.DeviceIDs[1] = "a/../b" },
		"piloto fora dos alvos":    func(c *CampaignSpec) { c.PilotIDs = []string{"dev-9"} },
		"exceção fora dos alvos":   func(c *CampaignSpec) { c.ExceptionIDs = []string{"dev-9"} },
	}
	for nome, muda := range casos {
		c := boa()
		muda(&c)
		err := c.Validate(agora)
		var ue *ValidationError
		if err == nil {
			t.Errorf("%s: aceita", nome)
		} else if !errors.As(err, &ue) {
			t.Errorf("%s: o erro não é mensagem para o usuário: %T %v", nome, err, err)
		}
	}
	// O nome conta em caracteres, como o maxlength="100" do formulário: 100 com acento passam
	// (são mais de 100 bytes), 101 não. Antes contava bytes, e o nome aceito pelo navegador
	// voltava com "informe nome e Blueprint". O mesmo no nome da integração.
	c := boa()
	c.Name = strings.Repeat("ç", 100)
	if err := c.Validate(agora); err != nil {
		t.Errorf("100 caracteres com acento: %v", err)
	}
	c.Name += "ç"
	if c.Validate(agora) == nil {
		t.Error("101 caracteres: aceito")
	}
	in := DefaultIntegration()
	in.Name = strings.Repeat("ã", 100)
	if err := in.Validate(); err != nil {
		t.Errorf("nome da integração com 100 caracteres acentuados: %v", err)
	}
	// O mesmo dispositivo como piloto e exceção é aceito: a exceção vale (fica fora da campanha).
	c = boa()
	c.ExceptionIDs = []string{"dev-1"}
	if err := c.Validate(agora); err != nil {
		t.Errorf("piloto e exceção: %v", err)
	}
	for _, st := range []string{StatusOutOfScope, StatusUpdated, StatusIncompatible, StatusNoMDM, StatusException, StatusCancelled, StatusOverdue} {
		if !terminalCampaignStatus(st) {
			t.Errorf("%s deveria encerrar o dispositivo na campanha", st)
		}
	}
	for _, st := range []string{StatusWaiting, StatusAssociation, StatusAssociating, StatusPending} {
		if terminalCampaignStatus(st) {
			t.Errorf("%s não encerra o dispositivo", st)
		}
	}
}
