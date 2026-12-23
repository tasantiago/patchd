package userapp

import (
	"context"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// macDeTeste é o agente de um Mac: a loja e a atualização encomendada.
type macDeTeste struct {
	mu       sync.Mutex
	mac      *protocol.MyMac
	semLoja  string // o código com que a loja falha
	codigo   string // e o da pergunta do Mac
	pedidos  []localapi.Request
	catalogo protocol.SelfServiceCatalog
}

func (m *macDeTeste) call(_ context.Context, r localapi.Request) (localapi.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch r.Op {
	case localapi.OpMacUpdate:
		m.pedidos = append(m.pedidos, r)
		if m.codigo != "" {
			return localapi.Response{Code: m.codigo, Error: "não"}, nil
		}
		return localapi.Response{OK: true, MyMac: m.mac}, nil
	case localapi.OpCatalog:
		if m.semLoja != "" {
			return localapi.Response{Code: m.semLoja, Error: "sem a loja"}, nil
		}
		c := m.catalogo
		return localapi.Response{OK: true, Account: `EXEMPLO\ana.souza`, Catalog: &c}, nil
	}
	return localapi.Response{Code: localapi.CodeOff}, nil
}

// 23/12/2026 é uma quarta-feira.
func macApp(m *macDeTeste) *App {
	a := New(m.call)
	a.Addr, a.system, a.Loc = "127.0.0.1:5555", "darwin", time.UTC
	a.Now = func() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) }
	return a
}

func prazo(day, hour int) *time.Time {
	t := time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC)
	return &t
}

func vezDaPessoa() *protocol.MyMac {
	return &protocol.MyMac{AppleSilicon: new(true), CanAuthorize: new(true), OnBattery: new(false), Update: protocol.MacUpdate{JobID: 7, Title: "macOS Tahoe 26.7.5",
		Version: "26.7.5", Restart: true, Phase: protocol.MacPerson, Downloaded: true, Deadline: prazo(30, 18), Free: 60 << 30, Need: 15 << 30}}
}

func contem(t *testing.T, nome string, w *httptest.ResponseRecorder, quer []string, naoQuer ...string) {
	t.Helper()
	b := w.Body.String()
	for _, s := range quer {
		if !strings.Contains(b, s) {
			t.Errorf("%s: falta %q\n%s", nome, s, b)
		}
	}
	for _, s := range naoQuer {
		if strings.Contains(b, s) {
			t.Errorf("%s: sobra %q", nome, s)
		}
	}
}

