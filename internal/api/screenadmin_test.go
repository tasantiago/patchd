package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

var reSenhaNaTela = regexp.MustCompile(`<code class="tela-senha-valor">([^<]+)</code>`)

// senhaNaTela: um Windows com a Tela remota e a senha do administrador local, e o agente dele.
type senhaNaTela struct {
	t      *testing.T
	h      http.Handler
	st     *store.Memory
	maq    protocol.EnrollResponse
	opts   []api.Option
	guarda []byte
	caixa  string
	caps   []string
}

func novaSenhaNaTela(t *testing.T) *senhaNaTela {
	t.Helper()
	_, chave, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	s := &senhaNaTela{t: t, guarda: guarda, caixa: machinebox.EncodePublic(pub), opts: []api.Option{api.WithJobKey(chave), api.WithBIOSEscrow(guarda)},
		caps: []string{protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityLocalAdmin}}
	var maqs []protocol.EnrollResponse
	s.h, s.st, maqs = ambienteTela(t, 1, s.opts...)
	s.maq = maqs[0]
	ehWindows(t, s.st, s.maq.MachineID)
	s.contata()
	return s
}

func (s *senhaNaTela) contata() {
	s.t.Helper()
	e := estadoFora("ana.souza")
	e.BoxKey = s.caixa
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: s.caps, State: e})
	if r := envia(s.h, "POST", "/api/v1/agent/checkin", s.maq.Credential, b); r.Code != http.StatusOK {
		s.t.Fatalf("contato: %d %s", r.Code, r.Body)
	}
}

// abre pede a sessão no modo, e a máquina a aceita.
func (s *senhaNaTela) abre(modo string) string {
	s.t.Helper()
	l := local(pagina(s.h, "POST", "/painel/maquinas/"+s.maq.MachineID+"/tela", sessaoAdmin,
		url.Values{"motivo": {"chamado 1234, instalar o leitor de cartão"}, "modo": {modo}, "minutos": {"30"}, "largura": {"1280"}}))
	if !strings.HasPrefix(l, "/painel/tela/") {
		s.t.Fatalf("abrir: %s", l)
	}
	return l
}

func (s *senhaNaTela) aceita(sessao string) protocol.ScreenReply {
	s.t.Helper()
	c, r := enviaTela(s.t, s.h, s.maq.Credential, strings.TrimPrefix(sessao, "/painel/tela/"), protocol.ScreenStateActive, nil)
	if c != http.StatusOK {
		s.t.Fatalf("aceitar: %d", c)
	}
	return r
}

// troca: a máquina confirma a troca pendente. Devolve a senha nova.
func (s *senhaNaTela) troca() string {
	s.t.Helper()
	g := s.guardadas()[0]
	if g.State != store.BIOSPending {
		s.t.Fatalf("não há troca pendente: %+v", g)
	}
	pw, err := adminpw.Open(s.guarda, s.maq.MachineID, g.Escrow)
	if err != nil {
		s.t.Fatal(err)
	}
	s.contata() // pega o job
	mandaResultado(s.t, s.h, s.maq.Credential, g.JobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "senha de Administrador trocada", FinishedAt: time.Now()})
	return pw
}

func (s *senhaNaTela) guardadas() []store.LocalAdminPassword {
	l, err := s.st.LocalAdminPasswords(context.Background(), s.maq.MachineID)
	if err != nil {
		s.t.Fatal(err)
	}
	return l
}

func (s *senhaNaTela) reveladas() []store.AuditEvent {
	ev, err := s.st.AuditEvents(context.Background(), store.AuditFilter{Action: "admin_local.revelar"})
	if err != nil {
		s.t.Fatal(err)
	}
	return ev
}

func (s *senhaNaTela) quadro(sessao string) string {
	return pagina(s.h, "GET", sessao+"/senha", sessaoAdmin, nil).Body.String()
}

