package userapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/smartcard"
	"github.com/tasantiago/patchd/internal/uptime"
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