func TestAbaDoMacPorFase(t *testing.T) {
	com := func(change func(m *protocol.MyMac)) *protocol.MyMac {
		m := vezDaPessoa()
		change(m)
		return m
	}
	fase := func(f string, blockers ...string) func(m *protocol.MyMac) {
		return func(m *protocol.MyMac) { m.Update.Phase, m.Update.Blockers = f, blockers }
	}
	passos := []string{"Abrir a Atualização de Software", "mac-abrir", "mac-depois"}
	for nome, c := range map[string]struct {
		mac     *protocol.MyMac
		quer    []string
		naoQuer []string
	}{
		"a vez da pessoa": {vezDaPessoa(), append([]string{"passe para o macOS Tahoe 26.7.5 até quarta-feira, 30/12, às 18:00.", "já está baixada", "✓ Tomada", "✓ Espaço no disco", "Hoje, às 18:00", "Amanhã, às 09:00",
			"nem esta página nem a equipe de TI pedem a sua senha", "O macOS pede a senha", `title="é a sua vez"`}, passos...), []string{"type=\"password\"", "Libere espaço"}},
		"na bateria e sem espaço": {com(func(m *protocol.MyMac) { m.OnBattery, m.Update.Free, m.Update.Downloaded = new(true), 8<<30, false }),
			[]string{"Ligue o Mac na tomada", "Libere espaço no disco", "Há 8,6 GB livres", "perto de 16 GB"}, []string{"já está baixada", "✓ Tomada"}},
		"o disco não foi lido": {com(func(m *protocol.MyMac) { m.Update.Free, m.Update.Need = 0, 0 }), passos, []string{"Espaço no disco", "Libere espaço"}},
		"Mac de mesa":          {com(func(m *protocol.MyMac) { m.OnBattery = nil }), passos, []string{"Tomada", "tomada"}},
		"Intel":                {com(func(m *protocol.MyMac) { m.AppleSilicon, m.CanAuthorize = new(false), nil }), append([]string{"Se o macOS pedir a senha"}, passos...), nil},
		"sem prazo":            {com(func(m *protocol.MyMac) { m.Update.Deadline = nil }), []string{"passe para o macOS Tahoe 26.7.5."}, []string{" até "}},
		"o prazo é hoje":       {com(func(m *protocol.MyMac) { m.Update.Deadline = prazo(23, 18) }), []string{"até hoje, às 18:00.", "Hoje, às 18:00"}, []string{"Amanhã"}},
		"o prazo passou":       {com(func(m *protocol.MyMac) { m.Update.Deadline = prazo(21, 18) }), []string{"acabou em 21/12. Faça assim que puder.", "Amanhã, às 09:00"}, []string{" até "}},
		"acabou hoje":          {com(func(m *protocol.MyMac) { m.Update.Deadline = prazo(23, 8) }), []string{"acabou hoje, às 08:00."}, nil},
		"outra pessoa":         {com(func(m *protocol.MyMac) { m.CanAuthorize, m.Owners = new(false), []string{"rui.lima", "ti-local"} }), []string{"quem pode: rui.lima, ti-local."}, passos},
		"ninguém pode":         {com(func(m *protocol.MyMac) { m.CanAuthorize = new(false) }), []string{"Nenhuma conta deste Mac pode autorizar"}, passos},
		"baixando": {com(func(m *protocol.MyMac) {
			m.Update.Phase, m.Update.Percent, m.Update.Size = protocol.MacDownloading, 43, 1306099<<10
		}), []string{"Baixando o macOS Tahoe 26.7.5 (1,3 GB). Pode continuar trabalhando.", `value="43"`}, passos},
		"instalando":         {com(fase(protocol.MacInstalling)), []string{"salve o que estiver aberto"}, passos},
		"instalada":          {com(fase(protocol.MacInstalled)), []string{"Pronto: este Mac já está no macOS Tahoe 26.7.5."}, passos},
		"falhou":             {com(fase(protocol.MacFailed)), []string{"não deu certo", "Você não precisa fazer nada."}, passos},
		"espera a janela":    {com(func(m *protocol.MyMac) { fase(protocol.MacWaiting, protocol.MacBlockTime)(m); m.Start = prazo(23, 20) }), []string{"Começa hoje, às 20:00."}, passos},
		"espera a tomada":    {com(fase(protocol.MacWaiting, protocol.MacBlockBattery)), []string{"espera o Mac na tomada", "Ligue o carregador"}, passos},
		"espera outra rede":  {com(fase(protocol.MacWaiting, protocol.MacBlockHotspot)), []string{"vem de um celular"}, passos},
		"espera ficar livre": {com(fase(protocol.MacWaiting, protocol.MacBlockInUse)), []string{"quando ninguém estiver usando"}, passos},
		"espera espaço": {com(func(m *protocol.MyMac) { fase(protocol.MacWaiting, protocol.MacBlockSpace)(m); m.Update.Free = 5 << 30 }),
			[]string{"espera espaço no disco", "Há 5,4 GB livres"}, passos},
		"vai tentar de novo": {com(func(m *protocol.MyMac) { fase(protocol.MacWaiting)(m); m.Update.Detail = "baixar: a rede caiu" }), []string{"vai tentar de novo sozinho"}, append([]string{"a rede caiu"}, passos...)},
	} {
		a := macApp(&macDeTeste{mac: c.mac})
		contem(t, nome, get(a, a.base()+"?aba=mac"), append([]string{`aria-current="page"`, "Atualizar o Mac"}, c.quer...), c.naoQuer...)
	}
}