// O pedido de 30/12/2026: na Tela remota, a senha aparece coberta; exibir registra quem pediu, e 5 minutos depois ela é trocada sozinha.
func TestSenhaDoAdministradorNaTelaRemota(t *testing.T) {
	s := novaSenhaNaTela(t)
	ctx := t.Context()
	sessao := s.abre("controlar")
	if b := s.quadro(sessao); !strings.Contains(b, "enquanto a sessão está aberta") || strings.Contains(b, "<form") {
		t.Errorf("antes de a pessoa aceitar: %s", b)
	}
	for _, acao := range []string{"exibir", "digitar", "trocar"} {
		pagina(s.h, "POST", sessao+"/senha/"+acao, sessaoAdmin, nil)
	}
	if len(s.guardadas()) != 0 || len(s.reveladas()) != 0 {
		t.Fatal("agiu antes de a pessoa aceitar")
	}
	s.aceita(sessao)
	r := pagina(s.h, "GET", sessao, sessaoAdmin, nil)
	if !strings.Contains(r.Body.String(), `<iframe class="tela-senha" src="`+sessao+`/senha"`) || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-src 'self'") {
		t.Error("a página da sessão não traz o quadro da senha")
	}
	// Sem senha guardada, o quadro oferece criar.
	if b := s.quadro(sessao); !strings.Contains(b, "Criar uma senha") || strings.Contains(b, "/exibir") {
		t.Errorf("sem senha: %s", b)
	}
	if l := local(pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)); l != sessao+"/senha" {
		t.Fatal(l)
	}
	if b := s.quadro(sessao); !strings.Contains(b, "Trocando a senha") || !strings.Contains(b, `http-equiv="refresh" content="3;`) || strings.Contains(b, "<form") {
		t.Errorf("trocando: %s", b)
	}
	pw := s.troca()

	// Coberta: a senha não está na página, nem escondida.
	r = pagina(s.h, "GET", sessao+"/senha", sessaoAdmin, nil)
	if b := r.Body.String(); strings.Contains(b, pw) || !strings.Contains(b, "tela-senha-coberta") || !strings.Contains(b, "5 minutos depois") || strings.Contains(b, "<script") {
		t.Errorf("coberta: %s", b)
	}
	if h := r.Header(); h.Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'self'") || h.Get("Cache-Control") != "no-store" {
		t.Errorf("cabeçalhos do quadro: %v", h)
	}
	if len(s.reveladas()) != 0 {
		t.Error("abrir o quadro contou como revelar")
	}
	if c := pagina(s.h, "GET", sessao+"/senha/exibir", sessaoAdmin, nil).Code; c == http.StatusOK {
		t.Error("um link exibe a senha")
	}

	// Só quem abriu a sessão, e só o administrador.
	const outro = panel.SessionPrefix + "sessao-outro-admin-senha"
	agora := time.Now().UTC()
	_ = s.st.CreatePanelSession(ctx, identity.Hash(outro), panel.Session{Username: `EXEMPLO\bia`, Role: panel.RoleAdmin, Source: panel.SourceAD,
		CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	for quem, codigo := range map[string]int{outro: http.StatusNotFound, sessaoTeste: http.StatusForbidden} {
		for _, acao := range []string{"exibir", "digitar", "trocar"} {
			if r := pagina(s.h, "POST", sessao+"/senha/"+acao, quem, nil); r.Code != codigo || strings.Contains(r.Body.String(), pw) {
				t.Errorf("%s por outra pessoa: %d", acao, r.Code)
			}
		}
	}
	if len(s.reveladas()) != 0 || len(s.guardadas()) != 1 {
		t.Fatal("outra pessoa conseguiu agir")
	}

	// Exibir: aparece, fica na auditoria com quem, onde e por quê, e a hora da troca fica marcada.
	r = pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil)
	if m := reSenhaNaTela.FindStringSubmatch(r.Body.String()); r.Code != http.StatusOK || m == nil || m[1] != pw || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("exibir: %d %v", r.Code, m)
	}
	if !strings.Contains(r.Body.String(), `content="120;url=`+sessao+`/senha"`) {
		t.Error("a senha não volta a ficar coberta sozinha")
	}
	ev := s.reveladas()
	if len(ev) != 1 || ev[0].Username != "thyago" || ev[0].Target != s.maq.MachineID || !strings.Contains(ev[0].Detail, "chamado 1234") ||
		!strings.Contains(ev[0].Detail, "exibida na Tela remota") || strings.Contains(ev[0].Detail, pw) {
		t.Fatalf("auditoria: %+v", ev)
	}
	g := s.guardadas()[0]
	if g.RotateAt == nil || g.RotateAt.Sub(*g.LastRevealedAt) != 5*time.Minute {
		t.Fatalf("a troca não ficou marcada para 5 minutos: %+v", g)
	}
	if b := s.quadro(sessao); strings.Contains(b, pw) || !strings.Contains(b, "será trocada às") || !strings.Contains(b, "Trocar já") {
		t.Errorf("coberta de novo: %s", b)
	}

	// Mesmo com o servidor reiniciado (a passada só tem o banco), e sem prazo de troca no parque.
	passa := func(d time.Duration, quer int) {
		t.Helper()
		if n, err := api.PassaReveladas(ctx, s.st, g.LastRevealedAt.Add(d), s.opts...); err != nil || n != quer {
			t.Fatalf("passada em %v: %d %v, quero %d", d, n, err, quer)
		}
	}
	passa(5*time.Minute-time.Second, 0)
	passa(5*time.Minute, 1)
	passa(6*time.Minute, 0) // já está trocando
	if nova := s.troca(); nova == pw {
		t.Error("a senha não mudou")
	}
	if g := s.guardadas()[0]; g.State != store.BIOSActive || g.RotateAt != nil || g.CreatedBy != "automático" {
		t.Errorf("a nova: %+v", g)
	}
	passa(time.Hour, 0)
}

