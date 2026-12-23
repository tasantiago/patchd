package userapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/deskapps"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/inuse"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/lostfile"
	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/pendrive"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/screens"
	"github.com/tasantiago/patchd/internal/smartcard"
	"github.com/tasantiago/patchd/internal/solve"
	"github.com/tasantiago/patchd/internal/sound"
	"github.com/tasantiago/patchd/internal/uptime"
	"github.com/tasantiago/patchd/internal/vpn"
)

// computador é o computador de mentira: o que o agente e a conta da pessoa leem.
type computador struct {
	mu      sync.Mutex
	loja    protocol.SelfServiceCatalog
	rede    protocol.MyNetwork
	fila    protocol.DiagPrinting
	quedas  []protocol.DiagCrash
	pastas  []netshare.Own
	pediu   []string // operações do canal
	corrige func(c *computador, fix string) localapi.Response
	religa  func(string) error
	site    func(uptime.Address) (uptime.Result, bool)
	espera  chan struct{} // segura a leitura
	guias   []protocol.SelfServiceGuide
}

func (c *computador) call(ctx context.Context, r localapi.Request) (localapi.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pediu = append(c.pediu, r.Op)
	switch r.Op {
	case localapi.OpCatalog:
		l := c.loja
		return localapi.Response{OK: true, Account: `EXEMPLO\ana.souza`, Catalog: &l}, nil
	case localapi.OpNetwork:
		n := c.rede
		return localapi.Response{OK: true, Network: &n}, nil
	case localapi.OpMyComputer:
		return localapi.Response{OK: true, MyComputer: &protocol.MyComputer{Items: []protocol.MyItem{{ID: "senha", Level: protocol.MyFine, Title: "Sua senha está valendo"}}}}, nil
	case localapi.OpHelpFix:
		return c.corrige(c, r.Name), nil
	case localapi.OpGuides:
		return localapi.Response{OK: true, Guides: c.guias}, nil
	}
	return localapi.Response{Code: localapi.CodeInvalid, Error: "operação desconhecida"}, nil
}

func (c *computador) vezes(op string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(c.pediu), func(s string) bool { return s != op }))
}

func novoComputador(t *testing.T) (*computador, *App) {
	t.Helper()
	sim := true
	c := &computador{rede: protocol.MyNetwork{Network: &protocol.DiagNetwork{Gateway: "192.0.2.1"}, Server: &protocol.DiagServer{OK: true}},
		loja: protocol.SelfServiceCatalog{MyComputer: protocol.MyComputerOn}, fila: protocol.DiagPrinting{Running: &sim, Printers: []protocol.DiagPrinter{{Name: "Corredor", Default: true}}}}
	a := New(c.call)
	a.Addr, a.Loc, a.fixCheck = "127.0.0.1:5555", time.UTC, time.Millisecond
	a.Solve = &SolveTools{
		Diagnose: func(context.Context, ...string) protocol.Diagnosis {
			if c.espera != nil {
				<-c.espera
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			f := c.fila
			return protocol.Diagnosis{Printing: &f, Crashes: c.quedas, Done: map[string]bool{protocol.DiagBlockCrashes: true}}
		},
		Shares:    func(context.Context) ([]netshare.Own, error) { return c.pastas, nil },
		Readers:   func() ([]smartcard.Reader, error) { return nil, smartcard.ErrUnsupported },
		Reconnect: func(d string) error { return c.religa(d) },
		Check:     func(_ context.Context, at uptime.Address) (uptime.Result, bool) { return c.site(at) },
	}
	return c, a
}

func manda(t *testing.T, a *App, onde string, v url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", a.base()+onde, strings.NewReader(v.Encode()))
	r.Host = a.Addr
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://"+a.Addr)
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}

// resultado espera a conferência terminar e lê a página.
func resultado(t *testing.T, a *App) string {
	t.Helper()
	for range 500 {
		a.mu.Lock()
		run := a.solving.running
		if !run {
			a.catalogAt = time.Time{} // o teste muda a loja entre uma página e outra
		}
		a.mu.Unlock()
		if !run {
			return get(a, a.base()+"?aba=resolver&ver=resultado").Body.String()
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("a conferência não terminou")
	return ""
}

func quer(t *testing.T, onde, pg string, tem ...string) {
	t.Helper()
	for _, s := range tem {
		if !strings.Contains(pg, s) {
			t.Errorf("%s: falta %q em\n%s", onde, s, pg[max(0, strings.Index(pg, "<main>")):])
		}
	}
}

func TestResolverSoComMeuComputador(t *testing.T) {
	c, a := novoComputador(t)
	c.loja.MyComputer = ""
	if pg := get(a, a.base()+"?aba=resolver").Body.String(); strings.Contains(pg, "Resolver um problema") {
		t.Error("desligado no servidor, sem a aba")
	}
	c.loja.MyComputer = protocol.MyComputerOn
	a.Solve = nil
	if pg := get(a, a.base()+"?aba=resolver").Body.String(); strings.Contains(pg, "Resolver um problema") {
		t.Error("sem as leituras, sem a aba")
	}
	if w := manda(t, a, "resolver", url.Values{"problema": {"impressora"}}); w.Code != http.StatusBadRequest {
		t.Errorf("%d", w.Code)
	}
}

// O caminho inteiro: a fila presa, o botão que a TI liberou, a conferência que se repete sozinha, e o chamado
// com o que já foi visto e tentado.
func TestResolverAImpressora(t *testing.T) {
	c, a := novoComputador(t)
	c.loja.Desk = &protocol.ServiceDesk{Name: "Portal da TI", URL: "https://chamados.exemplo.local/novo?d=", Fill: "https://chamados.exemplo.local/novo?d={resumo}", Facts: []protocol.DeskFact{{Label: "Computador", Value: "SALA-1"}}}
	c.fila.Jobs, c.fila.OldestMinutes = 2, 30
	quer(t, "a escolha", get(a, a.base()+"?aba=resolver").Body.String(), "Resolver um problema", "A impressora não imprime", "problema=site")
	c.espera = make(chan struct{})
	w := manda(t, a, "resolver", url.Values{"problema": {"impressora"}, "endereco": {"não vale aqui"}})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ver=resultado") {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Location"))
	}
	antes := c.vezes(localapi.OpCatalog)
	g := get(a, a.base()+"?aba=resolver")
	quer(t, "conferindo", g.Body.String(), "Conferindo este computador")
	if !strings.HasPrefix(g.Header().Get("Refresh"), "2; url="+a.base()) || c.vezes(localapi.OpCatalog) != antes {
		t.Errorf("enquanto confere, a página volta sozinha, sem ler a loja de novo: %q", g.Header().Get("Refresh"))
	}
	manda(t, a, "resolver", url.Values{"problema": {"senha"}}) // o segundo clique não começa outra
	close(c.espera)                                            // fechado, não segura mais ninguém
	pg := resultado(t, a)
	quer(t, "sem correção liberada", pg, "2 documentos na fila", "Um documento preso", "Abrir o Portal da TI", "Conferir de novo", "Computador: SALA-1", "d=A%20impressora%20n%C3%A3o%20imprime%0A")
	if strings.Contains(pg, "Resolver agora") {
		t.Error("o botão só aparece se a TI liberou")
	}
	c.loja.Fixes = []protocol.SelfServiceFixOption{{ID: "impressao", Label: "A impressora não imprime"}}
	quer(t, "liberada", resultado(t, a), `name="correcao" value="impressao">Resolver agora`)

	c.corrige = func(c *computador, fix string) localapi.Response {
		if fix != "impressao" {
			return localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: "Isso não está disponível."}}
		}
		c.loja.Fixing = &protocol.SelfServiceFixing{JobID: 7, Label: "A impressora não imprime", State: protocol.SelfFixDone, Text: "A impressão foi destravada."}
		c.fila.Jobs, c.fila.OldestMinutes = 0, 0
		return localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceFixAsked, JobID: 7}}
	}
	manda(t, a, "resolver-corrigir", url.Values{"correcao": {"bloquear-tela"}})
	quer(t, "recusada", resultado(t, a), "Isso não está disponível.", "2 documentos na fila")
	manda(t, a, "resolver-corrigir", url.Values{"correcao": {"impressao"}})
	pg = resultado(t, a)
	quer(t, "corrigida", pg, "Feito.", "A impressão foi destravada.", "Conferi de novo", "a impressão está em ordem", "Já tentado: Destravar a impressão (feito às ")
	if strings.Contains(pg, "2 documentos") {
		t.Error("conferiu de novo?")
	}
	quer(t, "a aba do chamado", get(a, a.base()+"?aba=ajuda").Body.String(), "O que já foi conferido", "Já tentado:")
	quer(t, "a última", get(a, a.base()+"?aba=resolver").Body.String(), "Última conferência:", "A impressora não imprime, às ")

	// Continua preso depois da correção: o botão não volta, que repetir não muda nada.
	c.fila.Jobs, c.fila.OldestMinutes = 2, 30
	manda(t, a, "resolver", url.Values{"problema": {"impressora"}})
	pg = resultado(t, a)
	quer(t, "continua", pg, "2 documentos na fila", "A correção já foi feita, e o problema continua: abra o chamado.", "Já tentado:")
	if strings.Contains(pg, "Resolver agora") {
		t.Error("o botão voltou")
	}

	// Não deu certo: conta no chamado, e o resultado de antes fica.
	c.corrige = func(c *computador, _ string) localapi.Response {
		c.loja.Fixing = &protocol.SelfServiceFixing{JobID: 8, Label: "A impressora não imprime", State: protocol.SelfFixFailed, Text: "Não deu certo desta vez. Fale com a equipe de TI."}
		return localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceFixAsked, JobID: 8}}
	}
	manda(t, a, "resolver-corrigir", url.Values{"correcao": {"impressao"}})
	quer(t, "falhou", resultado(t, a), "Não deu certo desta vez.", "(não deu certo às ")
	// Outro problema, outra história.
	manda(t, a, "resolver", url.Values{"problema": {"senha"}})
	if pg := resultado(t, a); strings.Contains(pg, "Já tentado") || !strings.Contains(pg, "Sua senha está valendo") {
		t.Error("o que se tentou na impressora não é da senha")
	}
	// Duas horas depois, o resultado não conta mais a história de agora.
	a.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); strings.Contains(pg, "conferido") || !strings.Contains(pg, "Computador: SALA-1") {
		t.Error("o resultado velho saiu do chamado")
	}
	if pg := get(a, a.base()+"?aba=resolver&ver=resultado").Body.String(); !strings.Contains(pg, "O que não está funcionando?") {
		t.Error("o resultado velho sai da tela")
	}
}