// Sem encomenda, num agente anterior ou fora do Mac, a aba não existe.
func TestAbaDoMacSoComEncomenda(t *testing.T) {
	for nome, m := range map[string]*macDeTeste{"sem encomenda": {}, "agente anterior": {codigo: localapi.CodeInvalid}, "outro sistema": {mac: vezDaPessoa()}} {
		a := macApp(m)
		if nome == "outro sistema" {
			a.system = "windows"
		}
		contem(t, nome, get(a, a.base()+"?aba=mac"), []string{"Atualizações para você"}, "Atualizar o Mac", "26.7.5")
		if nome == "outro sistema" {
			if len(m.pedidos) != 0 {
				t.Errorf("fora do Mac, perguntou: %+v", m.pedidos)
			}
			if w := post(a, a.base()+"mac-abrir", url.Values{}, "http://"+a.Addr); w.Code != 400 {
				t.Errorf("fora do Mac, abriu: %d", w.Code)
			}
		}
	}
}

// Nas outras abas, o pedido aparece no alto, só para quem pode atender.
func TestPedidoDoMacNasOutrasAbas(t *testing.T) {
	m := &macDeTeste{mac: vezDaPessoa()}
	a := macApp(m)
	quer := []string{"passe para o macOS Tahoe 26.7.5 até quarta-feira, 30/12, às 18:00. <a href=\"" + a.base() + "?aba=mac\">Ver como fazer</a>"}
	contem(t, "loja", get(a, a.base()+"?aba=loja"), quer)
	contem(t, "a própria aba", get(a, a.base()+"?aba=mac"), nil, "Ver como fazer")
	m.mac.CanAuthorize = new(false)
	contem(t, "quem não pode", get(a, a.base()+"?aba=loja"), []string{"Atualizar o Mac"}, "Ver como fazer")
	m.mac = vezDaPessoa()
	m.mac.Update.Phase = protocol.MacDownloading
	contem(t, "ainda baixando", get(a, a.base()+"?aba=loja"), []string{"Atualizar o Mac"}, "Ver como fazer", "é a sua vez")
	if h := get(a, a.base()+"?aba=mac").Header().Get("Refresh"); h != "20" {
		t.Errorf("baixando, a página não anda: %q", h)
	}
}

// Quem não pode autorizar ganha o caminho para a equipe de TI, se há um.
func TestMacSemAutorizacaoLevaATI(t *testing.T) {
	m := &macDeTeste{mac: vezDaPessoa()}
	m.mac.CanAuthorize = new(false)
	m.catalogo.Desk = &protocol.ServiceDesk{Name: "Portal de chamados", URL: "https://chamados.exemplo.local/"}
	a := macApp(m)
	contem(t, "com o sistema de chamados", get(a, a.base()+"?aba=mac"), []string{`<a class="btn" href="` + a.base() + `?aba=ajuda">Abrir chamado</a>`})
}

func TestAbrirAAtualizacaoDeSoftware(t *testing.T) {
	a := macApp(&macDeTeste{mac: vezDaPessoa()})
	var abriu []string
	a.openPane = func(u string) { abriu = append(abriu, u) }
	if w := post(a, a.base()+"mac-abrir", url.Values{}, "http://site.exemplo"); w.Code != 403 || len(abriu) != 0 {
		t.Fatalf("de outra origem: %d %q", w.Code, abriu)
	}
	w := post(a, a.base()+"mac-abrir", url.Values{}, "http://"+a.Addr)
	if w.Code != 303 || w.Header().Get("Location") != a.base()+"?aba=mac" || !slices.Equal(abriu, []string{updatePane}) {
		t.Fatalf("abrir: %d %v %q", w.Code, w.Header(), abriu)
	}
	contem(t, "o recado", get(a, a.base()+"?aba=mac"), []string{"abriu em outra janela"})
}