// Digitar na máquina: a senha vai para a fila da tela sem aparecer para o técnico, e conta como revelada.
func TestDigitarASenhaDoAdministradorNaTela(t *testing.T) {
	s := novaSenhaNaTela(t)
	ver := s.abre("ver")
	s.aceita(ver)
	pagina(s.h, "POST", ver+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()
	if b := s.quadro(ver); strings.Contains(b, "/digitar") || !strings.Contains(b, "/exibir") {
		t.Errorf("só ver: %s", b)
	}
	if r := pagina(s.h, "POST", ver+"/senha/digitar", sessaoAdmin, nil); r.Code != http.StatusForbidden || len(s.reveladas()) != 0 {
		t.Errorf("digitou numa sessão só para ver: %d", r.Code)
	}
	pagina(s.h, "POST", ver+"/encerrar", sessaoAdmin, nil)
	if b := pagina(s.h, "POST", ver+"/senha/exibir", sessaoAdmin, nil).Body.String(); strings.Contains(b, pw) || len(s.reveladas()) != 0 {
		t.Error("exibiu depois de a sessão acabar")
	}

	sessao := s.abre("controlar")
	s.aceita(sessao)
	r := pagina(s.h, "POST", sessao+"/senha/digitar", sessaoAdmin, nil)
	if local(r) != sessao+"/senha?digitada=1" || strings.Contains(r.Body.String(), pw) {
		t.Fatalf("digitar: %d %s", r.Code, local(r))
	}
	if rep := s.aceita(sessao); len(rep.Inputs) != 1 || rep.Inputs[0].Kind != protocol.ScreenText || rep.Inputs[0].Text != pw {
		t.Errorf("a máquina não recebeu a senha: %+v", rep)
	}
	if ev := s.reveladas(); len(ev) != 1 || !strings.Contains(ev[0].Detail, "digitada na Tela remota") || strings.Contains(ev[0].Detail, pw) {
		t.Errorf("auditoria: %+v", ev)
	}
	if g := s.guardadas()[0]; g.RotateAt == nil || g.RotateAt.Sub(*g.LastRevealedAt) != 5*time.Minute {
		t.Errorf("a troca não ficou marcada: %+v", g)
	}
	if b := pagina(s.h, "GET", sessao+"/senha?digitada=1", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Digitada onde está o cursor") || strings.Contains(b, pw) {
		t.Error("o quadro não confirma, ou mostra a senha")
	}
	// Vista de novo pela página do computador: a hora marcada não se afasta para 8 horas.
	pagina(s.h, "POST", "/painel/maquinas/"+s.maq.MachineID+"/admin-local/1/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if g := s.guardadas()[0]; g.Reveals != 2 || time.Until(*g.RotateAt) > 5*time.Minute {
		t.Errorf("a troca foi adiada: %+v", g)
	}
}

// semTrilha: o banco cuja auditoria, ou cuja marca da troca, não grava.
type semTrilha struct {
	*store.Memory
	trilha, marca bool
}

func (f *semTrilha) RecordAudit(ctx context.Context, e store.AuditEvent) error {
	if f.trilha && e.Action == "admin_local.revelar" {
		return errors.New("o banco caiu")
	}
	return f.Memory.RecordAudit(ctx, e)
}

func (f *semTrilha) MarkLocalAdminRevealed(ctx context.Context, id int64, by string, at, rotate time.Time) error {
	if f.marca {
		return errors.New("o banco caiu")
	}
	return f.Memory.MarkLocalAdminRevealed(ctx, id, by, at, rotate)
}

// Sem o registro de quem pediu, ou sem a hora da troca gravada, a senha não sai.
func TestSenhaNaTelaNaoApareceSemRegistro(t *testing.T) {
	falho := &semTrilha{}
	s := novaSenhaNaTela(t)
	falho.Memory = s.st
	s.h = api.New(falho, slog.New(slog.DiscardHandler), append([]api.Option{api.WithSettings(parametrosFixos{api.ScreenKey: "1"})}, s.opts...)...)
	sessao := s.abre("controlar")
	s.aceita(sessao)
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()
	for nome, f := range map[string]func(bool){"auditoria": func(b bool) { falho.trilha = b }, "marca": func(b bool) { falho.marca = b }} {
		f(true)
		for _, acao := range []string{"exibir", "digitar"} {
			r := pagina(s.h, "POST", sessao+"/senha/"+acao, sessaoAdmin, nil)
			if strings.Contains(r.Body.String(), pw) {
				t.Errorf("sem %s, %s mostrou a senha", nome, acao)
			}
			if nome == "auditoria" {
				if b := pagina(s.h, "GET", local(r), sessaoAdmin, nil).Body.String(); !strings.Contains(b, "auditoria não gravou") {
					t.Errorf("%s: o técnico não soube por quê: %s", acao, local(r))
				}
			}
		}
		if rep := s.aceita(sessao); len(rep.Inputs) != 0 {
			t.Errorf("sem %s, a senha foi para a máquina", nome)
		}
		f(false)
	}
	if r := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil); !strings.Contains(r.Body.String(), pw) {
		t.Error("com o banco de volta, não exibe")
	}
}

