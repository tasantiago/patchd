package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A política só vai a quem entende; o disparo entra uma vez, toca o aviso e aparece na máquina, no
// parque e na linha do tempo; o isolamento que o agente fez sozinho diz que foi ele.
func TestIscas(t *testing.T) {
	ctx := context.Background()
	toques, modo := 0, "avisar"
	h, st, _ := ambientePaginas(t, api.WithAlarm(func() { toques++ }), api.WithSettings(parametrosFixos{api.BaitKey: modo}))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	contata := func(caps []string, hits []protocol.BaitHit, iso *protocol.Isolation) protocol.CheckinResponse {
		t.Helper()
		s := estadoFora("fulano")
		s.Baits, s.Isolation = hits, iso
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: caps, State: s})
		r := envia(h, "POST", "/api/v1/agent/checkin", cred, b)
		var resp protocol.CheckinResponse
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		return resp
	}
	if p := contata([]string{protocol.CapabilityJobs}, nil, nil).Bait; p != nil {
		t.Errorf("agente anterior recebeu a política: %+v", p)
	}
	caps := []string{protocol.CapabilityBait, protocol.CapabilityIsolate}
	if p := contata(caps, nil, nil).Bait; p == nil || !p.On || p.Isolate {
		t.Errorf("política: %+v", p)
	}
	aba := func() string {
		return pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoTeste, nil).Body.String()
	}
	if strings.Contains(aba(), "sequestro de arquivos") {
		t.Error("quadro sem disparo")
	}
	hit := protocol.BaitHit{At: time.Now(), Folder: `C:\Users\ana\0-patchd-nao-apagar`, What: []string{"fotos.jpg: conteúdo <b>trocado", strings.Repeat("x", 5000)}, Isolated: true,
		Writers: []protocol.BaitWriter{{Name: "cifra.exe", PID: 4242, Bytes: 90 << 20}}}
	iso := &protocol.Isolation{Since: time.Now(), Until: time.Now().Add(24 * time.Hour), Proven: true, Bait: true}
	for range 3 { // o agente repete por 24 horas
		contata(caps, []protocol.BaitHit{hit, {Folder: "sem hora"}}, iso)
	}
	l, _ := st.BaitHits(ctx, store.BaitFilter{})
	if len(l) != 1 || toques != 1 || len(l[0].What[1]) > 1100 {
		t.Fatalf("%d disparos, %d toques", len(l), toques)
	}
	if hs, ok, _ := st.HostState(ctx, maqWin); !ok || len(hs.State.Baits) != 0 {
		t.Error("o disparo ficou no estado da máquina")
	}
	for onde, b := range map[string]string{"aba": aba(), "parque": pagina(h, "GET", "/painel/seguranca", sessaoTeste, nil).Body.String(),
		"linha do tempo": pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba=tempo", sessaoTeste, nil).Body.String()} {
		if !strings.Contains(b, "sequestro de arquivos") || !strings.Contains(b, "&lt;b&gt;trocado") {
			t.Errorf("%s sem o disparo", onde)
		}
		if onde == "aba" && (!strings.Contains(b, "cifra.exe (PID 4242") || !strings.Contains(b, "já isolou") || !strings.Contains(b, "isca (automático)")) {
			t.Error("a aba não diz quem gravava, o que foi feito e quem isolou")
		}
	}
}
