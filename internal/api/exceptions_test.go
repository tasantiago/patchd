package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

const painelTV = `EXEMPLO\painel`

// parqueExcecoes: a Tela remota ligada, uma TV com a conta do login automático na tela, uma VM e um servidor físico.
type parqueExcecoes struct {
	t           *testing.T
	h           http.Handler
	st          *store.Memory
	pub         []byte
	agora       *time.Time
	tv, cred    string
	vm, fisico  string
	capacidades []string
}

func novoParqueExcecoes(t *testing.T) *parqueExcecoes {
	t.Helper()
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: func(v string) (string, error) { return v, nil }}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := params.Apply(context.Background(), map[string]string{api.ScreenKey: "1"}, "admin"); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := jobs.GenerateKey()
	agora, src := time.Now().UTC().Truncate(time.Second), &complianceFalso{}
	p := &parqueExcecoes{t: t, pub: pub, agora: &agora, vm: "7aa604f7-00aa", fisico: "7aa604f7-00bb", capacidades: []string{protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityScreenNoAsk}}
	guarda, _ := machinebox.Generate()
	p.h, p.st, _ = ambientePaginas(t, api.WithBIOSEscrow(guarda), api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv), api.WithClock(func() time.Time { return *p.agora }))
	abreSessaoDe(t, p.st, sessaoN1, "bia.lima", panel.RoleSupport)
	p.tv = "7aa604f7-00cc"
	for id, x := range map[string][3]string{p.tv: {"tv-saguao", "Dell Inc.", "OptiPlex 3080"}, p.vm: {"vm-arquivos", "VMware, Inc.", "VMware Virtual Platform"}, p.fisico: {"srv-banco", "HPE", "ProLiant DL380 Gen10"}} {
		cred := credencialDe(t, p.st, id)
		src.fleet.EvaluatedAt = agora
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: id, Hostname: x[0], OS: "Windows", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora})
		if id == p.tv {
			p.cred = cred
		}
		sim, os := true, "Windows Server 2022 Standard"
		if id == p.tv {
			os = "Windows 11 Pro"
		}
		if _, err := p.st.SaveInventory(context.Background(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: "i" + id, OS: protocol.OSInfo{Family: "windows", Name: os, Hostname: x[0]},
			Hardware: &protocol.Hardware{Manufacturer: x[1], Model: x[2], Sources: []string{}, Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &sim, Mode: protocol.FirmwareUEFI}}}); err != nil {
			t.Fatal(err)
		}
	}
	p.checkin(painelTV)
	return p
}

// checkin: a TV fala com o servidor, com esta conta na tela (vazia: ninguém).
func (p *parqueExcecoes) checkin(conta string) {
	p.t.Helper()
	st := &protocol.MachineState{CollectedAt: *p.agora}
	if conta != "" {
		st.Users = []protocol.LoggedUser{{Account: `EXEMPLO\remota`, Session: "rdp", Active: true}, {Account: conta, Session: protocol.SessionConsole, Active: true}}
	}
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now().UTC(), Capabilities: p.capacidades, State: st})
	if r := envia(p.h, "POST", "/api/v1/agent/checkin", p.cred, b); r.Code != http.StatusOK {
		p.t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
}

func (p *parqueExcecoes) da(sessao string, muda url.Values) (codigo int, destino string) {
	f := url.Values{"tipo": {"tela"}, "maquina": {p.tv}, "motivo": {"painel de senhas do saguão, TV sem teclado"}, "dias": {"180"}, "sem-pessoa": {"1"}}
	for k, v := range muda {
		f[k] = v
	}
	r := pagina(p.h, "POST", "/painel/excecoes", sessao, f)
	l, _ := url.QueryUnescape(local(r))
	return r.Code, l
}

func (p *parqueExcecoes) abertas(kind string) []store.MachineException {
	p.t.Helper()
	l, err := p.st.Exceptions(context.Background(), store.ExceptionFilter{Kind: kind, Open: true})
	if err != nil {
		p.t.Fatal(err)
	}
	return l
}

func (p *parqueExcecoes) trilha(acao string) []store.AuditEvent {
	p.t.Helper()
	l, err := p.st.AuditEvents(context.Background(), store.AuditFilter{Action: acao})
	if err != nil {
		p.t.Fatal(err)
	}
	return l
}