// Onde o patchd não cuida da senha, o quadro diz por quê, e nenhum botão promete a troca que não viria.
func TestSenhaNaTelaOndeNaoDa(t *testing.T) {
	s := novaSenhaNaTela(t)
	sessao := s.abre("controlar")
	s.aceita(sessao)
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()

	// A conta de fábrica desligada: a senha não entra, e o quadro avisa.
	p := posturaWin(func(p *protocol.Posture) {
		p.Admins = []protocol.PostureAdmin{{Name: "adm-exemplo", Builtin: true, Disabled: true}}
	})
	if err := s.st.SavePosture(t.Context(), store.MachinePosture{MachineID: s.maq.MachineID, Data: *p}, nil); err != nil {
		t.Fatal(err)
	}
	if b := s.quadro(sessao); !strings.Contains(b, `.\adm-exemplo`) || !strings.Contains(b, "está desligada no computador") {
		t.Errorf("conta desligada: %s", b)
	}
	// O computador passou a usar o LAPS: a senha guardada não seria trocada depois de vista.
	s.caps = s.caps[:2]
	s.contata()
	if b := s.quadro(sessao); !strings.Contains(b, "LAPS da Microsoft") || strings.Contains(b, "<form") {
		t.Errorf("com o LAPS: %s", b)
	}
	if b := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil).Body.String(); strings.Contains(b, pw) || len(s.reveladas()) != 0 {
		t.Error("exibiu a de um computador que não troca")
	}

	// Sem a chave de guarda, a página da sessão é a de sempre.
	_, chave, _ := jobs.GenerateKey()
	h, _, maqs := ambienteTela(t, 1, api.WithJobKey(chave))
	l := pedeTela(h, sessaoAdmin, maqs[0].MachineID)
	enviaTela(t, h, maqs[0].Credential, strings.TrimPrefix(l, "/painel/tela/"), protocol.ScreenStateActive, nil)
	if b := pagina(h, "GET", l, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "/video") || strings.Contains(b, "tela-senha") {
		t.Error("sem a chave de guarda, o quadro da senha aparece")
	}
}