func TestResolverUmSite(t *testing.T) {
	c, a := novoComputador(t)
	desde := time.Now().Add(-time.Hour)
	c.loja.Systems = []protocol.SelfServiceSystem{{Name: "Processo <1>", State: protocol.SystemUp, Site: "https://processo.exemplo.local/"}, {Name: "Ponto", State: protocol.SystemDown, Since: &desde}, {Name: "Banco", State: protocol.SystemUp}}
	var viu []string
	c.site = func(at uptime.Address) (uptime.Result, bool) {
		viu = append(viu, at.String())
		if at.URL.Scheme == "http" {
			return uptime.Result{Up: true, Code: 200}, false
		}
		return uptime.Result{Step: uptime.StepConnect}, false
	}
	pg := get(a, a.base()+"?aba=resolver&problema=site").Body.String()
	quer(t, "a escolha", pg, "Qual sistema?", `value="Processo &lt;1&gt;"`, `value="Ponto"`, "Outro site")
	if strings.Contains(pg, "Banco") {
		t.Error("uma porta só não se abre no navegador")
	}
	manda(t, a, "resolver", url.Values{"problema": {"site"}, "sistema": {"Processo <1>"}})
	quer(t, "da lista", resultado(t, a), "Processo &lt;1&gt; está no ar para a TI, mas não responde a este computador")
	manda(t, a, "resolver", url.Values{"problema": {"site"}, "sistema": {"Ponto"}})
	quer(t, "fora do ar", resultado(t, a), "Ponto está fora do ar desde ", "não precisa ligar")
	if strings.Join(viu, " ") != "https://processo.exemplo.local/" {
		t.Errorf("conferiu %q", viu)
	}
	c.loja.Systems[1].Maint = &protocol.SystemMaintenance{From: desde, Until: time.Now().Add(time.Hour), Note: "Volta com a versão nova.", Now: true}
	manda(t, a, "resolver", url.Values{"problema": {"site"}, "sistema": {"Ponto"}})
	quer(t, "em manutenção", resultado(t, a), "Ponto está em manutenção programada até ", "não precisa ligar. Volta com a versão nova.")
	viu = nil
	manda(t, a, "resolver", url.Values{"problema": {"site"}, "endereco": {" intranet.exemplo.local/pagina?segredo=1 "}})
	pg = resultado(t, a)
	quer(t, "digitado", pg, "o problema deve estar no navegador", "janela anônima")
	if strings.Contains(pg, "segredo") || strings.Join(viu, " ") != "https://intranet.exemplo.local/pagina http://intranet.exemplo.local/pagina" {
		t.Errorf("sem o que vem depois do ?, e o http como segunda tentativa: %q", viu)
	}
	// O endereço digitado que é o de um sistema da lista ganha o nome dele.
	manda(t, a, "resolver", url.Values{"problema": {"site"}, "endereco": {"https://processo.exemplo.local/login"}})
	quer(t, "digitou o do sistema", resultado(t, a), "está no ar para a TI")
	// Dois sistemas no mesmo servidor: o endereço digitado não diz qual é, e fica com o próprio nome.
	c.loja.Systems = append(c.loja.Systems, protocol.SelfServiceSystem{Name: "Protocolo", State: protocol.SystemUp, Site: "https://processo.exemplo.local/"})
	manda(t, a, "resolver", url.Values{"problema": {"site"}, "endereco": {"https://processo.exemplo.local/login"}})
	quer(t, "dois no mesmo servidor", resultado(t, a), "processo.exemplo.local não respondeu")
	for v, erro := range map[string]string{"": "Escreva o endereço", "meu processo": "não parece um endereço", "ana@exemplo.local": "e-mail", `\\arq01\dados`: "uma pasta", "javascript:alert(1)": "não parece", "https://a b": "não parece"} {
		w := manda(t, a, "resolver", url.Values{"problema": {"site"}, "endereco": {v}})
		if l := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.Contains(l, "problema=site") {
			t.Errorf("%q: %d %s", v, w.Code, l)
		}
		quer(t, v, get(a, w.Header().Get("Location")).Body.String(), erro, "Outro site")
	}
}