// Só o administrador dá a exceção, com um motivo que explique, um prazo, a confirmação de que ninguém trabalha ali, e só para a conta que está na tela.
func TestExcecaoDaTelaQuemPodeEComo(t *testing.T) {
	p := novoParqueExcecoes(t)
	for _, s := range []string{sessaoTeste, sessaoN1} {
		if c, _ := p.da(s, nil); c != http.StatusForbidden {
			t.Errorf("quem não é administrador deu a exceção: %d", c)
		}
		if c := pagina(p.h, "GET", "/painel/excecoes", s, nil).Code; c != http.StatusForbidden {
			t.Errorf("quem não é administrador leu a lista: %d", c)
		}
	}
	for nome, c := range map[string]struct {
		muda url.Values
		quer string
	}{
		"só um ponto":           {url.Values{"motivo": {"."}}, "Escreva o motivo"},
		"vários pontos":         {url.Values{"motivo": {strings.Repeat(". ", 20)}}, "não explica"},
		"a mesma letra":         {url.Values{"motivo": {strings.Repeat("a", 30)}}, "não explica"},
		"teste teste":           {url.Values{"motivo": {"teste teste teste teste"}}, "não explica"},
		"motivo sem dizer nada": {url.Values{"motivo": {"preciso de acesso remoto"}}, "não explica"},
		"sem prazo":             {url.Values{"dias": {"9999"}}, "prazo"},
		"sem confirmar":         {url.Values{"sem-pessoa": {""}}, "ninguém trabalha"},
	} {
		if _, l := p.da(sessaoAdmin, c.muda); !strings.Contains(l, "excecao-erro=") || !strings.Contains(l, c.quer) {
			t.Errorf("%s: %s", nome, l)
		}
	}
	p.checkin("") // ninguém na tela: não há conta a que prender a exceção
	if _, l := p.da(sessaoAdmin, nil); !strings.Contains(l, "ninguém está na tela") {
		t.Errorf("sem ninguém na tela: %s", l)
	}
	if n := len(p.abertas("")); n != 0 || len(p.trilha("tela.sem_pergunta.autorizar")) != 0 {
		t.Fatalf("alguma recusada passou: %d", n)
	}
	p.checkin(painelTV)
	if _, l := p.da(sessaoAdmin, nil); !strings.Contains(l, "excecao-feita=1") {
		t.Fatalf("dar: %s", l)
	}
	x := p.abertas(store.ExceptionScreen)
	if len(x) != 1 || x[0].Account != painelTV || x[0].By != "thyago" || x[0].Until == nil || !x[0].Until.Equal(p.agora.AddDate(0, 0, 180)) {
		t.Fatalf("gravada: %+v", x)
	}
	ev := p.trilha("tela.sem_pergunta.autorizar")
	if len(ev) != 1 || ev[0].Target != p.tv || !strings.Contains(ev[0].Detail, painelTV) || !strings.Contains(ev[0].Detail, "motivo: painel de senhas do saguão") {
		t.Errorf("trilha: %+v", ev)
	}
	pg := pagina(p.h, "GET", "/painel/excecoes", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"tv-saguao", "painel de senhas do saguão", "<code>" + painelTV + "</code>", "é uma no parque"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("a lista não diz %q", quer)
		}
	}
	// Vários de uma vez: o que serve entra, o que não serve diz por quê.
	if _, l := p.da(sessaoAdmin, url.Values{"maquina": {""}, "nomes": {"tv-saguao\nsrv-banco"}}); !strings.Contains(l, "1 exceção dada") || !strings.Contains(l, "srv-banco: ninguém está na tela") {
		t.Errorf("em lote: %s", l)
	}
	if _, l := p.da(sessaoAdmin, url.Values{"maquina": {""}, "nomes": {"nao-existe"}}); !strings.Contains(l, "Não estão no parque") {
		t.Errorf("nome errado: %s", l)
	}
}

