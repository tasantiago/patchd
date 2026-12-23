package userapp

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/solve"
	"github.com/tasantiago/patchd/internal/uptime"
)

// caido é o computador que não fala com o servidor: o agente responde, e a loja não vem.
type caido struct {
	*computador
	loja error // nil: o servidor não respondeu; senão, nem o agente
	off  bool
	mudo bool // aceita a conexão e não diz nada
}

func (c *caido) call(ctx context.Context, r localapi.Request) (localapi.Response, error) {
	switch {
	case r.Op != localapi.OpCatalog && r.Op != localapi.OpGuides && c.loja == nil:
		return c.computador.call(ctx, r)
	case r.Op != localapi.OpCatalog && r.Op != localapi.OpGuides:
		return localapi.Response{}, c.loja
	}
	c.mu.Lock()
	c.pediu = append(c.pediu, r.Op)
	c.mu.Unlock()
	if c.off {
		return localapi.Response{Code: localapi.CodeOff, Error: "desligado"}, nil
	}
	if c.mudo {
		<-ctx.Done()
		return localapi.Response{}, fmt.Errorf("o agente não respondeu a tempo: %w", ctx.Err())
	}
	return localapi.Response{Code: localapi.CodeUnavailable, Error: "o servidor não respondeu"}, c.loja
}

// comLoja: um computador que já falou com o servidor, com tudo o que a loja traz.
func comLoja(t *testing.T) (*computador, *App) {
	t.Helper()
	c, a := novoComputador(t)
	desde := time.Now().Add(-time.Hour)
	a.Memory = filepath.Join(t.TempDir(), "patchd")
	c.loja = protocol.SelfServiceCatalog{MyComputer: protocol.MyComputerOn, AppName: "Central da Casa", Brand: "Casa Exemplo", Guides: 3, Printers: 2, Changes: true, Phone: "ramal 1234, das 8h às 18h",
		Fixes:   []protocol.SelfServiceFixOption{{ID: "dns", Label: "Limpar"}},
		Notices: []protocol.SelfServiceNotice{{ID: 1, Text: "Aviso reservado"}},
		Desk:    &protocol.ServiceDesk{Name: "Portal da TI", URL: "https://chamados.exemplo.local/novo", Facts: []protocol.DeskFact{{Label: "Computador", Value: "SALA-1"}}},
		Systems: []protocol.SelfServiceSystem{{Name: "Processo", State: protocol.SystemDown, Since: &desde, Hint: "Use o papel.", Site: "https://processo.exemplo.local"}}}
	if pg := get(a, a.base()+"?aba=resolver").Body.String(); !strings.Contains(pg, "O que não está funcionando?") || strings.Contains(pg, "sem-ti") {
		t.Fatal("com o servidor")
	}
	return c, a
}

// derruba tira o servidor do ar.
func derruba(c *computador, a *App) *caido {
	x := &caido{computador: c}
	c.rede = protocol.MyNetwork{Network: &protocol.DiagNetwork{Gateway: "192.0.2.1", Internet: protocol.DiagInternetPortal}, Server: &protocol.DiagServer{Error: "sem resposta"}}
	a.Call = x.call
	return x
}

