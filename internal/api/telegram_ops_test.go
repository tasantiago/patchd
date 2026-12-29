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
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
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
	relogioAnda()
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
	for _, quer := range []string{"computadores\n🟢", "com contato há até 2 h", "📦 Atualizações\n✅ 1 em dia\n⚠️ 1 com pendências", "💬 Atendimento\n• 1 aguardando atendimento", "🛡 1 com risco grave", "aguardando aprovação", "Abrir o painel"} {
		if !strings.Contains(s, quer) {
			t.Errorf("sem %q:\n%s", quer, s)
		}
	}
	if strings.Contains(s, "de desempenho") {
		t.Error("o que está zerado não aparece")
	}
	// Ligado, com o agente parado: outro computador o viu na rede. O resumo conta, e o /maquina diz o que fazer.
	r.st.SetClock(func() time.Time { return time.Now().Add(-72 * time.Hour) })
	for id, st := range map[string]*protocol.MachineState{"60ef97e4-0001": {Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: "aa:00:00:00:00:01", Up: true}}}} {
		if _, err := r.st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "parou", OS: protocol.OSInfo{Family: "windows", Hostname: "PC-PAROU"}}); err != nil {
			t.Fatal(err)
		}
		if err := r.st.SaveHostState(ctx, id, st, "192.0.2.77"); err != nil {
			t.Fatal(err)
		}
	}
	r.st.SetClock(time.Now)
	viu := []protocol.Neighbor{{IP: "192.0.2.77", MAC: "aa:00:00:00:00:01", Source: protocol.NeighborARP, SeenAt: time.Now().Add(-time.Hour)},
		{IP: "192.0.2.78", MAC: "aa:00:00:00:00:02", Name: "sem-agente-01", Ports: []int{135, 445, 3389}, Source: protocol.NeighborARP, SeenAt: time.Now().Add(-time.Hour)}}
	if err := r.st.SaveHostState(ctx, maqWin, &protocol.MachineState{Neighbors: viu, Central: &protocol.CentralGone{Since: time.Now().Add(-2 * time.Hour)}}, "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SaveRecoveries(ctx, maqWin, []protocol.RecoveryIncident{{Since: time.Now().Add(-time.Hour), Problem: protocol.RecoveryNoProgram, Tries: 2, Failure: "acesso negado"}}, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	summary := r.diz(t, "/resumo")
	if f := faltando(tgHTML(summary), `?ver=recuperacao#recuperacao`, `href="https://patchd.exemplo.local:8443/painel/inventario/sem-agente?ver=parados&amp;sinal=rede#filtros">Visto na rede</a> · <b>1</b>`, `?ver=faltam#faltam`, `?ver=sem-central#sem-central`); len(f) != 0 {
		t.Errorf("atalhos ausentes %q em %s", f, tgHTML(summary))
	}
	if s := tgTexto(summary); !strings.Contains(s, "🔌 Agente sem contato · 1") || !strings.Contains(s, "🧩 1 sem o agente") || !strings.Contains(s, "🛡 1 sem a Central de software") || strings.Contains(s, "agente parado") {
		t.Errorf("o agente parado:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/maquina 60ef97e4")); !strings.Contains(s, "🔌 Agente sem contato há pelo menos 24 h. ") || !strings.Contains(s, "o viu na rede há 1 h. Confira o serviço e a conexão") {
		t.Errorf("a máquina parada:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/maquina 92fc3b93")); !strings.Contains(s, "🩺 O agente parou há 1 h: o programa sumiu do computador (acesso negado).") || !strings.Contains(s, "🛡 O arquivo da Central sumiu há 2 h. Em geral foi o antivírus") {
		t.Errorf("a Central que sumiu:\n%s", s)
	}
	achou := false
	for _, c := range r.todas() {
		achou = achou || strings.HasSuffix(c.Metodo, "setMyCommands")
	}
	if !achou {
		t.Error("o menu de comandos")
	}
}

// Ligar pela rede pelo robô: só com a máquina sem responder; pede confirmação e código; manda o job a
// quem está ligado na mesma rede e deixa o aviso de quando ela responder; o N1 também pode.
func TestLigarPeloRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	r := novoRobo(t, api.WithSettings(parametrosFixos{api.TelegramSupportKey: "1"}))
	cred, vizinha := credencialDe(t, r.st, maqWin), credencialDe(t, r.st, "vizinha-0001")
	ehWindows(t, r.st, maqWin)
	manda := func(cred, mac, ip string) {
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC(), Capabilities: []string{protocol.CapabilityJobs},
			State: &protocol.MachineState{CollectedAt: time.Now().UTC(), WakeRelay: true, Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: mac, IPv4: []string{ip}, Up: true}}}})
		if x := envia(r.h, "POST", "/api/v1/agent/checkin", cred, corpo); x.Code != http.StatusOK {
			t.Fatal(x.Code, x.Body)
		}
	}
	manda(cred, "00:11:22:33:44:55", "192.0.2.20/24")
	if tgBotao(r.diz(t, "/maquina 92fc3b93"), "Ligar pela rede") != "" {
		t.Error("ligada, sem o botão")
	}
	ultimoContato(t, r.st, time.Now().Add(-3*time.Hour))
	if err := r.st.SetTelegramRole(ctx, panel.SourceAD, "thyago", panel.RoleSupport); err != nil {
		t.Fatal(err)
	}
	b := tgBotao(r.diz(t, "/maquina 92fc3b93"), "Ligar pela rede")
	if !strings.HasPrefix(b, "a:") {
		t.Fatalf("%q", b)
	}
	if s := tgTexto(r.confirma(t, b)); !strings.Contains(s, "Nada foi pedido") || !strings.Contains(s, "mesma sub-rede") {
		t.Errorf("sem ninguém ligado na rede:\n%s", s)
	}
	manda(vizinha, "00:aa:00:00:00:01", "192.0.2.30/24")
	if s := tgTexto(r.confirma(t, tgBotao(r.diz(t, "/maquina 92fc3b93"), "Ligar pela rede"))); !strings.Contains(s, "Pedido por thyago: 1 computador da mesma rede manda o sinal") {
		t.Fatalf("%s", s)
	}
	if l, _ := r.st.Jobs(ctx, "vizinha-0001", 5); len(l) != 1 || l[0].Type != jobs.TypeWakeOnLAN {
		t.Errorf("%+v", l)
	}
	if l, _ := r.st.ReturnWatches(ctx); len(l) != 1 || l[0].MachineID != maqWin {
		t.Errorf("%+v", l)
	}
	if ev, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "maquina.ligar"}); len(ev) != 1 || ev[0].Remote != "telegram" {
		t.Errorf("%+v", ev)
	}
}