func TestLembrarDepois(t *testing.T) {
	m := &macDeTeste{mac: vezDaPessoa()}
	a := macApp(m)
	depois := func(quando string) *localapi.Request {
		m.pedidos = nil
		if w := post(a, a.base()+"mac-depois", url.Values{"quando": {quando}}, "http://"+a.Addr); w.Code != 303 {
			t.Fatalf("%s: %d", quando, w.Code)
		}
		for _, r := range m.pedidos {
			if r.Action == localapi.MacLater {
				return &r
			}
		}
		return nil
	}
	for quando, quer := range map[string]time.Time{"1h": a.Now().Add(time.Hour), "hoje": *prazo(23, 18), "amanha": *prazo(24, 9)} {
		if r := depois(quando); r == nil || r.At == nil || !r.At.Equal(quer) {
			t.Errorf("%s: %+v", quando, r)
		}
	}
	contem(t, "combinado", get(a, a.base()+"?aba=mac"), []string{"Combinado: o lembrete volta "})
	if r := depois("ano que vem"); r != nil {
		t.Errorf("hora inventada: %+v", r)
	}
	contem(t, "não marcou", get(a, a.base()+"?aba=mac"), []string{"Não deu para marcar o lembrete"})
	// No fim da tarde, "hoje às 18:00" já não é um lembrete.
	a.Now = func() time.Time { return *prazo(23, 17) }
	if r := depois("hoje"); r != nil {
		t.Errorf("perto das 18: %+v", r)
	}
	m.codigo = localapi.CodeInvalid
	depois("1h")
	m.codigo = ""
	contem(t, "o agente recusou", get(a, a.base()+"?aba=mac"), []string{"Não deu para marcar o lembrete"})
}

// Sem o servidor, ou com o autoatendimento desligado, o Mac se atualiza do mesmo jeito: a página é entre a Central e o agente.
func TestAtualizarOMacSemALoja(t *testing.T) {
	for nome, c := range map[string]struct{ codigo, frase string }{
		"servidor mudo":             {localapi.CodeUnavailable, "O servidor de atualizações não respondeu."},
		"autoatendimento desligado": {localapi.CodeOff, "O autoatendimento está desligado."},
	} {
		m := &macDeTeste{mac: vezDaPessoa(), semLoja: c.codigo}
		a := macApp(m)
		quer := []string{c.frase, "<b>Atualizar o Mac funciona assim mesmo.</b>", "Abrir a Atualização de Software", `class="ativo"`}
		contem(t, nome, get(a, a.base()+"?aba=mac"), quer)
		contem(t, nome+", pelo ícone", get(a, a.base()), quer) // é por onde o lembrete manda abrir
		m.mac.Update.Phase = protocol.MacDownloading
		contem(t, nome+", nada a fazer", get(a, a.base()), []string{c.frase, "Atualizar o Mac"}, "funciona assim mesmo")
		m.mac = nil
		contem(t, nome+", sem encomenda", get(a, a.base()+"?aba=mac"), []string{c.frase}, "Atualizar o Mac")
	}
	// Quem já falou com o servidor uma vez também tem a aba Resolver, e ela continua lá.
	c, a := comLoja(t)
	derruba(c, a)
	a.system = "darwin"
	call := a.Call
	mac := vezDaPessoa()
	a.Call = func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpMacUpdate {
			return localapi.Response{OK: true, MyMac: mac}, nil
		}
		return call(ctx, r)
	}
	contem(t, "com o que se lembra", get(a, a.base()+"?aba=mac"), []string{"Atualizar o Mac funciona assim mesmo", "Abrir a Atualização de Software", "Resolver um problema", "Central da Casa"})
	mac = nil
	contem(t, "e sem encomenda", get(a, a.base()+"?aba=mac"), []string{"O que não está funcionando?"}, "Atualizar o Mac")
}

// O servidor que aceita a conexão e não diz nada não prende a página do Mac.
func TestMacNaoEsperaOServidorMudo(t *testing.T) {
	m := &macDeTeste{mac: vezDaPessoa()}
	a := macApp(m)
	a.memory.wait = 50 * time.Millisecond
	a.Call = func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpCatalog {
			<-ctx.Done()
			return localapi.Response{}, ctx.Err()
		}
		return m.call(ctx, r)
	}
	start := time.Now()
	contem(t, "servidor mudo", get(a, a.base()+"?aba=mac"), []string{"Abrir a Atualização de Software"})
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("esperou %v", d)
	}
}