// O projetor que o computador vê e não usa: um clique repete a tela, e a Central confere de novo.
func TestResolverAOutraTela(t *testing.T) {
	_, a := novoComputador(t)
	proj := screens.Screen{Name: "EPSON PJ", Plug: "HDMI"}
	agora := screens.State{CanSet: true, Screens: []screens.Screen{{Own: true, Active: true}, proj}}
	pos, erro := []string{}, error(nil)
	a.Solve.Screens = func(context.Context) (screens.State, error) { return agora, nil }
	a.Solve.SetScreen = func(_ context.Context, m string) error {
		if pos = append(pos, m); erro == nil {
			proj.Active = true
			agora.Mode, agora.Screens = m, []screens.Screen{{Own: true, Active: true}, proj}
		}
		return erro
	}
	manda(t, a, "resolver", url.Values{"problema": {solve.Display}})
	pg := resultado(t, a)
	quer(t, "vê e não usa", pg, "O computador vê a outra tela (EPSON PJ, pelo HDMI), mas não a está usando", ">Repetir a tela<", ">Estender a tela<")
	if runtime.GOOS == "windows" {
		quer(t, "o atalho", pg, "Aperte Windows&#43;P e escolha Duplicar")
	}
	manda(t, a, "resolver-agir", url.Values{"acao": {"tela:apagar"}}) // não saiu da conferência
	manda(t, a, "resolver-agir", url.Values{"acao": {"tela:repetir"}})
	if pg := resultado(t, a); !strings.Contains(pg, "A outra tela mostra o mesmo que esta. Conferi de novo:") || !strings.Contains(pg, "As duas telas mostram a mesma imagem") || strings.Contains(pg, ">Repetir a tela<") {
		t.Error("repetida")
	}
	manda(t, a, "resolver-agir", url.Values{"acao": {"tela:estender"}})
	if pg := resultado(t, a); !strings.Contains(pg, "A outra tela agora é uma continuação desta.") || !strings.Contains(pg, "está ligada, como continuação desta") {
		t.Error("estendida")
	}
	erro = errors.New("o Windows não deixou")
	manda(t, a, "resolver-agir", url.Values{"acao": {"tela:repetir"}})
	if pg := resultado(t, a); !strings.Contains(pg, "Não deu para trocar daqui.") {
		t.Error("recusada")
	}
	if !slices.Equal(pos, []string{"repetir", "estender", "repetir"}) {
		t.Errorf("%v", pos)
	}
	if l := actLabel("tela:apagar"); l != "" {
		t.Error(l)
	}
	a.Solve.Screens = func(context.Context) (screens.State, error) { return screens.State{}, screens.ErrUnknown }
	manda(t, a, "resolver", url.Values{"problema": {solve.Display}})
	if pg := resultado(t, a); !strings.Contains(pg, "Não deu para ver as telas deste computador") {
		t.Error("sem leitura")
	}
}

// O que um atalho sem querer ligou: a pessoa vê, desliga com um clique, e a Central confere de novo. Só vale o que saiu
// da conferência.
func TestResolverOTecladoEATela(t *testing.T) {
	for _, sistema := range []string{"windows", "linux", "darwin"} {
		t.Run(sistema, func(t *testing.T) { oTecladoEATela(t, sistema) })
	}
	for _, w := range []string{ease.SlowKeys, ease.Sticky, ease.MouseKeys, ease.Swapped, ease.Magnifier, ease.Reader, ease.Contrast} {
		if actLabel("desligar:"+w) == "" || easeOff[w].done == "" {
			t.Errorf("%s: sem botão", w)
		}
	}
}

func oTecladoEATela(t *testing.T, sistema string) {
	_, a := novoComputador(t)
	a.system = sistema
	br := ease.Layout{ID: "f0110416", Name: "Português (Brasil ABNT2)", Ours: true}
	eua := ease.Layout{ID: "04090409", Name: "Inglês (Estados Unidos)"}
	agora := ease.State{Read: true, On: []string{ease.SlowKeys, ease.Magnifier}, Layout: &eua, Others: []ease.Layout{br}, CanOff: []string{ease.SlowKeys}, CanUse: true, Pages: []string{ease.Magnifier, ease.OnScreen}}
	var fez []string
	erro := error(nil)
	a.Solve.Ease = func(context.Context) ease.State { return agora }
	a.Solve.EaseOff = func(_ context.Context, w string) error {
		fez, agora.On = append(fez, "desliga "+w), []string{ease.Magnifier}
		return erro
	}
	a.Solve.Layout = func(_ context.Context, id string) error {
		fez, agora.Layout, agora.Others = append(fez, "arranjo "+id), &br, []ease.Layout{eua}
		return erro
	}
	a.Solve.EasePage = func(_ context.Context, p string) error { fez = append(fez, "abre "+p); return erro }
	virada := screens.State{Screens: []screens.Screen{{Active: true, Device: "DISPLAY1", Turned: 180}}}
	a.Solve.Screens = func(context.Context) (screens.State, error) { return virada, nil }
	a.Solve.Upright = func(_ context.Context, d string) error {
		if fez = append(fez, "desvira "+d); erro == nil {
			virada.Screens[0].Turned = 0
		}
		return erro
	}
	manda(t, a, "resolver", url.Values{"problema": {solve.Keyboard}})
	pg := resultado(t, a)
	quer(t, "o teclado", pg, "As teclas de filtragem estão ligadas", ">Desligar as teclas de filtragem<", "O teclado está em Inglês (Estados Unidos)", ">Abrir o teclado virtual<", `id="res-tecla"`)
	if strings.Contains(pg, "name=\"res-tecla") || strings.Contains(pg, "Lupa") {
		t.Error("a caixa de experimentar não envia nada, e a Lupa é do outro problema")
	}
	troca := strings.Contains(pg, ">Trocar o teclado<")
	if troca != (sistema != "darwin") { // o Mac daqui costuma vir com o americano
		t.Errorf("trocar o teclado: %v", troca)
	}
	for _, x := range []string{"desligar:lupa", "configurar:calc.exe", "arranjo:deadbeef", "desvirar:DISPLAY1"} { // não saíram desta conferência
		manda(t, a, "resolver-agir", url.Values{"acao": {x}})
	}
	manda(t, a, "resolver-agir", url.Values{"acao": {"desligar:filtragem"}})
	if pg := resultado(t, a); !strings.Contains(pg, "As teclas de filtragem foram desligadas. Conferi de novo:") || strings.Contains(pg, "estão ligadas") {
		t.Error("desligada")
	}
	certo := []string{"desliga filtragem", "arranjo f0110416", "abre teclado-virtual", "desvira DISPLAY1", "desvira DISPLAY1"}
	manda(t, a, "resolver-agir", url.Values{"acao": {"arranjo:f0110416"}})
	if troca {
		quer(t, "trocado", resultado(t, a), "O teclado foi trocado. Experimente na caixa abaixo.", "O teclado está em Português (Brasil ABNT2)", "Então troque para Inglês (Estados Unidos).")
	} else {
		certo = slices.Delete(certo, 1, 2)
	}
	manda(t, a, "resolver-agir", url.Values{"acao": {"configurar:teclado-virtual"}})
	quer(t, "teclado virtual", resultado(t, a), "O teclado virtual abriu.")
	manda(t, a, "resolver", url.Values{"problema": {solve.Looks}})
	pg = resultado(t, a)
	quer(t, "a tela", pg, "A tela está de cabeça para baixo", ">Desvirar a tela<", "A Lupa está ligada", ">Abrir as configurações<")
	if strings.Contains(pg, `id="res-tecla"`) {
		t.Error("a caixa é só do teclado")
	}
	erro = errors.New("não deixou")
	manda(t, a, "resolver-agir", url.Values{"acao": {"desvirar:DISPLAY1"}})
	quer(t, "recusada", resultado(t, a), "Não deu para desvirar daqui.", "Paisagem")
	erro = nil
	manda(t, a, "resolver-agir", url.Values{"acao": {"desvirar:DISPLAY1"}})
	if pg := resultado(t, a); !strings.Contains(pg, "A tela foi desvirada. Conferi de novo:") || strings.Contains(pg, "cabeça para baixo") {
		t.Error("desvirada")
	}
	if !slices.Equal(fez, certo) {
		t.Errorf("%q", fez)
	}
}

