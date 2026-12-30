package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

var capsIsolar = []string{protocol.CapabilityJobs, protocol.CapabilityIsolate, protocol.CapabilityMessage}

// contato faz o check-in da máquina, isolada ou não.
func contato(t *testing.T, h http.Handler, cred string, i *protocol.Isolation) {
	t.Helper()
	st := estadoFora("fulano")
	st.Isolation = i
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: capsIsolar, State: st})
	if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
}

func TestIsolarDaRede(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	maq := "/painel/maquinas/" + maqWin
	aba := func(sessao string) string { return pagina(h, "GET", maq+"?aba=seguranca", sessao, nil).Body.String() }
	manda := func(sessao, onde string, f url.Values) (int, string) {
		r := pagina(h, "POST", maq+onde, sessao, f)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	pedido := url.Values{"horas": {"24"}, "motivo": {"abriu o anexo do golpe"}, "avisar": {"1"}}
	if _, loc := manda(sessaoAdmin, "/isolar", pedido); !strings.Contains(loc, "atualize o agente") {
		t.Errorf("agente anterior: %s", loc)
	}
	contato(t, h, cred, nil)
	if b := aba(sessaoAdmin); !strings.Contains(b, "Isolar da rede") || !strings.Contains(b, `class="perigo"`) {
		t.Error("sem o quadro de isolar")
	}
	if strings.Contains(aba(sessaoN1), maq+"/isolar") {
		t.Error("o atendimento vê o botão que não pode usar")
	}
	for _, s := range []string{sessaoN1, sessaoTeste} {
		for _, onde := range []string{"/isolar", "/isolar/voltar"} {
			if c, _ := manda(s, onde, pedido); c != http.StatusForbidden {
				t.Errorf("%s sem ser admin: %d", onde, c)
			}
		}
	}
	for quer, f := range map[string]url.Values{"o motivo": {"horas": {"24"}, "motivo": {"x"}}, "prazo inválido": {"horas": {"9999"}, "motivo": {"suspeita"}}} {
		if _, loc := manda(sessaoAdmin, "/isolar", f); !strings.Contains(loc, quer) {
			t.Errorf("quero %q: %s", quer, loc)
		}
	}
	if _, loc := manda(sessaoAdmin, "/isolar/voltar", nil); !strings.Contains(loc, "não está isolado") {
		t.Errorf("voltar sem isolar: %s", loc)
	}
	if _, loc := manda(sessaoAdmin, "/isolar", pedido); strings.Contains(loc, "erro") {
		t.Fatal(loc)
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	if len(l) != 2 || l[0].Type != jobs.TypeMessage || l[1].Type != jobs.TypeIsolate {
		t.Fatalf("jobs: %+v", l)
	}
	iso, _, _ := st.JobForMachine(ctx, maqWin, l[1].ID)
	if d := time.Until(iso.NotAfter); d < 23*time.Hour || strings.Contains(iso.Payload, "golpe") {
		t.Errorf("vale %s, payload %s", d, iso.Payload)
	}
	b := aba(sessaoAdmin)
	if !strings.Contains(b, "Esperando o computador responder") || !strings.Contains(b, `http-equiv="refresh"`) || !strings.Contains(b, "Devolver à rede") {
		t.Error("esperando a máquina")
	}
	// A máquina recebe, isola e conta.
	contato(t, h, cred, nil)
	rep := &protocol.Isolation{JobID: iso.ID, Since: time.Now(), Until: time.Now().Add(24 * time.Hour), Proven: true}
	mandaResultado(t, h, cred, iso.ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "isolado", FinishedAt: time.Now()})
	contato(t, h, cred, rep)
	if j, _, _ := st.JobForMachine(ctx, maqWin, iso.ID); j.State != jobs.StateDone {
		t.Errorf("job: %+v", j)
	}
	for onde, b := range map[string]string{"aba": aba(sessaoN1), "resumo": pagina(h, "GET", maq, sessaoTeste, nil).Body.String(),
		"parque": pagina(h, "GET", "/painel/seguranca", sessaoTeste, nil).Body.String()} {
		if !strings.Contains(b, "Isolado da rede desde") || strings.Contains(b, "não foi confirmado") {
			t.Errorf("%s não diz que está isolado", onde)
		}
	}
	// Prorrogar com recusa da máquina não esconde o isolamento que vale.
	if _, loc := manda(sessaoAdmin, "/isolar", url.Values{"horas": {"72"}, "motivo": {"ainda investigando"}}); strings.Contains(loc, "erro") {
		t.Fatal(loc)
	}
	l, _ = st.Jobs(ctx, maqWin, 10)
	contato(t, h, cred, rep)
	mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultRejected, Detail: "o prazo já passou", FinishedAt: time.Now()})
	if x, _ := st.Isolations(ctx, store.IsolationFilter{Open: true}); len(x) != 1 {
		t.Errorf("a prorrogação recusada encerrou: %+v", x)
	}
	// Voltar: uma vez só.
	if _, loc := manda(sessaoAdmin, "/isolar/voltar", nil); strings.Contains(loc, "erro") {
		t.Fatal(loc)
	}
	if _, loc := manda(sessaoAdmin, "/isolar/voltar", nil); !strings.Contains(loc, "já foi pedida") {
		t.Errorf("duas voltas: %s", loc)
	}
	contato(t, h, cred, nil)
	if b := aba(sessaoAdmin); strings.Contains(b, "Isolado da rede desde") || !strings.Contains(b, "devolvido à rede por thyago") {
		t.Error("de volta, e a página não diz")
	}
	for _, a := range []string{"maquina.isolar", "maquina.voltar_rede"} {
		if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: a}); len(ev) == 0 || ev[0].Target != maqWin {
			t.Errorf("trilha de %s: %+v", a, ev)
		}
	}
	// Desistir antes de a máquina receber: nada chega a ela.
	_, _ = manda(sessaoAdmin, "/isolar", url.Values{"horas": {"4"}, "motivo": {"engano, era outra"}})
	_, _ = manda(sessaoAdmin, "/isolar/voltar", nil)
	l, _ = st.Jobs(ctx, maqWin, 1)
	if l[0].State != jobs.StateCanceled {
		t.Errorf("desistência: %+v", l[0])
	}
	if x, _ := st.Isolations(ctx, store.IsolationFilter{Open: true}); len(x) != 0 {
		t.Errorf("ficou em curso: %+v", x)
	}
	// A falha na máquina encerra, com o motivo.
	_, _ = manda(sessaoAdmin, "/isolar", url.Values{"horas": {"4"}, "motivo": {"suspeita de novo"}})
	contato(t, h, cred, nil)
	l, _ = st.Jobs(ctx, maqWin, 1)
	mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: "deixou de alcançar o servidor <x>", FinishedAt: time.Now()})
	if b := aba(sessaoAdmin); !strings.Contains(b, "não ficou isolado: deixou de alcançar o servidor &lt;x&gt;") {
		t.Error("a falha não aparece")
	}
}