func TestLembreteDoMac(t *testing.T) {
	a := macApp(nil)
	for nome, c := range map[string]struct {
		mac  *protocol.MyMac
		quer string
	}{
		"no prazo":  {vezDaPessoa(), "macOS Tahoe 26.7.5 até quarta-feira, 30/12, às 18:00: você escolhe a hora. Veja como pelo escudo na barra de menus."},
		"sem prazo": {func() *protocol.MyMac { m := vezDaPessoa(); m.Update.Deadline = nil; return m }(), "macOS Tahoe 26.7.5: você escolhe a hora. Veja como pelo escudo na barra de menus."},
		"na bateria": {func() *protocol.MyMac {
			m := vezDaPessoa()
			m.OnBattery, m.Update.Deadline = new(true), prazo(20, 18)
			return m
		}(), "O prazo do macOS Tahoe 26.7.5 acabou em 20/12. Ligue na tomada antes. Veja como pelo escudo na barra de menus."},
		"não pode": {func() *protocol.MyMac { m := vezDaPessoa(); m.CanAuthorize = new(false); return m }(), "Este Mac precisa do macOS Tahoe 26.7.5, e a sua conta não pode autorizar. Fale com a equipe de TI."},
	} {
		if got := a.macNotice(c.mac); got != c.quer {
			t.Errorf("%s:\n%s\nquero\n%s", nome, got, c.quer)
		}
	}
	n := Notice{Mac: "x", Updates: []string{"7-Zip"}}
	if title, text := noticeText(n); title != "Atualização do Mac" || text != "x" || n.Tab() != tabMac {
		t.Errorf("aviso: %q %q %q", title, text, n.Tab())
	}
}

// O ícone só avisa quando o agente diz que está na hora.
func TestVigiaDoMac(t *testing.T) {
	m := &macDeTeste{mac: vezDaPessoa()}
	a := macApp(m)
	out := make(chan Notice)
	go a.WatchMac(t.Context(), time.Millisecond, 5*time.Millisecond, out)
	select {
	case n := <-out:
		t.Fatalf("avisou fora de hora: %+v", n)
	case <-time.After(80 * time.Millisecond):
	}
	m.mu.Lock()
	hora := *m.mac
	hora.Remind = true
	m.mac = &hora
	for _, r := range m.pedidos {
		if r.Action != localapi.MacRemind {
			t.Errorf("pediu %+v", r)
		}
	}
	m.mu.Unlock()
	select {
	case n := <-out:
		if !strings.HasPrefix(n.Mac, "macOS Tahoe 26.7.5 até ") {
			t.Errorf("aviso: %+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("não avisou")
	}
}

// O macOS não diz se há reinício pendente: a aba que só diria "não sei" não aparece. Com um reinício marcado, sim.
func TestAbaReinicioNoMac(t *testing.T) {
	m := &macDeTeste{catalogo: protocol.SelfServiceCatalog{Reboot: &protocol.SelfServiceRebootState{Allowed: true}}}
	a := macApp(m)
	contem(t, "sem o sinal", get(a, a.base()), nil, `title="Reinício"`)
	contem(t, "pela URL", get(a, a.base()+"?aba=reinicio"), []string{"Atualizações para você"}, "não sabe se este computador")
	m.catalogo.Reboot = &protocol.SelfServiceRebootState{Allowed: true, JobID: 9, At: prazo(23, 18)}
	contem(t, "marcado", get(a, a.base()+"?aba=reinicio"), []string{`title="Reinício"`, "Reinício agendado para as <b>18:00</b>"})
	a.system = "linux"
	m.catalogo.Reboot = &protocol.SelfServiceRebootState{Allowed: true}
	contem(t, "nos outros sistemas, continua", get(a, a.base()+"?aba=reinicio"), []string{"ainda não sabe se este computador precisa reiniciar"})
}