func confereSemServidor(t *testing.T, c *computador, a *App) {
	t.Helper()
	antes := c.vezes(localapi.OpCatalog)
	pg := get(a, a.base()).Body.String() // o atalho e o ícone, sem dizer a aba
	quer(t, "abre no que funciona", pg, "não está falando com o servidor da TI", "O que não está funcionando?", "Estou sem internet, ou ela cai", "<title>Resolver um problema · Central da Casa", "Casa Exemplo", "de=novo")
	for _, x := range []string{"Aviso reservado", "Liberar espaço</a>", "aba=sistemas"} {
		if strings.Contains(pg, x) {
			t.Errorf("não funciona sem o servidor: %q", x)
		}
	}
	manda(t, a, "resolver", url.Values{"problema": {solve.Internet}})
	pg = resultado(t, a)
	quer(t, "o hotel", pg, "Esta rede pede uma confirmação", "não está falando com o servidor da TI", "Se ele não abrir, por falta de rede, ligue para a equipe de TI (<b>ramal 1234, das 8h às 18h</b>) e conte o que esta página diz.",
		"Computador: SALA-1", "[problema] Esta rede pede uma confirmação")
	if n := c.vezes(localapi.OpCatalog) - antes; n != 1 {
		t.Errorf("perguntou %d vezes a um servidor que não responde", n)
	}
	pg = get(a, a.base()+"?aba=loja").Body.String()
	quer(t, "as outras abas", pg, "O servidor de atualizações não respondeu", ">Conferir este computador</a>")
	if strings.Contains(pg, "O que não está funcionando?") {
		t.Error("a loja mostra o erro")
	}
	// Um sistema da lista: o nome continua lá; que ele estava fora, não se diz, porque é de antes.
	quer(t, "os sistemas", get(a, a.base()+"?aba=resolver&problema=site").Body.String(), ">Processo</button>")
	c.site = func(uptime.Address) (uptime.Result, bool) { return uptime.Result{Step: uptime.StepName}, false }
	c.rede.Network.Internet = protocol.DiagInternetOK
	manda(t, a, "resolver", url.Values{"problema": {solve.Site}, "sistema": {"Processo"}})
	pg = resultado(t, a)
	quer(t, "o sistema", pg, "Este computador não acha o endereço de Processo", "ligue a VPN")
	for _, x := range []string{"fora do ar", "Use o papel", "Resolver agora"} {
		if strings.Contains(pg, x) {
			t.Errorf("sem o servidor, não se sabe: %q", x)
		}
	}
}

func TestCentralSemOServidor(t *testing.T) {
	c, a := comLoja(t)
	x := derruba(c, a)
	confereSemServidor(t, c, a)

	// Ligou o computador já sem a rede: a Central é outra, e a memória é a mesma.
	b := New(x.call)
	b.Addr, b.Loc, b.fixCheck, b.Solve, b.Memory = a.Addr, a.Loc, a.fixCheck, a.Solve, a.Memory
	c.rede.Network.Internet = protocol.DiagInternetPortal
	confereSemServidor(t, c, b)

	// Nem o agente responde: o que é deste computador continua.
	x.loja = errors.New("o canal está fechado")
	b = New(x.call)
	b.Addr, b.Loc, b.fixCheck, b.Solve, b.Memory = a.Addr, a.Loc, a.fixCheck, a.Solve, a.Memory
	quer(t, "sem o agente", get(b, b.base()).Body.String(), "O que não está funcionando?")
	manda(t, b, "resolver", url.Values{"problema": {solve.Printer}})
	quer(t, "a impressora", resultado(t, b), "A sua impressora padrão, Corredor, não avisa de nenhum problema")

	// Aceita a conexão e não responde: a página não espera o minuto inteiro do canal, e não culpa o agente.
	x.loja, x.mudo = nil, true
	b = New(x.call)
	b.Addr, b.Loc, b.fixCheck, b.Solve, b.Memory, b.memory.wait = a.Addr, a.Loc, a.fixCheck, a.Solve, a.Memory, 50*time.Millisecond
	t0 := time.Now()
	quer(t, "mudo", get(b, b.base()).Body.String(), "O que não está funcionando?")
	quer(t, "mudo, na loja", get(b, b.base()+"?aba=loja").Body.String(), "O servidor de atualizações não respondeu")
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("esperou %v", d)
	}

	// O servidor voltou: a rede confere, e a página seguinte já é a de sempre.
	a.Call = c.call
	c.rede = protocol.MyNetwork{Network: &protocol.DiagNetwork{Gateway: "192.0.2.1"}, Server: &protocol.DiagServer{OK: true}}
	a.lose()
	quer(t, "ainda não perguntou", get(a, a.base()+"?aba=resolver").Body.String(), "sem-ti")
	if pg := get(a, a.base()+"?aba=resolver&de=novo").Body.String(); strings.Contains(pg, "sem-ti") {
		t.Error("o botão Atualizar pergunta na hora")
	}
	a.lose()
	manda(t, a, "resolver", url.Values{"problema": {solve.Internet}})
	if pg := resultado(t, a); strings.Contains(pg, "sem-ti") || !strings.Contains(pg, "A rede deste computador está funcionando") {
		t.Error("a conferência viu o servidor responder")
	}
}

