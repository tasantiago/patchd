package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O que a recuperação conta vai para a página, o computador, a linha do tempo, o CSV e a página inicial; e o parâmetro chega ao agente.
func TestRecuperacaoDoAgente(t *testing.T) {
	par := &parametrosVivos{parametrosFixos: parametrosFixos{}}
	h, st, _ := ambientePaginas(t, api.WithSettings(par))
	cred, agora := credencialDe(t, st, maqWin), time.Now().UTC()
	contata := func() (r protocol.CheckinResponse) {
		t.Helper()
		b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: agora})
		w := envia(h, "POST", "/api/v1/agent/checkin", cred, b)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &r) != nil {
			t.Fatal(w.Code, w.Body)
		}
		return r
	}
	conta := func(quer int, l ...protocol.RecoveryIncident) {
		t.Helper()
		b, _ := json.Marshal(protocol.RecoveryReport{Incidents: l})
		if w := envia(h, "POST", protocol.RecoveryPath, cred, b); w.Code != quer {
			t.Fatalf("%d, e não %d: %s", w.Code, quer, w.Body)
		}
	}
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	if contata().NoRecovery {
		t.Error("de fábrica, ligada")
	}
	par.muda(api.RecoveryKey, "0")
	if !contata().NoRecovery {
		t.Error("desligada, o agente tem de saber")
	}
	if b := ver(semAgente + "?ver=recuperacao"); !strings.Contains(b, "A recuperação automática está desligada") || !strings.Contains(b, "Nenhum agente parou nos últimos 30 dias") {
		t.Error("a página desligada e vazia")
	}
	par.muda(api.RecoveryKey, "1")
	if b := ver(semAgente); strings.Contains(b, "Agente que parou") {
		t.Error("sem nada, não há o que dizer")
	}

	if w := envia(h, "POST", protocol.RecoveryPath, "", []byte(`{}`)); w.Code != http.StatusUnauthorized {
		t.Error("sem credencial:", w.Code)
	}
	conta(http.StatusUnprocessableEntity)
	conta(http.StatusUnprocessableEntity, protocol.RecoveryIncident{Since: agora, Problem: "outro"})

	// Voltou sozinho: fica na página e na linha do tempo, sem alarme.
	fim := agora.Add(-110 * time.Minute)
	conta(http.StatusOK, protocol.RecoveryIncident{Since: agora.Add(-2 * time.Hour), Problem: protocol.RecoveryStopped, Tries: 1, FixedAt: &fim, Ours: true, Why: "parado por <alguém>"})
	b := ver(semAgente + "?ver=recuperacao")
	if f := faltando(b, `<span class="kpi-rot">Agente que parou</span><span class="kpi-val v-verde">1</span>`, "O serviço foi parado", "parado por &lt;alguém&gt;", "Voltou sozinho em 10 min", "1 vez(es)"); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	if b := ver(semAgente); strings.Contains(b, `id="recuperacao"`) {
		t.Error("sem filtro, só o que pede alguém")
	}
	maq := "/painel/maquinas/" + maqWin
	if b := ver(maq); strings.Contains(b, "🩺 O agente parou") {
		t.Error("o que voltou não é aviso na página do computador")
	}
	if b := ver(maq + "?aba=tempo&tipo=agente"); !strings.Contains(b, "O agente parou: o serviço foi parado") || !strings.Contains(b, "Voltou sozinho em 10 min") {
		t.Errorf("a linha do tempo:\n%s", b)
	}
	if b := ver("/painel/"); strings.Contains(b, "O agente para e precisa de alguém") {
		t.Error("a página inicial, à toa")
	}

	// Não voltou.
	conta(http.StatusOK, protocol.RecoveryIncident{Since: agora.Add(-time.Hour), Problem: protocol.RecoveryNoProgram, Tries: 3, Failure: "acesso negado"})
	if b := ver(semAgente); !strings.Contains(b, `<div class="card" id="recuperacao">`) || !strings.Contains(b, "Não voltou, com 3 tentativa(s)") || strings.Contains(b, "Voltou sozinho em 10") || !strings.Contains(b, `v-vermelho">1</span>`) {
		t.Errorf("o que pede alguém:\n%s", b)
	}
	if b := ver(maq); !strings.Contains(b, "🩺 O agente parou há 1 h: o programa sumiu do computador (acesso negado). A recuperação tentou 3 vez(es) e ele não voltou.") {
		t.Errorf("a página do computador:\n%s", b)
	}
	if b := ver("/painel/"); !strings.Contains(b, "O agente para e precisa de alguém") {
		t.Error("a página inicial")
	}
	if c := ver(semAgente + ".csv?ver=recuperacao"); strings.Count(c, "o agente parou") != 2 || !strings.Contains(c, "Não voltou, com 3 tentativa(s)") {
		t.Errorf("CSV:\n%s", c)
	}
	if b := ver(semAgente + "?ver=recuperacao&q=negado"); strings.Contains(b, "alguém&gt;") || !strings.Contains(b, "acesso negado") {
		t.Error("a busca")
	}

	// O agente falou depois disso: não precisa de ninguém. Com a terceira na semana, volta a precisar.
	contata()
	if b := ver(maq); strings.Contains(b, "🩺 O agente parou") {
		t.Error("ele voltou a falar")
	}
	ja := agora.Add(-time.Minute)
	conta(http.StatusOK, protocol.RecoveryIncident{Since: agora.Add(-30 * time.Minute), Problem: protocol.RecoveryStopped, Tries: 1, FixedAt: &ja, Ours: true})
	if b := ver(maq); !strings.Contains(b, "O agente parou 3 vezes em 7 dias, e voltou.") {
		t.Errorf("a toda hora:\n%s", b)
	}
	if l, _ := st.Recoveries(t.Context(), store.RecoveryFilter{}); len(l) != 3 {
		t.Errorf("%+v", l)
	}
}

// Um computador com defeito não enche o banco nem o log.
func TestRecuperacaoTemLimite(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	b, _ := json.Marshal(protocol.RecoveryReport{Incidents: []protocol.RecoveryIncident{{Since: time.Now(), Problem: protocol.RecoveryStopped}}})
	codigo := 0
	for range 80 {
		if codigo = envia(h, "POST", protocol.RecoveryPath, cred, b).Code; codigo != http.StatusOK {
			break
		}
	}
	if codigo != http.StatusTooManyRequests {
		t.Error(codigo)
	}
}