// Relógio errado e número de job absurdo não viram prazo de anos nem derrubam o check-in.
func TestIsolamentoInformadoSemPedido(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	contato(t, h, cred, &protocol.Isolation{JobID: -5, Since: time.Now().Add(1000 * time.Hour), Until: time.Now().Add(100000 * time.Hour)})
	l, _ := st.Isolations(ctx, store.IsolationFilter{Open: true})
	if len(l) != 1 || time.Until(l[0].Until) > 74*time.Hour || l[0].RequestedAt.After(time.Now()) || l[0].JobID != 0 {
		t.Fatalf("%+v", l)
	}
	if hs, ok, _ := st.HostState(ctx, maqWin); !ok || hs.State == nil || hs.State.Isolation != nil {
		t.Error("o isolamento ficou no estado da máquina")
	}
}

func TestIsolarNoRobo(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	fala(t, r.h, cred, estadoFora("fulano"), false)
	if tgBotao(r.diz(t, "/maquina 92fc3b93"), "Isolar da rede") != "" {
		t.Error("agente anterior com o botão")
	}
	contato(t, r.h, cred, nil)
	b := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Isolar da rede")
	r.toca(t, b)
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	r.diz(t, "antivírus acusou agora")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Isolamento por 24 horas pedido por thyago") {
		t.Fatalf("%s", s)
	}
	l, _ := r.st.Isolations(ctx, store.IsolationFilter{Open: true})
	if len(l) != 1 || l[0].Reason != "antivírus acusou agora" || l[0].RequestedBy != "thyago" {
		t.Fatalf("%+v", l)
	}
	contato(t, r.h, cred, nil)
	contato(t, r.h, cred, &protocol.Isolation{JobID: l[0].JobID, Since: time.Now(), Until: l[0].Until, Proven: false})
	det := r.diz(t, "/maquina 92fc3b93")
	if s := tgTexto(det); !strings.Contains(s, "Isolado da rede desde") || !strings.Contains(s, "não foi confirmado") {
		t.Errorf("detalhe: %s", s)
	}
	b = tgBotao(det, "Devolver à rede")
	r.toca(t, b)
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 1))); !strings.Contains(s, "Volta à rede pedida por thyago") {
		t.Errorf("%s", s)
	}
}

// O computador isola, mas não mostra recado (Linux sem o zenity): quem pediu fica sabendo que precisa avisar a pessoa por outro meio.
func TestIsolarSemORecadoNaTela(t *testing.T) {
	const untold = "O recado na tela não pôde ser enviado"
	mudo := func(h http.Handler, cred string) {
		t.Helper()
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityIsolate}, State: estadoFora("fulano")})
		if w := envia(h, "POST", "/api/v1/agent/checkin", cred, b); w.Code != http.StatusOK {
			t.Fatalf("check-in: %d %s", w.Code, w.Body)
		}
	}
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	mudo(h, credencialDe(t, st, maqWin))
	ehWindows(t, st, maqWin)
	for _, avisar := range []bool{true, false} {
		f := url.Values{"horas": {"24"}, "motivo": {"abriu o anexo do golpe"}}
		if avisar {
			f.Set("avisar", "1")
		}
		loc := pagina(h, "POST", "/painel/maquinas/"+maqWin+"/isolar", sessaoAdmin, f).Header().Get("Location")
		b := pagina(h, "GET", strings.TrimSuffix(loc, "#isolar"), sessaoAdmin, nil).Body.String()
		if strings.Contains(b, untold) != avisar || !strings.Contains(b, "Isolamento da rede pedido") {
			t.Errorf("avisar %v: %s", avisar, loc)
		}
	}

	r := novoRobo(t)
	mudo(r.h, credencialDe(t, r.st, maqWin))
	ehWindows(t, r.st, maqWin)
	b := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Isolar da rede")
	r.toca(t, b)
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	r.diz(t, "antivírus acusou agora")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Isolamento por 24 horas pedido") || !strings.Contains(s, untold) || strings.Contains(s, "recebe um recado") {
		t.Errorf("robô: %s", s)
	}
}
