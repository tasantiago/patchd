package api_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

// Inventário › Acesso remoto: cada máquina Windows na sua situação, contadas; filtro e busca;
// o Linux fica de fora; desligado, a página explica.
func TestAcessoRemotoDaFrota(t *testing.T) {
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{
		{Key: api.RustDeskServerKey, Group: "Acesso remoto", Label: "Servidor", Check: pass},
		{Key: api.RustDeskKeyKey, Group: "Acesso remoto", Label: "Chave", Check: pass},
		{Key: api.RustDeskRelayKey, Group: "Acesso remoto", Label: "Relé", Check: pass},
	}, func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params))
	agora := time.Now().UTC()
	fim := agora.Add(30 * time.Minute)
	maquinas := []struct {
		id, host, os string
		cap          bool
		ra           *protocol.RemoteAccessState
	}{
		{"aaaa-0001", "pc-pronto", "Windows 11 Pro", true, &protocol.RemoteAccessState{Installed: true, Configured: true, ID: "111222333", Server: "rd.exemplo.local", CheckedAt: agora}},
		{"aaaa-0002", "pc-senha", "Windows 11 Pro", true, &protocol.RemoteAccessState{Installed: true, Configured: true, ID: "444555666", Server: "203.0.113.10", ViaRelay: true, UnattendedUntil: &fim, CheckedAt: agora}},
		{"aaaa-0003", "pc-sem", "Windows 10 Pro", true, &protocol.RemoteAccessState{CheckedAt: agora}},
		{"aaaa-0004", "pc-erro", "Windows 11 Pro", true, &protocol.RemoteAccessState{Installed: true, Error: "Settings are disabled!", CheckedAt: agora}},
		{"aaaa-0005", "pc-novo", "Windows 11 Pro", true, nil},
		{"aaaa-0006", "pc-antigo", "Windows 11 Pro", false, nil},
		{"aaaa-0007", "srv-linux", "Ubuntu 26.04", false, nil},
	}
	for _, m := range maquinas {
		_, _ = st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: m.id, OS: protocol.OSInfo{Hostname: m.host}})
		if m.cap {
			_ = st.SetMachineCapabilities(ctx, m.id, []string{protocol.CapabilityRemoteAccess})
		}
		if m.ra != nil {
			if err := st.SaveHostState(ctx, m.id, &protocol.MachineState{CollectedAt: agora, RemoteAccess: m.ra}, ""); err != nil {
				t.Fatal(err)
			}
		}
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: m.id, Hostname: m.host, OS: m.os, State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora})
	}
	src.fleet.EvaluatedAt = agora

	// Desligado.
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "está desligado") || !strings.Contains(b, "Configuração › Parâmetros › Acesso remoto") {
		t.Fatal("desligado")
	}
	if _, err := params.Apply(ctx, map[string]string{api.RustDeskServerKey: "rd.exemplo.local", api.RustDeskKeyKey: "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA=",
		api.RustDeskRelayKey: "203.0.113.10"}, "admin"); err != nil {
		t.Fatal(err)
	}
	b := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoTeste, nil).Body.String()
	for _, quer := range []string{"6 máquina(s) Windows", ">pc-pronto</a>", "<code>111 222 333</code>", ">pc-senha</a>", "fora (pelo relé)",
		"conexão sem aceite na tela", "instale pela Central", "Settings are disabled!", "o agente confere no próximo check-in", "atualize o agente",
		`class="ativa" aria-current="page">Acesso remoto</a>`} {
		if !strings.Contains(b, quer) {
			t.Errorf("página: faltou %q", quer)
		}
	}
	if strings.Contains(b, "srv-linux") {
		t.Error("o Linux entrou")
	}
	// A senha aberta vem primeiro.
	if strings.Index(b, "pc-senha") > strings.Index(b, "pc-pronto") {
		t.Error("ordem: a senha aberta primeiro")
	}
	// Filtro e busca.
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto?situacao=erro", sessaoTeste, nil).Body.String(); !strings.Contains(b, "pc-erro") || strings.Contains(b, ">pc-pronto</a>") {
		t.Error("filtro")
	}
	if b := pagina(h, "GET", "/painel/inventario/acesso-remoto?q=444", sessaoTeste, nil).Body.String(); !strings.Contains(b, ">pc-senha</a>") || strings.Contains(b, ">pc-pronto</a>") {
		t.Error("busca pelo ID")
	}
}