// O telefone só aparece quando o jeito é ligar: com o sistema de chamados ao alcance, ele não puxa ligação.
func TestTelefoneDoAtendimento(t *testing.T) {
	c, a := comLoja(t)
	diz := func(quer bool) {
		t.Helper()
		manda(t, a, "resolver", url.Values{"problema": {solve.Printer}})
		if pg := resultado(t, a); strings.Contains(pg, "ramal 1234") != quer {
			t.Errorf("o telefone, %v:\n%s", !quer, pg[strings.Index(pg, "Não resolveu?"):])
		}
	}
	diz(false)
	c.loja.Desk = nil
	diz(true)
	derruba(c, a)
	diz(true)
}

// Os guias da TI fazem mais falta a quem está sem rede: a cópia de ontem ensina a ligar a VPN de casa.
func TestGuiasSemOServidor(t *testing.T) {
	c, a := comLoja(t)
	c.guias = []protocol.SelfServiceGuide{{ID: 1, Title: "Ligar a VPN de casa", Text: "1. Abra o programa.\n2. Veja https://vpn.exemplo.org/ajuda", Category: "internet", Voted: "sim"},
		{ID: 2, Title: "Trocar o toner", Text: "Abra a tampa da frente.", Category: "impressora"}}
	quer(t, "com o servidor", get(a, a.base()+"?aba=guias").Body.String(), "Trocar o toner", "Você disse que este guia ajudou")
	path := filepath.Join(a.Memory, guidesFile)
	if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), "voted") || !strings.Contains(string(b), "Ligar a VPN de casa") {
		t.Errorf("o que ficou guardado: %s %v", b, err)
	}
	x := derruba(c, a)
	novo := func() *App {
		b := New(x.call)
		b.Addr, b.Loc, b.fixCheck, b.Solve, b.Memory = a.Addr, a.Loc, a.fixCheck, a.Solve, a.Memory
		return b
	}
	b := novo()
	quer(t, "o aviso", get(b, b.base()).Body.String(), "conferir o computador e ler os guias funciona assim mesmo", ">Como fazer</span>")
	antes := c.vezes(localapi.OpGuides) + c.vezes(localapi.OpCatalog)
	pg := get(b, b.base()+"?aba=guias").Body.String()
	quer(t, "os guias", pg, "Ligar a VPN de casa", "Trocar o toner", `<a href="https://vpn.exemplo.org/ajuda"`, "sem-ti")
	if strings.Contains(pg, "guia-ajudou") || strings.Contains(pg, "ajudou") {
		t.Error("o voto é do servidor")
	}
	if pg := get(b, b.base()+"?aba=guias&busca=vpn").Body.String(); !strings.Contains(pg, "Ligar a VPN") || strings.Contains(pg, "Trocar o toner") {
		t.Error("a busca é da Central")
	}
	manda(t, b, "resolver", url.Values{"problema": {solve.Internet}})
	pg = resultado(t, b)
	quer(t, "no resultado", pg, "A sua equipe de TI escreveu sobre isso", ">Ligar a VPN de casa</a>")
	if strings.Contains(pg, "Trocar o toner") {
		t.Error("outro assunto")
	}
	if n := c.vezes(localapi.OpGuides) + c.vezes(localapi.OpCatalog) - antes; n != 0 {
		t.Errorf("perguntou %d vezes a um servidor que não responde", n)
	}
	// Do arquivo, só o que o servidor aceitaria.
	if err := os.WriteFile(path, []byte(`[{"id":0,"title":"Sem número","text":"Um texto qualquer, comprido.","category":"internet"},{"id":5,"title":"Assunto que não há","text":"Um texto qualquer, comprido.","category":"x"},{"id":6,"title":"Este vale","text":"Um texto qualquer, comprido.","category":"internet"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	b = novo()
	if pg := get(b, b.base()+"?aba=guias").Body.String(); !strings.Contains(pg, "Este vale") || strings.Contains(pg, "Sem número") || strings.Contains(pg, "Assunto que não há") {
		t.Error("o que não valeria no servidor")
	}
	// A TI tirou todos: sem o servidor, também não há.
	a.Call, c.loja.Guides = c.call, 0
	a.found()
	get(a, a.base()+"?aba=loja")
	b = novo()
	if pg := get(b, b.base()+"?aba=guias").Body.String(); strings.Contains(pg, "Este vale") || strings.Contains(pg, "Como fazer</span>") || !strings.Contains(pg, "Conferir este computador") {
		t.Error("os guias saíram do ar")
	}
	// Quem nunca abriu a aba também os tem: com a Central no ar, a cópia se renova sozinha, uma vez por dia.
	c.loja.Guides = 2
	vivo, fecha := context.WithCancel(t.Context())
	defer fecha()
	b = novo()
	b.Call, b.life = c.call, vivo
	antes = c.vezes(localapi.OpGuides)
	for range 3 {
		get(b, b.base()+"?aba=loja")
	}
	for range 200 {
		if len(b.recallGuides()) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := c.vezes(localapi.OpGuides) - antes; n != 1 || len(b.recallGuides()) != 2 {
		t.Errorf("%d pedidos, %d guias", n, len(b.recallGuides()))
	}
}

func TestMemoriaDaCentral(t *testing.T) {
	c, a := comLoja(t)
	path := filepath.Join(a.Memory, memoryFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{"Aviso reservado", "Use o papel", "fora", "since", "dns", "souza"} { // só o que serve sem o servidor
		if strings.Contains(string(b), x) {
			t.Errorf("guardou %q: %s", x, b)
		}
	}
	if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", fi, err)
	}
	novo := func() *App {
		x := New((&caido{computador: c}).call)
		x.Addr, x.Loc, x.Solve, x.Memory = a.Addr, a.Loc, a.Solve, a.Memory
		return x
	}
	so := func(onde string, x *App) {
		t.Helper()
		if pg := get(x, x.base()).Body.String(); !strings.Contains(pg, "O servidor de atualizações não respondeu") || strings.Contains(pg, "O que não está funcionando?") || strings.Contains(pg, "Conferir este computador") {
			t.Errorf("%s: só o erro", onde)
		}
	}
	// Estragada, vazia ou de outro formato: é como se não houvesse.
	for nome, ruim := range map[string]string{"vazia": "", "cortada": string(b[:len(b)/2]), "de outro formato": `[1]`, "grande": `{"my_computer":"ligado","brand":"` + strings.Repeat("x", maxMemory) + `"}`} {
		if err := os.WriteFile(path, []byte(ruim), 0o600); err != nil {
			t.Fatal(err)
		}
		so(nome, novo())
	}
	// Um nome que não vale, ou um endereço que não é de página, não passa.
	if err := os.WriteFile(path, []byte(`{"my_computer":"ligado","app_name":"Central\nfalsa","brand":"a\u0000<b>","desk":{"name":"x","url":"javascript:alert(1)"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	x := novo()
	pg := get(x, x.base()).Body.String()
	quer(t, "nomes que não valem", pg, "O que não está funcionando?", "Central de software")
	if strings.Contains(pg, "javascript:") || strings.Contains(pg, "falsa") || strings.Contains(pg, "<b></") || strings.Contains(pg, "\x00") {
		t.Error("o que veio do arquivo passa pela mesma conferência")
	}
	// A TI desligou a aba, ou o autoatendimento inteiro: sem o servidor, também não há.
	c.loja.MyComputer = ""
	get(a, a.base()+"?aba=loja")
	so("aba desligada", novo())
	c.loja.MyComputer = protocol.MyComputerOn
	get(a, a.base()+"?aba=loja")
	x = novo()
	quer(t, "ligada de novo", get(x, x.base()).Body.String(), "O que não está funcionando?")
	x = novo()
	x.Call = (&caido{computador: c, off: true}).call
	quer(t, "desligado", get(x, x.base()).Body.String(), "O autoatendimento está desligado")
	so("depois de desligado", novo())
	// Sem onde guardar, nada quebra.
	a.Memory = filepath.Join(path, "não é pasta")
	c.loja.Brand = "Outra"
	get(a, a.base()+"?aba=loja")
	if d := MemoryDir(); d != "" && !filepath.IsAbs(d) {
		t.Error(d)
	}
}
