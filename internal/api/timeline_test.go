package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As anotações (quem pode, fixar, soltar, apagar, escape) e a linha do tempo, com o filtro e o
// detalhe do job só para o admin.
func TestLinhaDoTempoEAnotacoes(t *testing.T) {
	ctx, agora := context.Background(), time.Now().UTC()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	base := "/painel/maquinas/" + maqWin
	ver := func(q, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", base+q, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", q, r.Code)
		}
		return r.Body.String()
	}
	faz := func(sessao string, kv ...string) (int, string) {
		f := url.Values{}
		for i := 0; i < len(kv); i += 2 {
			f.Set(kv[i], kv[i+1])
		}
		r := pagina(h, "POST", base+"/anotacoes", sessao, f)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if b := ver("?aba=tempo", sessaoTeste); !strings.Contains(b, "Nada mudou nesse período") || !strings.Contains(b, "Nenhuma anotação") || strings.Contains(b, "/anotacoes\"") {
		t.Error("vazia, e a leitura não escreve")
	}
	if c, _ := faz(sessaoTeste, "op", "anotar", "texto", "x"); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	if _, loc := faz(sessaoAdmin, "op", "anotar", "texto", "   "); !strings.Contains(loc, "nota-erro=") {
		t.Error(loc)
	}
	faz(sessaoAdmin, "op", "anotar", "texto", "Placa de rede falha\r\ncom o cabo <original>", "fixar", "1")
	faz(sessaoAdmin, "op", "anotar", "texto", "segunda nota")
	b := ver("", sessaoTeste)
	if !strings.Contains(b, "📝 Placa de rede falha\ncom o cabo &lt;original&gt;") || strings.Contains(b, "segunda nota") {
		t.Error("a fixada aparece no topo, escapada")
	}
	l, _ := st.MachineNotes(ctx, maqWin)
	if len(l) != 2 || l[1].By != "thyago" {
		t.Fatalf("%+v", l)
	}
	faz(sessaoAdmin, "op", "soltar", "nota", "1")
	if strings.Contains(ver("", sessaoTeste), "Placa de rede") {
		t.Error("solta")
	}
	faz(sessaoAdmin, "op", "apagar", "nota", "2")
	if _, loc := faz(sessaoAdmin, "op", "apagar", "nota", "2"); !strings.Contains(loc, "não existe mais") {
		t.Error(loc)
	}
	if c, _ := faz(sessaoAdmin, "op", "explodir"); c != http.StatusBadRequest {
		t.Errorf("op ruim: %d", c)
	}

	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix})
	pagina(h, "POST", base+"/corrigir", sessaoAdmin, url.Values{"correcao": {jobs.QuickFixDNS}})
	js, _ := st.Jobs(ctx, maqWin, 1)
	mandaResultado(t, h, cred, js[0].ID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: `C:\Users\ana <x>`, FinishedAt: agora})
	checkinCom(t, h, cred, posturaWin(nil))
	checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) { p.UAC = bp(false) }))
	if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Account: "ana", Category: "lento", Text: "lento demais", CreatedAt: agora}); err != nil {
		t.Fatal(err)
	}
	b = ver("?aba=tempo", sessaoAdmin)
	for _, quer := range []string{"Controle de Conta de Usuário (UAC): de", "Pedido de ajuda nº 1: Computador lento", "Correção rápida: ", `C:\Users\ana &lt;x&gt;`, "Anotação", "tipo=seguranca"} {
		if !strings.Contains(b, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Contains(ver("?aba=tempo", sessaoTeste), `C:\Users\ana`) {
		t.Error("o detalhe do job é do admin")
	}
	if b := ver("?aba=tempo&tipo=ajuda", sessaoTeste); !strings.Contains(b, "lento demais") || strings.Contains(b, "Conta de Usuário (UAC): de") {
		t.Error("filtro")
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "maquina.anotacao"}); len(ev) != 4 {
		t.Errorf("trilha: %d", len(ev))
	}
}

// No robô: a nota aparece no /maquina; anotar pede texto e código.
func TestAnotarNoRobo(t *testing.T) {
	r := novoRobo(t)
	b := tgBotao(r.diz(t, "/maquina 60ef97e4"), "Anotar")
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Anotar como thyago?") {
		t.Fatalf("%s", s)
	}
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	r.diz(t, "troquei a <fonte>")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Anotado por thyago") {
		t.Fatalf("%s", s)
	}
	if s := tgTexto(r.diz(t, "/maquina 60ef97e4")); !strings.Contains(s, "📝 troquei a <fonte> (thyago, agora)") {
		t.Errorf("%s", s)
	}
}