// A dica que cita outro problema leva a ele num clique; o que pede uma resposta antes, à pergunta.
func TestResolverDicaQueLevaAOutro(t *testing.T) {
	_, a := novoComputador(t)
	manda(t, a, "resolver", url.Values{"problema": {solve.Slow}})
	quer(t, "as dicas", resultado(t, a), `<button type="submit" name="problema" value="programa">Um programa fecha sozinho ou não abre</button>`, `aba=resolver&amp;problema=site">Um site ou sistema não abre</a>`)
}

// O botão que leva à aba certa só aparece quando ela existe para a pessoa.
func TestResolverLevaAAba(t *testing.T) {
	c, a := novoComputador(t)
	sim := true
	c.fila.Printers[0].Default = false // nenhuma é a padrão
	c.quedas = []protocol.DiagCrash{{Kind: protocol.DiagCrashApp, Name: "soffice.bin", Count: 2, Last: time.Now().Add(-time.Hour)}}
	abre := func(problema string) string {
		manda(t, a, "resolver", url.Values{"problema": {problema}})
		return resultado(t, a)
	}
	nenhuma := func(quando string) {
		t.Helper()
		for _, x := range []string{">Ver as impressoras<", ">Ver a atualização<", ">Escolher a hora<", ">Liberar espaço</a>"} {
			for _, p := range []string{solve.Printer, solve.Program, solve.Slow} {
				if strings.Contains(abre(p), x) {
					t.Errorf("%s: %s em %s", quando, x, p)
				}
			}
		}
	}
	nenhuma("sem as abas")
	c.loja.Reboot = &protocol.SelfServiceRebootState{Pending: &sim} // pendente, mas a TI não deixa a pessoa escolher
	nenhuma("reinício só pela TI")
	c.loja.Reboot.Allowed = true
	c.loja.Printers, a.Printers = 3, &impressorasFalsas{}
	c.loja.Items = []protocol.SelfServiceItem{{App: "libreoffice", Name: "LibreOffice", Action: protocol.SelfServiceUpdate}}
	quer(t, "a impressora", abre(solve.Printer), `aba=impressoras">Ver as impressoras</a>`)
	quer(t, "o programa", abre(solve.Program), `aba=atualizacoes">Ver a atualização</a>`, `aba=reinicio">Escolher a hora</a>`)
}

func TestResolverOPenDrive(t *testing.T) {
	_, a := novoComputador(t)
	agora := pendrive.State{Read: true, Drives: []pendrive.Drive{{Name: "Kingston <1>", At: "/media/ana/PEN"}}}
	a.Solve.Sticks = func(context.Context) pendrive.State { return agora }
	var mostrou []string
	a.Solve.ShowFile = func(_ context.Context, p string) error { mostrou = append(mostrou, p); return nil }
	manda(t, a, "resolver", url.Values{"problema": {solve.Stick}})
	quer(t, "aberto", resultado(t, a), "Kingston &lt;1&gt; está em /media/ana/PEN", ">Abrir a pasta<")
	manda(t, a, "resolver-agir", url.Values{"acao": {"mostrar:/etc/."}})
	manda(t, a, "resolver-agir", url.Values{"acao": {"mostrar:/media/ana/PEN"}, "x": {"1"}})
	if runtime.GOOS != "windows" {
		manda(t, a, "resolver-agir", url.Values{"acao": {"mostrar:/media/ana/PEN/."}})
	}
	if len(mostrou) != 1 || !strings.HasPrefix(mostrou[0], "/media/ana/PEN") {
		t.Errorf("só o que saiu da conferência: %q", mostrou)
	}
	agora.Blocked = true
	manda(t, a, "resolver", url.Values{"problema": {solve.Stick}})
	quer(t, "bloqueado", resultado(t, a), "A TI não permite pen drive neste computador", "Não é defeito.")
}

// Quem está com o arquivo: sem perguntar nada, dos últimos que a pessoa abriu. O marcado como somente leitura abre a pasta.
func TestResolverOArquivoEmUso(t *testing.T) {
	_, a := novoComputador(t)
	var mostrou []string
	a.Solve.ShowFile = func(_ context.Context, p string) error { mostrou = append(mostrou, p); return nil }
	a.Solve.InUse = func(context.Context, time.Time) ([]inuse.File, bool) {
		return []inuse.File{{Path: `\\arquivos.exemplo.local\setor\Plantão <1>.xlsx`, Locked: true, Mark: &inuse.Mark{Name: "Ana <b>", Account: `EXEMPLO\ana.souza`}}, {Path: `C:\x\marcado.docx`, ReadOnly: true}}, true
	}
	manda(t, a, "resolver", url.Values{"problema": {solve.Busy}})
	pg := resultado(t, a)
	quer(t, "em uso", pg, `Plantão &lt;1&gt;.xlsx está com Ana &lt;b&gt; (EXEMPLO\ana.souza)`, "marcado.docx está marcado como somente leitura", ">Abrir a pasta<")
	manda(t, a, "resolver-agir", url.Values{"acao": {`mostrar:C:\x\outro.docx`}}) // não saiu da conferência
	manda(t, a, "resolver-agir", url.Values{"acao": {`mostrar:C:\x\marcado.docx`}})
	if !slices.Equal(mostrou, []string{`C:\x\marcado.docx`}) {
		t.Errorf("%q", mostrou)
	}
	a.Solve.InUse = nil
	manda(t, a, "resolver", url.Values{"problema": {solve.Busy}})
	quer(t, "sem leitura", resultado(t, a), "não vê os arquivos que você abriu")
}

