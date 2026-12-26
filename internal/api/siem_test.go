package api_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
)

func eventos(t *testing.T, st *store.Memory) (acoes []string, todos []store.SecurityEvent) {
	t.Helper()
	todos, err := st.SecurityEventsAfter(t.Context(), 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range todos {
		acoes = append(acoes, e.Action)
	}
	return acoes, todos
}

// O que antes só ia para o log do servidor: quem entra no parque, quem é recusado, a credencial que não vale, o formulário de outro site.
func TestEventosDeSegurancaParaOSIEM(t *testing.T) {
	par := parametrosFixos{}
	h, st, _ := ambientePaginas(t, api.WithSettings(par))
	tudo := func() {
		tok := novoToken(t, st)
		w := registro(h, tok, "203.0.113.9", true, maquinaFalsa(1))
		var e protocol.EnrollResponse
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		falso, _ := identity.NewSecret(identity.EnrollmentPrefix)
		for range 3 {
			registro(h, falso, "192.0.2.77", false, maquinaFalsa(2))
			cred, _ := identity.NewSecret(identity.CredentialPrefix)
			envia(h, "POST", "/api/v1/agent/checkin", cred, []byte("{}"))
			r := httptest.NewRequest("POST", "/painel/patch/aprovar", nil)
			r.Header.Set("Origin", "https://mal.exemplo")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		// O computador perde o firewall, e volta.
		for i, on := range []bool{true, false, true} {
			p := &protocol.Posture{CollectedAt: time.Now(), OS: "windows", Firewall: &protocol.PostureFirewall{Enabled: new(on)}}
			b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now(), State: &protocol.MachineState{CollectedAt: time.Now().Add(time.Duration(i) * time.Second), Posture: p}})
			if r := envia(h, "POST", "/api/v1/agent/checkin", e.Credential, b); r.Code != http.StatusOK {
				t.Fatalf("check-in: %d %s", r.Code, r.Body)
			}
		}
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now(), State: &protocol.MachineState{CollectedAt: time.Now(),
			Baits: []protocol.BaitHit{{At: time.Now(), Folder: `C:\Users\ana`, What: []string{"orçamento.xlsx: conteúdo trocado"}}}}})
		envia(h, "POST", "/api/v1/agent/checkin", e.Credential, b)
	}
	tudo()
	if a, _ := eventos(t, st); len(a) != 0 {
		t.Fatalf("desligado, e guardou %v", a)
	}
	par[siem.AddrKey] = "tls://siem.exemplo.local"
	h, st, _ = ambientePaginas(t, api.WithSettings(par))
	tudo()
	a, l := eventos(t, st)
	if quer := []string{siem.MachineEnrolled, siem.EnrollRefused, siem.BadCredential, siem.OtherOrigin, siem.PostureAction("firewall", true), siem.PostureAction("firewall", false), siem.Bait}; !slices.Equal(a, quer) {
		t.Fatalf("eventos: %v", a)
	}
	for i, quer := range []string{"windows, agente 0.91.0, pelo relé", "token desconhecido", "revogada, de máquina aposentada ou de outro servidor", "origem: https://mal.exemplo"} {
		if l[i].Detail != quer {
			t.Errorf("%s: %q", l[i].Action, l[i].Detail)
		}
	}
	if l[0].Target != "falso-1" || l[0].MachineID == "" || l[1].Remote != "192.0.2.77" || l[4].MachineID != l[0].MachineID || !strings.Contains(l[6].Detail, "orçamento.xlsx") {
		t.Errorf("%+v", l)
	}
}

// O quadro da aba Auditoria e o botão de teste, com um SIEM que responde e um que não.
func TestQuadroDoSIEM(t *testing.T) {
	par := parametrosFixos{}
	h, st, _ := ambientePaginas(t, api.WithSettings(par))
	aba := func(sessao, q string) string {
		_, b, _ := strings.Cut(pagina(h, "GET", "/painel/configuracao?aba=auditoria"+q, sessao, nil).Body.String(), `id="siem"`)
		b, _, _ = strings.Cut(b, `<form class="busca"`)
		return b
	}
	testa := func() url.Values {
		u, _ := url.Parse(local(pagina(h, "POST", "/painel/configuracao/auditoria/siem", sessaoAdmin, nil)))
		return u.Query()
	}
	if b := aba(sessaoAdmin, ""); !strings.Contains(b, "Desligado.") || strings.Contains(b, "<form") {
		t.Errorf("desligado: %s", b)
	}
	if v := testa(); v.Get("siem") != "o envio está desligado" {
		t.Error(v)
	}
	if b := aba(sessaoTeste, ""); b != "" {
		t.Errorf("a leitura vê o quadro: %s", b)
	}
	if r := pagina(h, "POST", "/painel/configuracao/auditoria/siem", sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("a leitura testa o envio: %d", r.Code)
	}
	// O próprio servidor não é um SIEM: a mesma recusa dos outros endereços digitados na tela.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	par[siem.AddrKey], par[siem.FormatKey] = "tcp://"+l.Addr().String(), siem.JSON
	v := testa()
	if v.Get("siem") == "ok" || v.Get("aba") != "auditoria" {
		t.Errorf("%v", v)
	}
	if b := aba(sessaoAdmin, "&"+url.Values{"siem": {"x<b>"}}.Encode()); !strings.Contains(b, "O teste não saiu: x&lt;b&gt;.") || !strings.Contains(b, "em JSON. Nenhum evento mandado ainda.") {
		t.Errorf("%s", b)
	}
	if ev, _ := st.AuditEvents(t.Context(), store.AuditFilter{Action: "siem.testar"}); len(ev) != 1 || !strings.HasPrefix(ev[0].Target, "tcp://") {
		t.Errorf("trilha: %+v", ev)
	}
	desde := time.Now().Add(-time.Hour).UTC()
	_ = st.StartSIEM(t.Context())
	_ = st.SaveSIEM(t.Context(), store.SIEMState{Sent: 12, SentAt: &desde, Failing: &desde, Problem: "o SIEM recusou a conexão"})
	if b := aba(sessaoAdmin, "&siem=ok"); !strings.Contains(b, "12 eventos mandados") || !strings.Contains(b, ">parado<") || !strings.Contains(b, "o SIEM recusou a conexão") || !strings.Contains(b, "Evento de teste mandado") {
		t.Errorf("parado: %s", b)
	}
	if b := pagina(h, "GET", "/painel/", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "O SIEM não recebe os eventos desde") {
		t.Error("a página inicial não diz que o envio parou")
	}
	if b := pagina(h, "GET", "/painel/", sessaoTeste, nil).Body.String(); strings.Contains(b, "O SIEM não recebe") {
		t.Error("a leitura vê o aviso do SIEM")
	}
}
