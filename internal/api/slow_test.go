package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Do check-in à página: a leitura sai do estado, vai para a tabela dela, e o parque diz quem demora, o que
// atrasa e o que cai.
func TestLentidaoEQuedas(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	const pag = "/painel/lentidao"
	if b := ver(pag); !strings.Contains(b, "Nenhum computador informou ainda") {
		t.Error("vazio")
	}
	manda := func(e *protocol.Experience) {
		t.Helper()
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Experience: e,
			Users: []protocol.LoggedUser{{Account: contaAna, DisplayName: "Ana Souza", Session: protocol.SessionConsole, Active: true}}}})
		if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
			t.Fatalf("check-in: %d %s", r.Code, r.Body)
		}
	}
	agora := time.Now().UTC()
	manda(&protocol.Experience{CollectedAt: agora, Boot: &protocol.DiagBoot{Seconds: 400, Typical: 400, Samples: 1, Last: agora, Slow: []protocol.DiagBootSlow{{Kind: protocol.BootSlowApp, Name: "Nuvem <b>", Seconds: 65, Count: 1}}},
		Crashes: []protocol.DiagCrash{{Kind: protocol.DiagCrashApp, Name: "editor <x>.exe", Version: "2.0", Count: 3, Last: agora, Detail: "caiu no componente x.dll"}, {Kind: protocol.DiagCrashSystem, Name: "0x00000124", Count: 2, Last: agora}}})
	b := ver(pag)
	for _, quer := range []string{`<td class="nivel-erro">6 min 40 s</td><td>Nuvem &lt;b&gt; (1 min 5 s)</td>`, "Ana Souza", "tela azul 0x00000124 (hardware), 2 vezes", "editor &lt;x&gt;.exe", "caiu no componente x.dll", "/painel/maquinas/" + maqWin + "?aba=diagnostico",
		`href="/painel/lentidao?programa=editor&#43;%3Cx%3E.exe#computadores"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Contains(b, `id="computadores"`) {
		t.Error("sem programa escolhido, a lista dele não aparece")
	}
	if b := ver(pag + "?programa=EDITOR+%3Cx%3E.exe"); !strings.Contains(b, `id="computadores"`) || !strings.Contains(b, "<td>3 vezes</td><td>2.0</td>") {
		t.Errorf("os computadores do programa:\n%s", b)
	}
	if s, _, _ := st.HostState(t.Context(), maqWin); s.State != nil && s.State.Experience != nil {
		t.Error("ficou no estado")
	}
	// Um agente anterior (sem o campo) não apaga a leitura.
	manda(nil)
	if b := ver(pag); !strings.Contains(b, "6 min 40 s") {
		t.Error("apagou")
	}
}