// O arquivo: a pessoa escreve um pedaço do nome (ou nada), vê onde ele está e abre a pasta. Só se abre o que saiu da
// lista, e o chamado não leva o nome dos arquivos dela.
func TestResolverOArquivo(t *testing.T) {
	c, a := novoComputador(t)
	c.loja.Desk = &protocol.ServiceDesk{Name: "Portal da TI", URL: "https://chamados.exemplo.local/novo?d={resumo}"}
	procurou, mostrou, erro := []string{}, []string{}, error(nil)
	a.Solve.Files = func(_ context.Context, words string, _ time.Time) lostfile.Result {
		procurou = append(procurou, words)
		return lostfile.Result{TrashOK: true, OpenedOK: true, Searched: words != "", Files: []lostfile.File{
			{Kind: lostfile.Trash, Name: "Ata <b>.docx", Folder: "Documentos", At: a.now()},
			{Kind: lostfile.Opened, Name: "Relatório secreto.docx", Folder: "Documentos › 2026", Path: `C:\Users\ana\Documents\2026\Relatório "x" & y.docx`, At: a.now()}}}
	}
	a.Solve.ShowFile = func(_ context.Context, p string) error { mostrou = append(mostrou, p); return erro }
	a.Solve.ShowTrash = func(context.Context) error { mostrou = append(mostrou, "lixeira"); return erro }
	// O cartão leva à pergunta; em branco também vale.
	if pg := get(a, a.base()+"?aba=resolver").Body.String(); !strings.Contains(pg, "Não acho um arquivo") || !strings.Contains(pg, "problema=arquivo") {
		t.Error("o cartão")
	}
	if pg := get(a, a.base()+"?aba=resolver&problema=arquivo").Body.String(); !strings.Contains(pg, "Um pedaço do nome, se você lembra") || strings.Contains(pg, "required") {
		t.Error("a pergunta")
	}
	manda(t, a, "resolver", url.Values{"problema": {solve.File}, "endereco": {"  relatório\n  de   maio " + strings.Repeat("x", 300)}, "sistema": {"Processo"}})
	pg := resultado(t, a)
	for _, x := range []string{"Achei 2 arquivos", "<h2>Na Lixeira</h2>", "Ata &lt;b&gt;.docx", "Relatório secreto.docx", "Documentos › 2026 · aberto hoje às", ">Abrir a pasta<", ">Abrir a Lixeira<", "Não é nenhum destes?", "Abrir o Portal da TI"} {
		if !strings.Contains(pg, x) {
			t.Errorf("falta %q", x)
		}
	}
	if len(procurou) != 1 || !strings.HasPrefix(procurou[0], "relatório de maio xxx") || len([]rune(procurou[0])) > maxFileWords {
		t.Errorf("procurou %q", procurou)
	}
	i := strings.Index(pg, "Não resolveu?")
	if i < 0 || strings.Contains(pg[i:], "secreto") || strings.Contains(pg[i:], "Ata") || !strings.Contains(pg[i:], "1 na Lixeira, 1 aberto há pouco") {
		t.Error("o chamado")
	}
	// Os botões: só o que está na lista.
	const este = `mostrar:C:\Users\ana\Documents\2026\Relatório "x" & y.docx`
	manda(t, a, "resolver-agir", url.Values{"acao": {este}})
	if pg := resultado(t, a); !strings.Contains(pg, "Abriu em outra janela.") || !strings.Contains(pg, "Relatório secreto.docx") {
		t.Error("abriu")
	}
	manda(t, a, "resolver-agir", url.Values{"acao": {"lixeira"}})
	for _, x := range []string{`mostrar:C:\Windows`, "mostrar:", "lixeira:x", "mostrar"} {
		manda(t, a, "resolver-agir", url.Values{"acao": {x}})
	}
	if q := []string{strings.TrimPrefix(este, "mostrar:"), "lixeira"}; !slices.Equal(mostrou, q) {
		t.Errorf("mostrou %q", mostrou)
	}
	erro = errors.New("não abriu")
	resultado(t, a)
	manda(t, a, "resolver-agir", url.Values{"acao": {este}})
	if pg := resultado(t, a); !strings.Contains(pg, "Não deu para abrir daqui.") {
		t.Error("não abriu")
	}
	if len(procurou) != 1 {
		t.Errorf("abrir a pasta não procura de novo: %d", len(procurou))
	}
	// Em branco, e num computador que não sabe abrir.
	a.Solve.ShowFile, a.Solve.ShowTrash = nil, nil
	manda(t, a, "resolver", url.Values{"problema": {solve.File}})
	if pg := resultado(t, a); !strings.Contains(pg, "O que você abriu, apagou ou deixou sem salvar há pouco") || strings.Contains(pg, ">Abrir a pasta<") || strings.Contains(pg, ">Abrir a Lixeira<") || procurou[1] != "" {
		t.Error("em branco")
	}
}