// ligar: os pedidos de ligar a conta, do mais novo para o mais antigo.
func (s *senhaNaTela) ligar() (out []store.JobRow) {
	l, err := s.st.Jobs(context.Background(), s.maq.MachineID, 50)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, j := range l {
		if j.Type == jobs.TypeLocalAdminOn {
			j, _, _ = s.st.JobForMachine(context.Background(), s.maq.MachineID, j.ID)
			out = append(out, j)
		}
	}
	return out
}

func (s *senhaNaTela) conta(sessao string) string {
	return pagina(s.h, "GET", sessao+"/senha/conta", sessaoAdmin, nil).Body.String()
}

func (s *senhaNaTela) responde(job int64, status, detalhe string) {
	s.t.Helper()
	s.contata()
	mandaResultado(s.t, s.h, s.maq.Credential, job, protocol.JobResult{Status: status, Detail: detalhe, FinishedAt: time.Now()})
}

// O pedido de 30/12/2026: a conta de fábrica, desligada no Windows, é ligada quando a senha é vista na Tela remota, e só então.
func TestContaLigadaDuranteOAtendimento(t *testing.T) {
	s := novaSenhaNaTela(t)
	s.caps = append(s.caps, protocol.CapabilityLocalAdminOn)
	s.contata()
	sessao := s.abre("controlar")
	s.aceita(sessao)
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()
	p := posturaWin(func(p *protocol.Posture) {
		p.Admins = []protocol.PostureAdmin{{Name: "Administrador", Builtin: true, Disabled: true}}
	})
	if err := s.st.SavePosture(t.Context(), store.MachinePosture{MachineID: s.maq.MachineID, Data: *p}, nil); err != nil {
		t.Fatal(err)
	}
	// Abrir o quadro, criar a senha ou revelá-la na página do computador não liga nada.
	if b := s.quadro(sessao); !strings.Contains(b, "ao exibir ou digitar, o patchd a liga") || strings.Contains(b, "<iframe") {
		t.Errorf("coberta: %s", b)
	}
	if len(s.ligar()) != 0 || strings.Contains(s.conta(sessao), "igad") {
		t.Fatal("ligou sem ninguém pedir a senha")
	}

	r := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil)
	if b := r.Body.String(); !strings.Contains(b, pw) || !strings.Contains(b, `src="`+sessao+`/senha/conta"`) || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-src 'self'") {
		t.Fatalf("exibir: %s", b)
	}
	l := s.ligar()
	if len(l) != 1 || l[0].CreatedBy != "thyago" {
		t.Fatalf("pedidos de ligar: %+v", l)
	}
	var j jobs.Job
	_ = json.Unmarshal([]byte(l[0].Payload), &j)
	if p, err := jobs.ParseLocalAdminOnParams(j.Params); err != nil || p.Guard != s.guardadas()[0].ID || p.Seconds > 300 || p.Seconds < 290 {
		t.Errorf("parâmetros: %+v %v", p, err)
	}
	ev, _ := s.st.AuditEvents(t.Context(), store.AuditFilter{Action: "admin_local.ligar"})
	if len(ev) != 1 || ev[0].Username != "thyago" || ev[0].Target != s.maq.MachineID || !strings.Contains(ev[0].Detail, "chamado 1234") || strings.Contains(ev[0].Detail, pw) {
		t.Errorf("auditoria: %+v", ev)
	}
	if b := s.conta(sessao); !strings.Contains(b, "Ligando a conta") || !strings.Contains(b, `http-equiv="refresh" content="3"`) {
		t.Errorf("ligando: %s", b)
	}
	// Pedir de novo enquanto ela liga, ou já ligada, não manda outro.
	pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil)
	s.responde(l[0].ID, protocol.JobResultOK, "conta Administrador ligada, até a troca da senha ou por 299 segundos")
	pagina(s.h, "POST", sessao+"/senha/digitar", sessaoAdmin, nil)
	if n := len(s.ligar()); n != 1 {
		t.Errorf("%d pedidos", n)
	}
	if b := s.conta(sessao); !strings.Contains(b, "Conta ligada") || strings.Contains(b, "refresh") || strings.Contains(b, pw) {
		t.Errorf("ligada: %s", b)
	}
	// Só quem abriu a sessão vê o andamento.
	if c := pagina(s.h, "GET", sessao+"/senha/conta", sessaoTeste, nil).Code; c != http.StatusForbidden {
		t.Errorf("outro perfil: %d", c)
	}

	// Trocada, a senha nova ainda não ligou nada: é preciso exibi-la.
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	s.troca()
	if b := s.conta(sessao); strings.Contains(b, "igad") || strings.Contains(s.quadro(sessao), "/senha/conta") {
		t.Errorf("depois da troca: %s", b)
	}
	// A que não ligou diz por quê, e exibir de novo tenta outra vez. O pedido que ainda não saiu cai com a troca.
	pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil)
	s.responde(s.ligar()[0].ID, protocol.JobResultFailed, "pode haver uma política que a desliga")
	if b := s.conta(sessao); !strings.Contains(b, "A conta não ligou: pode haver uma política que a desliga.") {
		t.Errorf("falhou: %s", b)
	}
	pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil)
	if l := s.ligar(); len(l) != 3 || l[0].State != jobs.StatePending {
		t.Fatalf("de novo: %d", len(l))
	}
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	if l := s.ligar(); l[0].State != jobs.StateCanceled {
		t.Errorf("a troca deixou o pedido de ligar: %s", l[0].State)
	}
}

