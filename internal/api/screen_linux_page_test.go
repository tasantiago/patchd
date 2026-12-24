package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

// A Tela remota num computador com Linux: o cartão aparece, diz antes de pedir quando não dá, e a página da sessão traz as teclas de lá.
func TestTelaRemotaNoLinux(t *testing.T) {
	ctx := t.Context()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.ScreenKey: "1"}, "admin")
	_, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	agora := time.Now().UTC()
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: maq.MachineID, Hostname: "note-ana", OS: "Ubuntu 24.04", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}
	if _, err := st.SaveInventory(ctx, maq.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Family: "linux", Name: "Ubuntu", Version: "24.04", Hostname: "note-ana"}}); err != nil {
		t.Fatal(err)
	}
	contata := func(linux *protocol.LinuxState, caps ...string) {
		t.Helper()
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: append(caps, protocol.CapabilityJobs), State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Linux: linux}})
		if r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, corpo); r.Code >= 300 {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
	}
	cartao := func() string {
		_, b, _ := strings.Cut(pagina(h, "GET", "/painel/maquinas/"+maq.MachineID, sessaoAdmin, nil).Body.String(), `id="tela-remota"`)
		b, _, _ = strings.Cut(b, `<div class="card"`) // o próximo cartão
		return b
	}
	contata(nil)
	if b := cartao(); !strings.Contains(b, "precisa do agente atual e do zenity") || strings.Contains(b, "<form") {
		t.Errorf("sem o zenity: %s", b)
	}
	for motivo, quer := range map[string]string{protocol.ScreenBlockWayland: "escolhe a opção com Xorg ou X11", protocol.ScreenBlockReader: "instale “Leitor da tela do GNOME” pela aba Software"} {
		contata(&protocol.LinuxState{Display: protocol.LinuxWayland, ScreenBlock: motivo}, protocol.CapabilityScreen, protocol.CapabilityLinuxInstall)
		if b := cartao(); !strings.Contains(b, quer) || strings.Contains(b, "<form") {
			t.Errorf("no Wayland, %s: %s", motivo, b)
		}
		// Na página do Linux, o que se resolve em todos de uma vez: só o programa que falta.
		b := pagina(h, "GET", "/painel/linux", sessaoAdmin, nil).Body.String()
		if tem := strings.Contains(b, `programa=leitor-da-tela#nova">Instalar em todos</a>`); tem != (motivo == protocol.ScreenBlockReader) {
			t.Errorf("%s na página do Linux: %v", motivo, tem)
		}
	}
	for _, s := range []*protocol.LinuxState{{Display: protocol.LinuxWayland, Desktop: "GNOME"}, {Display: protocol.LinuxX11, Desktop: "Cinnamon"}} {
		contata(s, protocol.CapabilityScreen)
		if b := cartao(); !strings.Contains(b, "Pedir para ver a tela") {
			t.Errorf("no %s: %s", s.Display, b)
		}
	}
	r := pagina(h, "POST", "/painel/maquinas/"+maq.MachineID+"/tela", sessaoAdmin, url.Values{"motivo": {"conferir a mensagem de erro"}, "modo": {"controlar"}, "minutos": {"15"}, "largura": {"1280"}})
	s, ok := strings.CutPrefix(local(r), "/painel/tela/")
	if !ok {
		t.Fatal(local(r))
	}
	enviaTela(t, h, maq.Credential, s, protocol.ScreenStateActive, quadroJPEG(t, 64, 36), protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "64x36")
	b := pagina(h, "GET", "/painel/tela/"+s, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{`value="win">Super</button>`, `value="win+d">Super&#43;D</button>`, `value="ctrl+alt+t">Terminal</button>`, `value="alt+f2">Executar`, `value="ctrl+c">`} {
		if !strings.Contains(strings.ReplaceAll(b, "&#43;", "+"), strings.ReplaceAll(quer, "&#43;", "+")) {
			t.Errorf("falta %s", quer)
		}
	}
	if strings.Contains(b, "Gerenciador de Tarefas") || strings.Contains(b, "⊞") {
		t.Error("teclas do Windows num Linux")
	}
	pagina(h, "POST", "/painel/tela/"+s+"/tecla", sessaoAdmin, url.Values{"tecla": {"ctrl+alt+t"}})
	if _, rep := enviaTela(t, h, maq.Credential, s, protocol.ScreenStateActive, nil); len(rep.Inputs) != 1 || rep.Inputs[0].Key != "ctrl+alt+t" {
		t.Errorf("a tecla não chegou: %+v", rep)
	}
}