// A VPN: cada servidor é conferido uma vez, os do programa ligado não são; a lista de sistemas da TI diz se está fora
// para todos e empresta o endereço quando o programa não o mostra.
func TestResolverAVPN(t *testing.T) {
	c, a := novoComputador(t)
	c.rede.Server = &protocol.DiagServer{Error: "sem resposta"}
	var mu sync.Mutex
	var foram []string
	vpns, erro := []vpn.VPN{}, error(nil)
	a.Solve.VPNs = func(context.Context) ([]vpn.VPN, error) { return vpns, erro }
	a.Solve.ReachVPN = func(_ context.Context, at vpn.Server) uptime.Result {
		mu.Lock()
		defer mu.Unlock()
		foram = append(foram, at.String())
		return uptime.Result{Up: true}
	}
	ver := func() string {
		t.Helper()
		foram = nil
		manda(t, a, "resolver", url.Values{"problema": {solve.VPN}})
		pg := resultado(t, a)
		slices.Sort(foram)
		return pg
	}
	sede := vpn.Server{Host: "vpn.exemplo.org", Port: 443}
	vpns = []vpn.VPN{{Client: "Windows", Name: "Sede", Servers: []vpn.Server{{Host: "vpn.exemplo.org"}}, Last: &vpn.Failure{At: a.now().Add(-time.Hour), Code: 691}},
		{Client: "FortiClient", Name: "Um", Servers: []vpn.Server{sede}}, {Client: "FortiClient", Name: "Dois", Servers: []vpn.Server{sede}}, {Client: "OpenVPN", Name: "Tres", Servers: []vpn.Server{sede, {Host: "b.exemplo.org", Port: 1194}}}}
	pg := ver()
	for _, x := range []string{"A VPN não conecta", "parou no erro 691", "não aceitou o usuário ou a senha", "O servidor da VPN responde a este computador (vpn.exemplo.org)", "(b.exemplo.org)"} {
		if !strings.Contains(pg, x) {
			t.Errorf("falta %q", x)
		}
	}
	if q := []string{"b.exemplo.org:1194", "vpn.exemplo.org", "vpn.exemplo.org:443"}; !slices.Equal(foram, q) {
		t.Errorf("conferiu %v", foram)
	}
	vpns = []vpn.VPN{{Client: "FortiClient", Name: "Um", Servers: []vpn.Server{sede}, Up: true}}
	if pg := ver(); !strings.Contains(pg, "A VPN está ligada, mas o servidor da TI não responde por ela") || len(foram) != 0 {
		t.Errorf("ligada: %v", foram)
	}
	// O programa desconhecido, com a VPN na lista de sistemas da TI.
	vpns, erro = nil, vpn.ErrUnknown
	c.loja.Systems = []protocol.SelfServiceSystem{{Name: "Processo", Site: "processo.exemplo.org"}, {Name: "VPN do teletrabalho", Site: "https://acesso.exemplo.org/", State: protocol.SystemUp}}
	var abriu []string
	c.site = func(at uptime.Address) (uptime.Result, bool) {
		abriu = append(abriu, at.String())
		return uptime.Result{Step: uptime.StepConnect, Reason: "não respondeu"}, false
	}
	if pg := ver(); !strings.Contains(pg, "O servidor da VPN (acesso.exemplo.org) não respondeu") || strings.Contains(pg, "não dá para conferir a VPN") || !slices.Equal(abriu, []string{"https://acesso.exemplo.org/"}) {
		t.Errorf("pela lista: %v", abriu)
	}
	c.loja.Systems[1].State, c.loja.Systems[1].Site = protocol.SystemDown, ""
	if pg := ver(); !strings.Contains(pg, "A VPN está fora do ar, para todo mundo") {
		t.Error("fora do ar")
	}
	c.loja.Systems[1].Maint = &protocol.SystemMaintenance{Until: time.Now().Add(time.Hour), Now: true}
	if pg := ver(); !strings.Contains(pg, "A VPN está em manutenção programada até ") {
		t.Error("em manutenção")
	}
	c.loja.Systems = nil
	if pg := ver(); !strings.Contains(pg, "não dá para conferir a VPN") {
		t.Error("sem leitura")
	}
	if s := a.vpnError(4242); s != "Leve o número no chamado." {
		t.Error(s)
	}
}

func TestResolverAPastaDesligada(t *testing.T) {
	c, a := novoComputador(t)
	c.pastas = []netshare.Own{{DiagShare: protocol.DiagShare{Drive: "M:", Path: `\\arq01\dados`}, Off: true}}
	manda(t, a, "resolver", url.Values{"problema": {"pasta"}})
	quer(t, "desligada", resultado(t, a), "está desligada, mas a pasta responde", `name="letra" value="M:">Ligar de novo`)
	ligou := ""
	c.religa = func(d string) error { ligou = d; return errors.New("acesso negado") }
	manda(t, a, "resolver-religar", url.Values{"letra": {"P:"}})
	if ligou != "" {
		t.Error("só a letra que a tela ofereceu")
	}
	manda(t, a, "resolver-religar", url.Values{"letra": {"M:"}})
	quer(t, "não ligou", resultado(t, a), "O Windows não ligou a M: de novo: acesso negado.")
	c.religa = func(d string) error { ligou = d; c.pastas[0].Off = false; return nil }
	manda(t, a, "resolver-religar", url.Values{"letra": {"M:"}})
	quer(t, "ligou", resultado(t, a), "A M: foi ligada de novo.", "As suas pastas de rede abrem")
}

// A busca é nas palavras da pessoa, e fica no computador.
func TestResolverPelasPalavras(t *testing.T) {
	c, a := novoComputador(t)
	c.loja.Systems = []protocol.SelfServiceSystem{{Name: "Ponto eletrônico", State: protocol.SystemUp}}
	busca := func(v string) string { return get(a, a.base()+"?aba=resolver&busca="+url.QueryEscape(v)).Body.String() }
	pg := busca("a impressora parou")
	quer(t, "impressora", pg, "A impressora não imprime")
	if strings.Contains(pg, "Minha senha") || strings.Contains(pg, "Ponto") {
		t.Error("só o que combina")
	}
	quer(t, "sistema", busca("ponto eletronico"), "Ponto eletrônico")
	quer(t, "nada", busca("<xyz>"), "Nada com “&lt;xyz&gt;”")
}

// Com os pedidos do patchd ligados, o pedido já sai escrito, no assunto certo.
func TestResolverLevaAoPedidoDeAjuda(t *testing.T) {
	c, a := novoComputador(t)
	c.loja.Help = &protocol.SelfServiceHelpState{Fixes: []protocol.SelfServiceFixOption{{ID: "impressao", Label: "x"}}}
	c.fila.Jobs, c.fila.OldestMinutes = 2, 30
	manda(t, a, "resolver", url.Values{"problema": {"impressora"}})
	quer(t, "o servidor anterior manda as correções só com os pedidos", resultado(t, a), "Resolver agora", "&amp;de=resolver#pedir")
	pg := get(a, a.base()+"?aba=ajuda&de=resolver").Body.String()
	quer(t, "escrito", pg, `value="impressora" selected`, "2 documentos na fila")
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); strings.Contains(pg, "2 documentos") {
		t.Error("quem abre a aba direto começa do zero")
	}
}

// Uma leitura com defeito não derruba a Central, e nada do que veio de fora entra.
func TestResolverRecusasEDefeitos(t *testing.T) {
	c, a := novoComputador(t)
	a.Solve.Diagnose = func(context.Context, ...string) protocol.Diagnosis { panic("defeito") }
	manda(t, a, "resolver", url.Values{"problema": {"programa"}})
	quer(t, "defeito", resultado(t, a), "Não deu para conferir agora")
	if w := manda(t, a, "resolver", url.Values{"problema": {"formatar"}}); w.Code != http.StatusBadRequest {
		t.Errorf("problema inventado: %d", w.Code)
	}
	for _, sub := range []string{"resolver", "resolver-corrigir", "resolver-religar"} {
		r := httptest.NewRequest("POST", a.base()+sub, strings.NewReader("problema=senha&correcao=dns&letra=M:"))
		r.Host = a.Addr
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "https://golpe.exemplo.org")
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s de outra página: %d", sub, w.Code)
		}
	}
	if c.vezes(localapi.OpHelpFix) != 0 {
		t.Error("nenhuma correção foi pedida")
	}
	_, b := novoComputador(t) // sem ter conferido nada, não há o que corrigir nem religar
	b.Solve.Reconnect = func(string) error { t.Error("religou"); return nil }
	manda(t, b, "resolver-corrigir", url.Values{"correcao": {"dns"}})
	manda(t, b, "resolver-religar", url.Values{"letra": {"M:"}})
}

