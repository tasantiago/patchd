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

// O recado na tela pelo painel: só com o agente que mostra, só o admin; o texto vai assinado com
// quem mandou; vale 15 minutos; o resultado aparece em Tarefas.
func TestRecadoNoPainel(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	base := "/painel/maquinas/" + maqDiag
	aba := func(sessao string) string {
		return pagina(h, "GET", base+"?aba=diagnostico", sessao, nil).Body.String()
	}
	manda := func(sessao, texto string) (int, string) {
		r := pagina(h, "POST", base+"/recado", sessao, url.Values{"texto": {texto}})
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if strings.Contains(aba(sessaoAdmin), `id="recado"`) {
		t.Error("agente anterior")
	}
	if _, loc := manda(sessaoAdmin, "bom dia"); !strings.Contains(loc, "não mostra recados") {
		t.Error(loc)
	}
	_ = st.SetMachineCapabilities(ctx, maqDiag, []string{protocol.CapabilityMessage})
	if !strings.Contains(aba(sessaoAdmin), `id="recado"`) || strings.Contains(aba(sessaoTeste), `id="recado"`) {
		t.Error("o quadro é do admin")
	}
	if c, _ := manda(sessaoTeste, "bom dia"); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	if _, loc := manda(sessaoAdmin, "oi"); !strings.Contains(loc, "use de 3 a 500") {
		t.Error(loc)
	}
	if _, loc := manda(sessaoAdmin, " Arrumei a <impressora>\r\nTente de novo "); !strings.Contains(loc, "criado=1") {
		t.Fatal(loc)
	}
	l, _ := st.Jobs(ctx, maqDiag, 1)
	j, _, _ := st.JobForMachine(ctx, maqDiag, l[0].ID)
	if j.Type != jobs.TypeMessage || !strings.Contains(j.Payload, `tente de novo`) && !strings.Contains(j.Payload, `Tente de novo","by":"thyago"`) || j.NotAfter.Sub(j.CreatedAt) > 16*time.Minute {
		t.Errorf("%+v", j)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "maquina.recado"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "Arrumei a <impressora>") {
		t.Errorf("trilha: %+v", ev)
	}
}

func TestRecadoNoRobo(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	checkinCom(t, r.h, cred, posturaWin(nil)) // ligada agora
	_ = r.st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityMessage})
	b := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Recado na tela")
	if !strings.HasPrefix(b, "a:") {
		t.Fatalf("botão: %q", b)
	}
	r.toca(t, b)
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	r.diz(t, "Pode reiniciar?")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Recado mandado por thyago: job 1") {
		t.Errorf("%s", s)
	}
	j, _, _ := r.st.JobForMachine(ctx, maqWin, 1)
	if !strings.Contains(j.Payload, `{"text":"Pode reiniciar?","by":"thyago"}`) {
		t.Errorf("%s", j.Payload)
	}
}

// ultimoContato: a máquina de teste falou com o servidor pela última vez em at.
func ultimoContato(t *testing.T, st *store.Memory, at time.Time) {
	t.Helper()
	st.SetClock(func() time.Time { return at })
	ehWindows(t, st, maqWin)
	st.SetClock(time.Now)
}

// "Avise quando ligar": o botão só com a máquina sem contato; avisa uma vez, com o botão; desistir.
func TestAviseQuandoLigar(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	velho := time.Now().Add(-3 * time.Hour)
	ultimoContato(t, r.st, velho)
	b := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Avise quando ligar")
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Aviso aqui quando") {
		t.Fatalf("%s", s)
	}
	nao := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Não avisar mais")
	if s := tgTexto(r.toca(t, nao)); !strings.Contains(s, "Não aviso mais") {
		t.Errorf("%s", s)
	}
	if l, _ := r.st.ReturnWatches(ctx); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	r.toca(t, tgBotao(r.diz(t, "/maquina 92fc3b93"), "Avise quando ligar"))
	r.diz(t, "/ajuda")
	if strings.Contains(tgTexto(r.todas()), "ligou: fez contato") {
		t.Error("ainda desligada")
	}
	time.Sleep(5 * time.Millisecond)
	checkinCom(t, r.h, cred, posturaWin(nil))
	if tgBotao(r.diz(t, "/maquina 92fc3b93"), "Avise quando ligar") != "" {
		t.Error("ligada, sem o botão")
	}
	r.diz(t, "/ajuda")
	all := r.todas()
	if n := strings.Count(tgTexto(all), "ligou: fez contato"); n != 1 || tgBotao(all, "🖥 Abrir") == "" {
		t.Errorf("%d avisos", n)
	}
	// Passou do prazo sem ligar: avisa que parou de esperar.
	ultimoContato(t, r.st, velho)
	_, _ = r.st.WatchReturn(ctx, store.TelegramReturnWatch{MachineID: maqWin, TelegramID: 81, CreatedAt: velho.Add(time.Minute), ExpiresAt: time.Now().Add(-time.Minute)})
	r.diz(t, "/ajuda")
	if s := tgTexto(r.todas()); !strings.Contains(s, "não ligou em 7 dias") {
		t.Error("prazo")
	}
}

func TestResumoNoRobo(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	checkinCom(t, r.h, cred, posturaWin(func(p *protocol.Posture) { p.UAC = bp(false) }))
	if _, err := r.st.CreateHelpTicket(ctx, helpdesk.Ticket{Account: "ana", Category: "lento", Text: "lento", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	s := tgTexto(r.diz(t, "/resumo"))
	for _, quer := range []string{"computadores · 🟢", "1 em dia", "1 faltando atualizações", "🙋 1 pedido(s) de ajuda sem ninguém", "🛡 1 com problema grave", "esperando aprovação", "Abrir o painel"} {
		if !strings.Contains(s, quer) {
			t.Errorf("sem %q:\n%s", quer, s)
		}
	}
	if strings.Contains(s, "alerta(s) de desempenho") {
		t.Error("o que está zerado não aparece")
	}
	achou := false
	for _, c := range r.todas() {
		achou = achou || strings.HasSuffix(c.Metodo, "setMyCommands")
	}
	if !achou {
		t.Error("o menu de comandos")
	}
}