func TestContaNaoLigaForaDoAtendimento(t *testing.T) {
	s := novaSenhaNaTela(t)
	sessao := s.abre("controlar")
	s.aceita(sessao)
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()
	// O agente de antes não sabe: a senha aparece do mesmo jeito.
	if b := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil).Body.String(); !strings.Contains(b, pw) || len(s.ligar()) != 0 {
		t.Error("mandou ligar a um agente que não sabe, ou não exibiu")
	}
	// A senha vista na página do computador vale 8 horas: não liga a conta.
	s.caps = append(s.caps, protocol.CapabilityLocalAdminOn)
	s.contata()
	pagina(s.h, "POST", "/painel/maquinas/"+s.maq.MachineID+"/admin-local/1/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if len(s.ligar()) != 0 {
		t.Error("revelar na página do computador ligou a conta")
	}
	// A primeira troca não confirmada: a senha que vale pode ser uma que ninguém guardou.
	s = novaSenhaNaTela(t)
	s.caps = append(s.caps, protocol.CapabilityLocalAdminOn)
	sessao = s.abre("controlar")
	s.aceita(sessao)
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	s.contata() // recebeu o job, e não respondeu
	g := s.guardadas()[0]
	if ok, err := s.st.SettleLocalAdmin(t.Context(), g.ID, g.JobID, store.BIOSUncertain, "não respondeu", time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "não foi confirmada") || !strings.Contains(b, "tela-senha-valor") || len(s.ligar()) != 0 {
		t.Errorf("não confirmada: %d pedidos de ligar", len(s.ligar()))
	}
}

