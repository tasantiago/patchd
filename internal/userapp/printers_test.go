package userapp

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

type impressorasFalsas struct {
	mu     sync.Mutex
	tem    []string
	padrao string
	err    error
	demora time.Duration
}

func (f *impressorasFalsas) Installed() ([]string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tem, f.padrao, nil
}

func (f *impressorasFalsas) Add(p string) error {
	time.Sleep(f.demora)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.tem = append(f.tem, p)
	}
	return f.err
}

func (f *impressorasFalsas) SetDefault(p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.padrao = p
	}
	return f.err
}

func TestImpressorasNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Printers = 3
	lista := localapi.Response{OK: true, Printers: []protocol.SelfServicePrinter{
		{ID: 1, Name: "Colorida <b>", Path: `\\srv\Cor`, Place: "Sede · 2º andar", Note: "ao lado da copa", Near: protocol.PrinterFloor},
		{ID: 2, Name: "Preta", Path: `\\srv\preta`, Place: "Sede", Near: protocol.PrinterBuilding}, {ID: 3, Name: "Anexo", Path: `\\srv\anexo`}}}
	c := &canal{loja: loja}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpPrinters {
			return lista, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	ver := func(q string) string { return get(a, a.base()+"?aba="+q).Body.String() }
	if strings.Contains(ver("impressoras"), "Impressoras") {
		t.Error("fora do Windows, sem a aba")
	}
	f := &impressorasFalsas{tem: []string{"Microsoft Print to PDF", `\\SRV\preta`}}
	a.Printers = f
	pg := ver("impressoras")
	for _, quer := range []string{"Colorida &lt;b&gt;", "No seu andar", "No seu prédio", "Outras impressoras", "ao lado da copa", "Usar como padrão"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Count(pg, `value="adicionar"`) != 2 || strings.Contains(pg, `\\srv`) {
		t.Error("a que ela já tem não se adiciona de novo, e o caminho não aparece")
	}
	if pg := ver("impressoras&busca=COPA"); !strings.Contains(pg, "Colorida") || strings.Contains(pg, "Anexo") {
		t.Error("busca")
	}
	origem := "http://127.0.0.1:5555"
	manda := func(id, acao, de string) (int, string) {
		w := post(a, a.base()+"impressora", url.Values{"id": {id}, "acao": {acao}}, de)
		return w.Code, w.Header().Get("Location")
	}
	if n, _ := manda("1", "adicionar", "http://exemplo.invalid"); n != 403 || len(f.tem) != 2 {
		t.Errorf("de outra origem: %d", n)
	}
	for _, ruim := range [][2]string{{"x", "adicionar"}, {"1", "apagar"}, {"-1", "padrao"}} {
		if n, _ := manda(ruim[0], ruim[1], origem); n != 400 {
			t.Errorf("%v: %d", ruim, n)
		}
	}
	manda("1", "adicionar", origem)
	if pg := ver("impressoras"); len(f.tem) != 3 || f.tem[2] != `\\srv\Cor` || !strings.Contains(pg, "Colorida &lt;b&gt; adicionada.") {
		t.Errorf("adicionar: %q", f.tem)
	}
	manda("1", "padrao", origem)
	if pg := ver("impressoras"); f.padrao != `\\srv\Cor` || !strings.Contains(pg, "sua padrão") {
		t.Errorf("padrão: %q", f.padrao)
	}
	manda("99", "adicionar", origem)
	if pg := ver("impressoras"); len(f.tem) != 3 || !strings.Contains(pg, "não está mais na lista") {
		t.Error("fora da lista da TI")
	}

	// Não deu: sem o pedido de ajuda, o motivo; com ele, o pedido já escrito.
	f.err = ErrPrinterDriver
	if _, l := manda("3", "adicionar", origem); !strings.HasSuffix(l, "?aba=impressoras") || !strings.Contains(ver("impressoras"), "Avise a equipe de TI") {
		t.Error("sem ajuda:", l)
	}
	loja.Catalog.Help = &protocol.SelfServiceHelpState{}
	if _, l := manda("3", "adicionar", origem); !strings.HasSuffix(l, "?aba=ajuda#pedir") {
		t.Error("com ajuda:", l)
	}
	if pg := ver("ajuda"); !strings.Contains(pg, `Não consegui adicionar a impressora Anexo (\\srv\anexo): o Windows pede que um administrador`) || !strings.Contains(pg, `value="impressora" selected`) {
		t.Error("o pedido já escrito")
	}
	f.err, f.demora, a.printerWait = nil, 200*time.Millisecond, 10*time.Millisecond
	manda("3", "adicionar", origem)
	if pg := ver("impressoras"); !strings.Contains(pg, "ainda está conectando") {
		t.Error("demorou: a página não fica presa")
	}
	time.Sleep(300 * time.Millisecond)
	lista = localapi.Response{Code: localapi.CodeUnavailable}
	if pg := ver("impressoras"); !strings.Contains(pg, "Não foi possível ler as impressoras") {
		t.Error("servidor fora")
	}
}
