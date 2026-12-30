package api_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

// A conversa com o banco falhando: cada página e cada ação, dos dois lados, com cada consulta do caminho falhando uma vez. Ninguém lê que a
// conversa não existe por causa da falha, e o que deu erro não ficou gravado: repetir não manda a mensagem duas vezes.
func TestConversaComOBancoFalhando(t *testing.T) {
	st, ctx, agora := postgresDeTeste(t), t.Context(), time.Now().UTC()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", agora.Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	cred, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: maqWin, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", CollectedAt: agora, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "thyago", Role: panel.RoleAdmin, Source: panel.SourceAD, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
	}
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := params.Apply(ctx, map[string]string{api.ScreenKey: "1"}, "admin"); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: maqWin, Hostname: "PC900001", OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}}
	certo := api.New(st, slog.New(slog.DiscardHandler), api.WithJobKey(priv), api.WithCompliance(src), api.WithSettings(params))
	falha := &falhaNaConsulta{sql: "desarmada"}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		certo.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chaveFalha{}, falha)))
	})
	chamadaNoCheckin(t, h, cred, protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityTalk)

	total := 0
	// falhando repete o passo com a consulta 1, 2, 3... falhando, até ele passar; confere cada resposta com erro.
	falhando := func(onde string, faz func() (code int, body string), depois func(code int, sql string)) {
		t.Helper()
		for k := 1; ; k++ {
			falha.arma(k)
			code, body := faz()
			sql := falha.desarma()
			if depois != nil {
				depois(code, sql)
			}
			if sql == "" {
				if code >= 400 {
					t.Fatalf("%s sem falha: %d %s", onde, code, body)
				}
				return
			}
			total++
			if code == http.StatusNotFound || strings.Contains(body, "SQLSTATE") || strings.Contains(body, "context canceled") {
				t.Errorf("%s: %d quando falha %.90s", onde, code, sql)
			}
			if k > 80 {
				t.Fatalf("%s: mais de 80 consultas", onde)
			}
		}
	}
	painel := func(method, path string, form url.Values) func() (int, string) {
		return func() (int, string) {
			r := pagina(h, method, path, sessaoAdmin, form)
			if l := r.Result().Header.Get("Location"); strings.Contains(l, "erro=") {
				return http.StatusBadGateway, l
			}
			return r.Code, r.Body.String()
		}
	}
	agente := func(q protocol.TalkRequest) func() (int, string) {
		return func() (int, string) { _, c := conversaNoAgente(t, h, cred, q); return c, "" }
	}

	// Abrir: a que ficou aberta apesar do erro impediria a próxima; a que passou é encerrada para repetir.
	falhando("abrir", painel("POST", "/painel/maquinas/"+maqWin+"/conversa", url.Values{"mensagem": {"Bom dia!"}}), func(code int, sql string) {
		l, err := st.Talks(ctx, store.TalkFilter{Open: true})
		if err != nil || (len(l) == 1) != (code == http.StatusSeeOther) {
			t.Fatalf("abrir: %d com %d aberta(s) quando falha %.90s (%v)", code, len(l), sql, err)
		}
		if len(l) == 1 && sql != "" {
			if _, err := st.CloseTalk(ctx, l[0].ID, "t", store.TalkClosed, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	})
	l, err := st.Talks(ctx, store.TalkFilter{Open: true})
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	id := l[0].ID
	conversa := fmt.Sprintf("/painel/conversas/%d", id)
	linhas := func() int {
		t.Helper()
		_, l, _, err := st.Talk(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	n := linhas()
	umaSo := func(onde string) func(int, string) {
		return func(code int, sql string) {
			t.Helper()
			quer := n
			if code < 400 {
				quer++
			}
			if n = linhas(); n != quer {
				t.Errorf("%s: %d com %d linhas (quero %d) quando falha %.90s", onde, code, n, quer, sql)
			}
		}
	}

	falhando("a página", painel("GET", conversa, nil), nil)
	falhando("as mensagens", painel("GET", conversa+"/mensagens", nil), nil)
	falhando("a página do computador", painel("GET", "/painel/maquinas/"+maqWin, nil), nil)
	falhando("a página Acesso remoto", painel("GET", "/painel/inventario/acesso-remoto", nil), nil)
	falhando("a Central lê", agente(protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkRead}), nil)
	falhando("a pessoa escreve", agente(protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkSay, Text: "Oi"}), umaSo("a pessoa escreve"))
	falhando("o técnico escreve", painel("POST", conversa+"/dizer", url.Values{"mensagem": {"Certo"}}), umaSo("o técnico escreve"))
	falhando("pedir a tela", func() (int, string) {
		r := pagina(h, "POST", "/painel/maquinas/"+maqWin+"/tela", sessaoAdmin, url.Values{"motivo": {"chamado 1234, ver a impressora"}, "modo": {"ver"}, "minutos": {"15"}, "largura": {"1024"}, "conversa": {fmt.Sprint(id)}})
		l := r.Result().Header.Get("Location")
		if strings.HasPrefix(l, "/painel/tela/") { // encerra, para a próxima não achar o computador ocupado
			pagina(certo, "POST", l+"/encerrar", sessaoAdmin, url.Values{})
			return r.Code, ""
		}
		if strings.Contains(l, "tela-erro=ocupada") {
			t.Error("a falha deixou o computador ocupado")
		}
		return http.StatusBadGateway, l
	}, nil)
	falhando("terminar", painel("POST", conversa+"/encerrar", nil), nil)
	if c, _, _, err := st.Talk(ctx, id); err != nil || c.Open() {
		t.Errorf("não terminou: %+v %v", c, err)
	}
	t.Logf("%d falhas conferidas", total)
	if total < 30 {
		t.Error("poucas consultas conferidas")
	}
}