// Sem o registro na auditoria a conta não é ligada, e o técnico fica sabendo. A senha já registrada aparece.
func TestContaNaoLigaSemRegistro(t *testing.T) {
	falho := &semLigar{}
	s := novaSenhaNaTela(t)
	falho.Memory = s.st
	s.h = api.New(falho, slog.New(slog.DiscardHandler), append([]api.Option{api.WithSettings(parametrosFixos{api.ScreenKey: "1"})}, s.opts...)...)
	s.caps = append(s.caps, protocol.CapabilityLocalAdminOn)
	s.contata()
	sessao := s.abre("controlar")
	s.aceita(sessao)
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()
	for nome, f := range map[string]*bool{"auditoria": &falho.trilha, "anotação do pedido": &falho.anota} {
		*f = true
		b := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil).Body.String()
		if !strings.Contains(b, pw) || !strings.Contains(b, "o pedido de ligar a conta não saiu") {
			t.Errorf("sem %s: %s", nome, b)
		}
		for _, j := range s.ligar() {
			if j.State != jobs.StateCanceled {
				t.Errorf("sem %s, o pedido saiu", nome)
			}
		}
		*f = false
	}
}

type semLigar struct {
	*store.Memory
	trilha, anota bool
}

func (f *semLigar) RecordAudit(ctx context.Context, e store.AuditEvent) error {
	if f.trilha && e.Action == "admin_local.ligar" {
		return errors.New("o banco caiu")
	}
	return f.Memory.RecordAudit(ctx, e)
}

func (f *semLigar) AttachLocalAdminOn(ctx context.Context, id, jobID int64) error {
	if f.anota {
		return errors.New("o banco caiu")
	}
	return f.Memory.AttachLocalAdminOn(ctx, id, jobID)
}

// No Linux, o quadro usa a conta de suporte que a TI escolheu: exibe, registra e troca em 5 minutos. Ela já fica ligada, e nada é mandado ligar.
func TestSenhaDaContaDeSuporteNaTelaDoLinux(t *testing.T) {
	s := novaSenhaNaTela(t)
	s.caps = []string{protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityLocalAdminLinux}
	params := parametrosFixos{api.ScreenKey: "1"}
	s.opts = append(s.opts, api.WithSettings(params))
	s.h = api.New(s.st, slog.New(slog.DiscardHandler), s.opts...)
	s.contata()
	sessao := s.abre("controlar")
	s.aceita(sessao)
	if b := s.quadro(sessao); !strings.Contains(b, "indisponível") || strings.Contains(b, "<form") {
		t.Errorf("sem a conta escolhida: %s", b)
	}
	params[api.LocalAdminLinuxKey] = "suporte"
	pagina(s.h, "POST", sessao+"/senha/trocar", sessaoAdmin, nil)
	pw := s.troca()
	if b := s.quadro(sessao); strings.Contains(b, pw) || !strings.Contains(b, "<code>suporte</code>") || strings.Contains(b, "desligada") {
		t.Errorf("coberta: %s", b)
	}
	if b := pagina(s.h, "POST", sessao+"/senha/exibir", sessaoAdmin, nil).Body.String(); !strings.Contains(b, pw) || strings.Contains(b, "/senha/conta") {
		t.Errorf("exibir: %s", b)
	}
	pagina(s.h, "POST", sessao+"/senha/digitar", sessaoAdmin, nil)
	if rep := s.aceita(sessao); len(rep.Inputs) != 1 || rep.Inputs[0].Text != pw {
		t.Errorf("digitar: %+v", rep.Inputs)
	}
	if len(s.reveladas()) != 2 || len(s.ligar()) != 0 {
		t.Errorf("%d revelações, %d pedidos de ligar", len(s.reveladas()), len(s.ligar()))
	}
	g := s.guardadas()[0]
	if n, err := api.PassaReveladas(t.Context(), s.st, g.LastRevealedAt.Add(5*time.Minute), s.opts...); n != 1 || err != nil {
		t.Fatalf("a troca: %d %v", n, err)
	}
	if nova := s.troca(); nova == pw || s.guardadas()[0].Account != "suporte" {
		t.Error("a senha não mudou, ou mudou em outra conta")
	}
}
