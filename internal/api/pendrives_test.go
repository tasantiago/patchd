package api_test

import (
	"encoding/json"
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Só com o parâmetro ligado; entra uma vez, sai do estado, e a página diz em que outros computadores o
// mesmo pen drive esteve. A leitura não vê.
func TestPenDrives(t *testing.T) {
	ctx := t.Context()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{}}
	h, st, _ := ambientePaginas(t, api.WithSettings(par))
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	agora := time.Now()
	contata := func(id, cred string, usb ...protocol.USBDevice) bool {
		t.Helper()
		s := estadoFora("fulano")
		s.USB = usb
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: agora, State: s})
		r := envia(h, "POST", "/api/v1/agent/checkin", cred, b)
		var resp protocol.CheckinResponse
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		if hs, ok, _ := st.HostState(ctx, id); !ok || len(hs.State.USB) != 0 {
			t.Error("ficou no estado da máquina")
		}
		return resp.PenDrives
	}
	const outra = "0f3c9a1e-7b52-4c1d-9e77-000000000001"
	um, dois := credencialDe(t, st, maqWin), credencialDe(t, st, outra)
	pen := protocol.USBDevice{Name: "Kingston <b>", Serial: "E0D55EA5", Bytes: 31_000_000_000, FirstAt: agora.Add(-2 * time.Hour), LastAt: agora}
	semSerie := protocol.USBDevice{Name: "Genérico", LastAt: agora}
	const pag = "/painel/seguranca/pen-drives"
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	if contata(maqWin, um, pen) {
		t.Error("desligado de fábrica")
	}
	if l, _ := st.USBDevices(ctx, store.USBFilter{}); len(l) != 0 {
		t.Errorf("guardou desligado: %+v", l)
	}
	if b := ver(pag); !strings.Contains(b, "A anotação está <b>desligada</b>") {
		t.Error("não diz que está desligado")
	}
	par.muda(api.PenDrivesKey, "1")
	for range 2 {
		if !contata(maqWin, um, pen, semSerie) || !contata(outra, dois, pen, semSerie, protocol.USBDevice{Name: "SanDisk", Serial: "Z9", LastAt: agora}) {
			t.Error("o agente não foi avisado")
		}
	}
	b := ver(pag)
	if strings.Count(b, "<code>E0D55EA5</code>") != 2 || strings.Count(b, "esteve em mais 1") != 2 || !strings.Contains(b, "Kingston &lt;b&gt;") || !strings.Contains(b, "31 GB") || strings.Count(b, "não tem</span>") != 2 {
		t.Errorf("a lista:\n%s", b)
	}
	if b := ver(pag + "?ver=varios"); strings.Count(b, "<code>E0D55EA5</code>") != 2 || strings.Contains(b, "SanDisk") || strings.Contains(b, "Genérico") {
		t.Errorf("em mais de um:\n%s", b)
	}
	if b := ver(pag + "?q=z9"); !strings.Contains(b, "SanDisk") || strings.Contains(b, "E0D55EA5</code>") {
		t.Error("a busca")
	}
	if b := html.UnescapeString(ver("/painel/maquinas/" + maqWin + "?aba=seguranca")); !strings.Contains(b, `href="`+pag+`?q=E0D55EA5">esteve em mais 1</a>`) {
		t.Error("a aba do computador")
	}
	if b := ver("/painel/maquinas/" + maqWin + "?aba=tempo"); !strings.Contains(b, "Pen drive ligado pela primeira vez: Kingston &lt;b&gt;") {
		t.Error("a linha do tempo")
	}
	// A leitura não vê o que as pessoas ligam.
	if r := pagina(h, "GET", pag, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	for _, aba := range []string{"seguranca", "tempo"} {
		if b := pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba="+aba, sessaoTeste, nil).Body.String(); strings.Contains(b, "Kingston") || strings.Contains(b, pag) {
			t.Errorf("leitura vê em %s", aba)
		}
	}
}