// Com a exceção, o pedido vai com a conta autorizada, a trilha separa e o fim conta o uso; sem ela, vencida ou com o agente anterior, a pergunta volta.
func TestExcecaoDaTelaNoPedido(t *testing.T) {
	p := novoParqueExcecoes(t)
	ctx := context.Background()
	abre := func(motivo string) (noAsk, sessao, destino string) {
		t.Helper()
		r := pagina(p.h, "POST", "/painel/maquinas/"+p.tv+"/tela", sessaoAdmin, url.Values{"motivo": {motivo}, "modo": {"controlar"}, "minutos": {"30"}, "largura": {"1280"}})
		if sessao = strings.TrimPrefix(local(r), "/painel/tela/"); sessao == local(r) {
			return "", "", local(r)
		}
		env, _ := p.st.DeliverJobs(ctx, p.tv, *p.agora)
		for _, e := range env {
			if j, err := jobs.Verify(p.pub, e, p.tv, *p.agora, 0); err == nil && j.Type == jobs.TypeScreen {
				if sp, err := jobs.ParseScreenParams(j.Params); err == nil && sp.Session == sessao {
					return sp.NoAsk, sessao, local(r)
				}
			}
		}
		t.Fatal("o job não saiu")
		return
	}
	fecha := func(sessao string) {
		t.Helper()
		if r := pagina(p.h, "POST", "/painel/tela/"+sessao+"/encerrar", sessaoAdmin, url.Values{}); r.Code != http.StatusSeeOther {
			t.Fatalf("encerrar: %d", r.Code)
		}
	}
	if _, _, l := abre(".............."); !strings.Contains(l, "tela-erro=motivo-fraco") {
		t.Errorf("o motivo só de pontos passou: %s", l)
	}
	noAsk, s, _ := abre("chamado 4821")
	if noAsk != "" {
		t.Errorf("sem exceção e sem pergunta: %q", noAsk)
	}
	fecha(s)

	if _, l := p.da(sessaoAdmin, nil); !strings.Contains(l, "excecao-feita=1") {
		t.Fatal(l)
	}
	pg := pagina(p.h, "GET", "/painel/maquinas/"+p.tv, sessaoAdmin, nil).Body.String()
	if !strings.Contains(pg, "Abrir a tela sem perguntar") || !strings.Contains(pg, "Encerrar a exceção") {
		t.Error("a página do computador não mostra a exceção")
	}
	if noAsk, s, _ = abre("chamado 4822, painel parado"); noAsk != painelTV {
		t.Fatalf("o pedido foi sem a conta: %q", noAsk)
	}
	ev := p.trilha("tela.abrir_sem_pergunta")
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "pela exceção 1 (dada por thyago") || !strings.Contains(ev[0].Detail, "motivo: chamado 4822") || len(p.trilha("tela.abrir")) != 1 {
		t.Errorf("trilha do pedido: %+v", ev)
	}
	if c, _ := enviaTela(t, p.h, p.cred, s, protocol.ScreenStateActive, quadroJPEG(t, 320, 200), protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "320x200", protocol.ScreenHeaderDetail, protocol.ScreenUnasked+painelTV); c != http.StatusOK {
		t.Fatalf("quadro: %d", c)
	}
	if b := pagina(p.h, "GET", "/painel/tela/"+s, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "abriu sem perguntar") {
		t.Error("a página da sessão não diz que abriu sem perguntar")
	}
	fecha(s)
	fim := p.trilha("tela.encerrar")
	if len(fim) != 2 || !strings.Contains(fim[0].Detail+fim[1].Detail, "abriu sem perguntar, com "+painelTV+" na tela (exceção 1)") {
		t.Errorf("trilha do fim: %+v", fim)
	}
	if x := p.abertas(store.ExceptionScreen); len(x) != 1 || x[0].Uses != 1 || x[0].UsedBy != "thyago" {
		t.Errorf("o uso não foi contado: %+v", x)
	}

	// O agente anterior não conhece a exceção: a pergunta aparece, e a página diz.
	todas := p.capacidades
	p.capacidades = todas[:2]
	p.checkin(painelTV)
	if noAsk, s, _ = abre("chamado 4823, painel parado"); noAsk != "" {
		t.Error("mandou ao agente que não sabe")
	}
	fecha(s)
	if pg := pagina(p.h, "GET", "/painel/maquinas/"+p.tv, sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "ainda não sabe abrir sem perguntar") {
		t.Error("a página não avisa do agente anterior")
	}
	p.capacidades = todas
	p.checkin(painelTV)

	// Encerrada: volta a perguntar, e fica na trilha com quem e quantos usos.
	x := p.abertas(store.ExceptionScreen)[0]
	fimDaExcecao := "/painel/excecoes/" + strconv.FormatInt(x.ID, 10) + "/encerrar"
	f := url.Values{"tipo": {"tela"}, "maquina": {p.tv}, "volta": {"maquina"}}
	if c := pagina(p.h, "POST", fimDaExcecao, sessaoN1, f).Code; c != http.StatusForbidden {
		t.Errorf("quem não é administrador encerrou: %d", c)
	}
	if l := local(pagina(p.h, "POST", fimDaExcecao, sessaoAdmin, f)); !strings.Contains(l, "/painel/maquinas/"+p.tv+"?excecao-encerrada=1") {
		t.Errorf("encerrar: %s", l)
	}
	if ev := p.trilha("tela.sem_pergunta.encerrar"); len(ev) != 1 || !strings.Contains(ev[0].Detail, "1 uso") {
		t.Errorf("trilha do fim da exceção: %+v", ev)
	}
	if noAsk, s, _ = abre("chamado 4824, painel parado"); noAsk != "" {
		t.Error("encerrada, ainda abre sem perguntar")
	}
	fecha(s)

	// Vencida: o mesmo, sem ninguém precisar encerrar.
	if _, l := p.da(sessaoAdmin, url.Values{"dias": {"30"}}); !strings.Contains(l, "excecao-feita=1") {
		t.Fatal(l)
	}
	if err := p.st.UseException(ctx, 1, "x", *p.agora); err != nil {
		t.Fatal(err)
	}
	l, _ := p.st.Exceptions(ctx, store.ExceptionFilter{MachineID: p.tv, Open: true})
	if l[0].Live(p.agora.AddDate(0, 0, 31)) {
		t.Error("vale depois do prazo")
	}
}