// As leituras de verdade deste computador não travam nem quebram, qualquer que seja ele.
func TestLeituraDeVerdade(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("oi")) }))
	defer srv.Close()
	x := SystemSolveTools()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	at, err := uptime.Typed(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if r, hidden := x.Check(ctx, at[0]); !hidden && (!r.Up || r.Code != 200) {
		t.Errorf("%+v", r)
	}
	d := x.Diagnose(ctx, protocol.DiagBlockPrinting)
	if d.Network != nil || d.Processes != nil {
		t.Errorf("só o que se pediu: %+v", d)
	}
	if _, err := x.Shares(ctx); err != nil {
		t.Errorf("pastas: %v", err)
	}
	if _, err := x.Readers(); err != nil && !errors.Is(err, smartcard.ErrUnsupported) {
		t.Errorf("leitoras: %v", err)
	}
	if x.Reach(ctx, "nao-existe.exemplo.invalid") {
		t.Error("servidor que não existe")
	}
}

// Cada problema, do botão ao resultado, com as leituras de verdade deste computador: nenhuma quebra, nem deixa a
// pessoa sem resposta.
func TestCadaProblemaDeVerdade(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("oi")) }))
	defer srv.Close()
	for _, x := range solve.Symptoms {
		t.Run(x.ID, func(t *testing.T) {
			t.Parallel()
			_, a := novoComputador(t)
			a.Solve = SystemSolveTools()
			manda(t, a, "resolver", url.Values{"problema": {x.ID}, "endereco": {srv.URL}})
			for end := time.Now().Add(solveLimit + 10*time.Second); ; time.Sleep(50 * time.Millisecond) {
				a.mu.Lock()
				r, run := a.solving.report, a.solving.running
				a.mu.Unlock()
				if !run && r != nil {
					t.Logf("%s (%s)\n%s", r.Head, r.State, r.Text(time.UTC))
					if r.Head == "" || r.Head == "Não deu para conferir agora" || !strings.Contains(r.Text(time.UTC), ":\n- [") {
						t.Errorf("%+v", r)
					}
					break
				}
				if time.Now().After(end) {
					t.Fatal("não terminou")
				}
			}
			if w := get(a, a.base()+"?aba=resolver&ver=resultado"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "O que foi conferido") && !strings.Contains(w.Body.String(), `role="status"`) {
				t.Errorf("a página: %d", w.Code)
			}
		})
	}
}

// A mensagem de erro colada na busca: o que quer dizer, o que a pessoa pode fazer, a correção que a TI liberou, e
// o chamado já com a mensagem.
func TestResolverUmCodigoDeErro(t *testing.T) {
	c, a := novoComputador(t)
	busca := func(v string) string {
		return get(a, a.base()+"?aba=resolver&busca="+url.QueryEscape(v)).Body.String()
	}
	quer(t, "sem o ITSM", busca("0x80070005"), "A conta não tem permissão para fazer isso.", "<code>0x80070005</code> · Windows", "Fale com a equipe de TI")
	c.loja.Desk = &protocol.ServiceDesk{Name: "Portal da TI", URL: "https://chamados.exemplo.local/novo?d=", Fill: "https://chamados.exemplo.local/novo?d={resumo}", Facts: []protocol.DeskFact{{Label: "Computador", Value: "SALA-1"}}}
	pg := busca("O site <disse> ERR_CERT_DATE_INVALID")
	quer(t, "o certificado", pg, "O certificado do site venceu", "Confira a data e a hora do computador.", "já abre com a mensagem de erro",
		"Erro na tela: O site &lt;disse&gt; ERR_CERT_DATE_INVALID", "Computador: SALA-1", url.QueryEscape("ERR_CERT_DATE_INVALID"))
	if strings.Contains(pg, "Resolver agora") || strings.Contains(pg, "Nada com") {
		t.Error("a TI não liberou correção nenhuma, e houve resposta")
	}
	// Liberada, o botão corrige e conta no chamado.
	c.loja.Fixes = []protocol.SelfServiceFixOption{{ID: "relogio", Label: "Acertar o relógio"}}
	c.corrige = func(c *computador, fix string) localapi.Response {
		c.loja.Fixing = &protocol.SelfServiceFixing{JobID: 7, Label: "Acertar o relógio", State: protocol.SelfFixDone, Text: "O relógio foi acertado."}
		return localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceFixAsked, JobID: 7}}
	}
	quer(t, "o botão", busca("ERR_CERT_DATE_INVALID"), `name="erro" value="ERR_CERT_DATE_INVALID"`, `name="correcao" value="relogio"`)
	w := manda(t, a, "resolver-corrigir", url.Values{"correcao": {"relogio"}, "erro": {"ERR_CERT_DATE_INVALID"}})
	if l := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.HasSuffix(l, "?aba=resolver&busca=ERR_CERT_DATE_INVALID") {
		t.Fatalf("%d %s", w.Code, l)
	}
	quer(t, "corrigido", get(a, w.Header().Get("Location")).Body.String(), "O relógio foi acertado. Tente de novo o que você estava fazendo.", "Já tentado: ", "(feito às ")
	// Outra mensagem começa do zero.
	if pg := busca("0x80070005"); strings.Contains(pg, "Já tentado") {
		t.Error("o que se tentou era da outra mensagem")
	}
	// Uma conferência depois: o chamado leva as duas coisas.
	manda(t, a, "resolver", url.Values{"problema": {"impressora"}})
	quer(t, "junto com a conferência", resultado(t, a), "o que foi conferido aqui", "Erro na tela: 0x80070005")
	// Passadas duas horas, a mensagem não é mais a história de agora.
	a.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	if text, _ := a.solveText(); text != "" {
		t.Errorf("velho: %q", text)
	}
}

// O que o dicionário não tem, o próprio Windows explica; o que ele também não sabe, fica dito.
func TestResolverUmCodigoDesconhecido(t *testing.T) {
	_, a := novoComputador(t)
	busca := func(v string) string {
		return get(a, a.base()+"?aba=resolver&busca="+url.QueryEscape(v)).Body.String()
	}
	quer(t, "sem o Windows", busca("0x8007FFFE"), "É o erro nº 65534 do Windows. Não está no dicionário.", "leve o código no chamado")
	a.Solve.Message = func(v uint32) string {
		if v == 0x8007FFFE {
			return "O <recurso> não existe."
		}
		return ""
	}
	quer(t, "o Windows sabe", busca("0x8007FFFE"), "O Windows diz: “O &lt;recurso&gt; não existe.”")
	quer(t, "não sabe", busca("0x8007FFFD"), "É o erro nº 65533 do Windows.")
	quer(t, "conhecido", busca("0x80070005"), "A conta não tem permissão")
	if pg := busca("o wi-fi cai 2 vezes por dia"); strings.Contains(pg, "O que quer dizer") {
		t.Error("um número qualquer não é um código")
	}
}

