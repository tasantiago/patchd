package campaign_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O pedido fora de campanha segue as regras dela, e quem decide se sai vê o job montado.
func TestPedidoForaDeCampanha(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	pub := a.e.Key.Public().(ed25519.PublicKey)
	const cu = "0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c"
	a.e.Scan = func(context.Context, string) (protocol.PatchScanReport, bool, error) {
		return protocol.PatchScanReport{Scans: []protocol.ScanResult{{Source: "wua-default", Missing: []protocol.MissingUpdate{{ID: cu, KBs: []string{"5127648"}}}}}}, true, nil
	}
	a.e.Quiet = func(context.Context, string) (bool, error) { return true, nil }
	var viu []string
	deixa := ""
	o := campaign.Order{MachineID: "p1", By: "entrega automática", TTL: 24 * time.Hour,
		Allow: func(typ string, _ json.RawMessage) string { viu = append(viu, typ); return deixa }}
	windows := []protocol.PendingItem{{ID: "CVE-2026-1", FixedIn: "26300.9711 (KB5127648)"}}
	rec, skip, err := a.e.OrderSystem(ctx, o, windows, a.agora)
	if err != nil || rec == nil || rec.Type != jobs.TypeWinUpdate || rec.CreatedBy != "entrega automática" || rec.CampaignID != 0 || !rec.NotAfter.Equal(a.agora.Add(24*time.Hour)) {
		t.Fatalf("Windows: %+v %q %v", rec, skip, err)
	}
	j, err := jobs.Verify(pub, rec.Signed, "p1", a.agora, 0)
	if p, _ := jobs.ParseWinUpdateParams(j.Params); err != nil || len(p.Updates) != 1 || !p.Quiet {
		t.Errorf("Windows, os parâmetros: %+v %v", p, err)
	}
	o.QuietSpent = true
	rec, _, _ = a.e.OrderSystem(ctx, o, windows, a.agora)
	j, _ = jobs.Verify(pub, rec.Signed, "p1", a.agora, 0)
	if p, _ := jobs.ParseWinUpdateParams(j.Params); p.Quiet {
		t.Error("já esperou reunião o bastante, e o job espera mais")
	}
	deixa = "ainda não"
	if rec, skip, err := a.e.OrderSystem(ctx, o, windows, a.agora); rec != nil || skip != "ainda não" || err != nil {
		t.Errorf("recusado por quem decide: %+v %q %v", rec, skip, err)
	}
	if strings.Join(viu, ",") != "windows_update,windows_update,windows_update" {
		t.Errorf("quem decide viu: %v", viu)
	}
	if a.e.Pending == nil {
		t.Error("o motor das campanhas mudou")
	}
	if _, skip, _ := a.e.OrderSystem(ctx, o, nil, a.agora); skip != "sem pendência aprovada" {
		t.Errorf("nada a levar: %q", skip)
	}

	// No Mac, o job dura o prazo que a pessoa tem para escolher a hora.
	deixa = ""
	prazo := a.agora.Add(5 * 24 * time.Hour)
	a.e.MacUpdates = func(context.Context, string) ([]jobs.MacUpdate, string, error) {
		return []jobs.MacUpdate{{Label: "macOS Tahoe 26.1-25B78", Version: "26.1"}}, "", nil
	}
	a.e.MacDeadline = func(time.Time) time.Time { return prazo }
	rec, skip, err = a.e.OrderSystem(ctx, o, []protocol.PendingItem{{ID: "CVE-2026-3", FixedIn: "26.1"}}, a.agora)
	if err != nil || rec == nil || rec.Type != jobs.TypeMacUpdate || !rec.NotAfter.Equal(prazo) {
		t.Errorf("Mac: %+v %q %v", rec, skip, err)
	}

	// Um programa: o plano decide, e o motivo volta.
	plan := &planejadorFalso{decisao: map[string]string{"a2": "em dia"}}
	a.e.ThirdParty = plan
	rec, skip, err = a.e.OrderApp(ctx, o, campaign.AppVersion{App: "libreoffice", Version: "26.8"}, a.agora)
	if err != nil || rec == nil || rec.Type != jobs.TypeThirdParty || rec.MachineID != "p1" {
		t.Errorf("programa: %+v %q %v", rec, skip, err)
	}
	o.MachineID = "a2"
	if rec, skip, _ := a.e.OrderApp(ctx, o, campaign.AppVersion{App: "libreoffice", Version: "26.8"}, a.agora); rec != nil || skip != "em dia" {
		t.Errorf("em dia: %+v %q", rec, skip)
	}
	a.e.ThirdParty = nil
	if _, skip, _ := a.e.OrderApp(ctx, o, campaign.AppVersion{App: "libreoffice", Version: "26.8"}, a.agora); !strings.Contains(skip, "sem as regras") {
		t.Errorf("sem planejador: %q", skip)
	}
	muitas := make([]string, jobs.MaxQuietAttempts)
	for i := range muitas {
		muitas[i] = "adiado pelo agente: " + jobs.ErrBusy.Error()
	}
	if !campaign.QuietSpent(muitas) || campaign.QuietSpent(append(muitas[1:], errors.New("programa aberto").Error())) {
		t.Error("a conta das reuniões")
	}
}