// A VM e o servidor que o administrador pôs de fora não entram no controle da BIOS: nem nas contas, nem no pedido direto.
func TestForaDoControleDaBIOS(t *testing.T) {
	p := novoParqueExcecoes(t)
	ver := func(u string) string { return pagina(p.h, "GET", u, sessaoAdmin, nil).Body.String() }
	if b := ver("/painel/maquinas/" + p.vm + "?aba=bios"); !strings.Contains(b, "Esta é uma máquina virtual") || strings.Contains(b, "/bios/reiniciar") || strings.Contains(b, "/bios/preparar") {
		t.Error("a VM não explica que está fora, ou ainda oferece a troca")
	}
	if b := ver("/painel/maquinas/" + p.fisico + "?aba=bios"); strings.Contains(b, "Fora do controle da BIOS</h2>") || !strings.Contains(b, "Pôr fora do controle da BIOS") || !strings.Contains(b, "/bios/preparar") {
		t.Error("o servidor físico começa dentro, com o caminho para sair")
	}
	for _, m := range []string{".", "servidor servidor servidor"} {
		if _, l := p.da(sessaoAdmin, url.Values{"tipo": {"bios"}, "maquina": {p.fisico}, "motivo": {m}}); !strings.Contains(l, "excecao-erro=") {
			t.Errorf("motivo %q passou: %s", m, l)
		}
	}
	if _, l := p.da(sessaoAdmin, url.Values{"tipo": {"bios"}, "maquina": {p.fisico}, "motivo": {"servidor do banco de dados, senha da infra"}}); !strings.Contains(l, "excecao-feita=1") || !strings.Contains(l, "aba=bios") {
		t.Fatalf("pôr de fora: %s", l)
	}
	if _, l := p.da(sessaoAdmin, url.Values{"tipo": {"bios"}, "maquina": {p.vm}, "motivo": {"servidor de arquivos do setor"}}); !strings.Contains(l, "já está fora sozinha") {
		t.Errorf("a VM: %s", l)
	}
	if x := p.abertas(store.ExceptionBIOS); len(x) != 1 || x[0].Until != nil || x[0].Account != "" {
		t.Fatalf("gravada: %+v", x)
	}
	if ev := p.trilha("bios.excecao.criar"); len(ev) != 1 || ev[0].Target != p.fisico {
		t.Errorf("trilha: %+v", ev)
	}
	fleet, err := p.st.BIOSFleet(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range fleet {
		if (r.Exempt != "") != (r.MachineID == p.fisico) {
			t.Errorf("a frota da BIOS: %s %q", r.Hostname, r.Exempt)
		}
	}
	b := ver("/painel/servidores")
	for _, quer := range []string{"vm-arquivos", "VMware", "srv-banco", "servidor do banco de dados, senha da infra", "não se aplica"} {
		if !strings.Contains(b, quer) {
			t.Errorf("Servidores e VMs sem %q", quer)
		}
	}
	if strings.Contains(b, "tv-saguao") {
		t.Error("a TV não é servidor")
	}
	if b := ver("/painel/servidores?tipo=vm"); !strings.Contains(b, "vm-arquivos") || strings.Contains(b, "srv-banco") {
		t.Error("o filtro das VMs")
	}
	if b := pagina(p.h, "GET", "/painel/servidores", sessaoTeste, nil); b.Code != http.StatusOK || strings.Contains(b.Body.String(), "/painel/excecoes") {
		t.Error("a leitura vê a lista, sem o caminho das exceções")
	}
	for _, id := range []string{p.vm, p.fisico} {
		if l := local(pagina(p.h, "POST", "/painel/maquinas/"+id+"/bios/preparar", sessaoAdmin, url.Values{})); !strings.Contains(l, "bios-erro=excecao") {
			t.Errorf("o pedido direto passou: %s", l)
		}
	}
	if b := ver("/painel/bios"); !strings.Contains(b, "2 computadores") {
		t.Error("o Controle da BIOS não diz quantos ficaram de fora")
	}
	if b := ver("/painel/bios/lote"); !strings.Contains(b, "máquina virtual, ou posta de fora por um administrador") {
		t.Error("o lote não separa as exceções")
	}
	// De volta ao controle.
	x := p.abertas(store.ExceptionBIOS)[0]
	pagina(p.h, "POST", "/painel/excecoes/"+strconv.FormatInt(x.ID, 10)+"/encerrar", sessaoAdmin, url.Values{"tipo": {"bios"}, "maquina": {p.fisico}})
	if len(p.abertas(store.ExceptionBIOS)) != 0 || len(p.trilha("bios.excecao.encerrar")) != 1 {
		t.Error("encerrar")
	}
}