// O programa travado: só se encerra depois da pergunta, e só o que a conferência achou.
func TestResolverUmProgramaTravado(t *testing.T) {
	c, a := novoComputador(t)
	c.loja.Desk = &protocol.ServiceDesk{Name: "Portal da TI", URL: "https://chamados.exemplo.local/novo"}
	abertos := []deskapps.App{{Exe: "EXCEL.EXE", Title: "Folha", Hung: true}}
	var fez []string
	a.Solve.Open = func() ([]deskapps.App, error) { return abertos, nil }
	a.Solve.Programs = func(context.Context) ([]diag.Program, error) {
		return []diag.Program{{Name: "EXCEL.EXE", Memory: 900 << 20, Count: 1, Mine: true}, {Name: "cad.exe", CPU: 80, Memory: 800 << 20, Count: 1, Mine: true}}, nil
	}
	resposta := error(nil)
	a.Solve.Kill = func(_ context.Context, exe string) error {
		fez = append(fez, "encerrar "+exe)
		abertos = nil
		return resposta
	}
	a.Solve.Close = func(_ context.Context, exe string) error { fez = append(fez, "fechar "+exe); return resposta }
	a.Solve.Diagnose = func(_ context.Context, b ...string) protocol.Diagnosis {
		boot := time.Now().Add(-10*24*time.Hour - time.Minute)
		return protocol.Diagnosis{Load: &protocol.DiagLoad{CPU: 90, Memory: 50}, BootAt: &boot, Done: map[string]bool{b[0]: true}}
	}
	manda(t, a, "resolver", url.Values{"problema": {"lento"}})
	pg := resultado(t, a)
	quer(t, "travado", pg, "Excel parou de responder", "Fechar Excel…", "confirmar=encerrar%3AEXCEL.EXE", "cad está usando 80% do processador")
	if strings.Contains(pg, "há 10 dias sem reiniciar") != (runtime.GOOS != "linux") {
		t.Error("o tempo ligado: no Linux não explica a lentidão")
	}
	if strings.Contains(pg, `value="encerrar:`) {
		t.Error("encerrar pede a pergunta antes")
	}
	quer(t, "a pergunta", get(a, a.base()+"?aba=resolver&ver=resultado&confirmar=encerrar%3AEXCEL.EXE").Body.String(), "Fechar Excel à força?", `value="encerrar:EXCEL.EXE">Fechar mesmo assim`, "Esperar mais")
	// O que não saiu da conferência não se faz.
	for _, act := range []string{"encerrar:winword.exe", "encerrar:cad.exe", "fechar:EXCEL.EXE", "ligar:som", "abrir:som", "", ":", "formatar:c"} {
		manda(t, a, "resolver-agir", url.Values{"acao": {act}})
		if pg := get(a, a.base()+"?aba=resolver&ver=resultado&confirmar="+url.QueryEscape(act)).Body.String(); strings.Contains(pg, "à força?") {
			t.Errorf("perguntou sobre %q", act)
		}
	}
	if len(fez) != 0 {
		t.Fatalf("fez o que não ofereceu: %v", fez)
	}
	manda(t, a, "resolver-agir", url.Values{"acao": {"encerrar:EXCEL.EXE"}})
	quer(t, "encerrado", resultado(t, a), "Excel foi fechado. Conferi de novo", "Já tentado: Fechar Excel (feito às ")
	if !slices.Equal(fez, []string{"encerrar EXCEL.EXE"}) {
		t.Errorf("%v", fez)
	}
	// Fechar com jeito: o programa pode perguntar se é para salvar, e isso é dito.
	abertos = []deskapps.App{{Exe: "cad.exe", Title: "Planta"}}
	manda(t, a, "resolver", url.Values{"problema": {"lento"}})
	quer(t, "o botão", resultado(t, a), `name="acao" value="fechar:cad.exe">Fechar cad<`)
	for quando, tem := range map[error]string{deskapps.ErrStillOpen: "pode estar perguntando se é para salvar", deskapps.ErrElevated: "aberto como administrador", errors.New("<defeito>"): "Não deu certo: &lt;defeito&gt;."} {
		resposta = quando
		manda(t, a, "resolver-agir", url.Values{"acao": {"fechar:cad.exe"}})
		quer(t, quando.Error(), resultado(t, a), tem)
	}
	for quando, tem := range map[error]string{deskapps.ErrNotOpen: "cad já estava fechado.", deskapps.ErrAnswered: "voltou a responder"} {
		resposta = quando
		manda(t, a, "resolver-agir", url.Values{"acao": {"fechar:cad.exe"}})
		quer(t, quando.Error(), resultado(t, a), tem, "Conferi de novo")
	}
}

// O microfone mudo volta com um clique; a tela das configurações é a do sistema.
func TestResolverOSom(t *testing.T) {
	_, a := novoComputador(t)
	s := sound.State{OutRead: true, MicRead: true, CamRead: true, Settings: true, Out: &sound.Device{Name: "Monitor <LG>", Volume: 50}, Others: []string{"Fone"}, Mic: &sound.Device{Name: "Mic", Muted: true, Volume: 80}}
	a.Solve.Sound = func(context.Context) sound.State { return s }
	quer(t, "a escolha", get(a, a.base()+"?aba=resolver").Body.String(), "Não ouço nada, ou ninguém me ouve", "A câmera não aparece", "O computador está lento, ou travou")
	manda(t, a, "resolver", url.Values{"problema": {"som"}})
	pg := resultado(t, a)
	quer(t, "mudo", pg, "O microfone está desligado no computador", "Monitor &lt;LG&gt;, a 50%")
	if strings.Contains(pg, `name="acao"`) {
		t.Error("sem as ações neste computador, sem os botões")
	}
	ligou, abriu := "", ""
	a.Solve.Unmute = func(_ context.Context, lado string) error {
		ligou = lado
		s.Mic = &sound.Device{Name: "Mic", Volume: 80}
		return nil
	}
	a.Solve.Settings = func(_ context.Context, lado string) error { abriu = lado; return nil }
	quer(t, "os botões", resultado(t, a), `value="ligar:microfone">Ligar o microfone`, `value="abrir:som">Escolher a saída`)
	manda(t, a, "resolver-agir", url.Values{"acao": {"ligar:microfone"}})
	quer(t, "ligado", resultado(t, a), "O microfone foi ligado. Conferi de novo", "em ordem neste computador")
	manda(t, a, "resolver-agir", url.Values{"acao": {"abrir:som"}})
	quer(t, "aberto", resultado(t, a), "As configurações abriram numa janela do sistema")
	if ligou != "microfone" || abriu != "som" {
		t.Errorf("%q %q", ligou, abriu)
	}
	manda(t, a, "resolver", url.Values{"problema": {"camera"}})
	quer(t, "câmera", resultado(t, a), "não acha nenhuma câmera")
}
