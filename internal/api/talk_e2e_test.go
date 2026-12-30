package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/userapp"
)

// De ponta a ponta: o painel, o servidor, o agente, o canal local e a Central, cada um com o seu código de verdade. Só o ícone, o navegador e a
// identificação da conta são do teste. Com PATCHD_CONVERSA_NAVEGADOR apontando um script do Playwright, o Chromium abre as duas páginas.
func TestConversaDePontaAPonta(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	srv := httptest.NewServer(h)
	defer srv.Close()
	mudo := slog.New(slog.NewTextHandler(io.Discard, nil))
	cli := agent.NewClient(srv.URL, cred, "v-teste")
	cli.Capabilities = append(cli.Capabilities, protocol.CapabilityTalk)
	ag := &agent.Agent{Client: cli, Logger: mudo, DataDir: t.TempDir(), Interval: time.Hour, ScanEvery: 24 * time.Hour,
		Inventory: func(context.Context) (protocol.InventoryReport, error) {
			return protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, CollectedAt: time.Now().UTC()}, nil
		},
		Scan: func(context.Context) protocol.PatchScanReport {
			return protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC()}
		}}
	ag.CheckIn(ctx)
	canal := &localapi.Server{Backend: ag, Logger: mudo, DisplayName: func(string) string { return "Ana Souza" }}
	central := func(conta string) (*userapp.App, chan string) {
		app := userapp.New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
			return canal.Serve(ctx, localapi.Identity{Account: conta}, r), nil
		})
		ln, err := app.Listen()
		if err != nil {
			t.Fatal(err)
		}
		vida, fim := context.WithCancel(ctx)
		serviu, vigiou := make(chan error, 1), make(chan bool)
		go func() { serviu <- app.Serve(vida, ln) }()
		abriu := make(chan string, 5)
		go func() {
			app.WatchTalk(vida, 20*time.Millisecond, func(u string) { abriu <- u }, nil, make(chan userapp.Notice, 50))
			close(vigiou)
		}()
		t.Cleanup(func() { fim(); <-serviu; <-vigiou })
		return app, abriu
	}
	app, abriu := central(contaAna)
	maq := "/painel/maquinas/" + maqWin
	conversa := destino(pagina(h, "POST", maq+"/conversa", sessaoAdmin, url.Values{"mensagem": {"Bom dia! Sou da TI. A impressora voltou?"}, "conta": {contaAna}}))
	if !strings.HasPrefix(conversa, "/painel/conversas/") {
		t.Fatal(conversa)
	}
	ag.CheckIn(ctx)
	_, outra := central(`EXEMPLO\bia`) // a outra pessoa do mesmo computador
	var u string
	select {
	case u = <-abriu:
	case <-time.After(5 * time.Second):
		t.Fatal("a conversa não abriu na tela")
	}
	le := func(sub string) string {
		t.Helper()
		r, err := http.Get(u + sub)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	manda := func(sub, texto string) {
		t.Helper()
		q, _ := http.NewRequestWithContext(ctx, "POST", u+sub, strings.NewReader(url.Values{"mensagem": {texto}}.Encode()))
		q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		q.Header.Set("Origin", "http://"+app.Addr)
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}
	noPainel := func() string { return pagina(h, "GET", conversa+"/mensagens", sessaoAdmin, nil).Body.String() }
	if b := le("/mensagens"); !strings.Contains(b, "A impressora voltou?") {
		t.Errorf("na tela da pessoa: %s", b)
	}
	if b := noPainel(); !strings.Contains(b, `Na tela de Ana Souza (EXEMPLO\ana.souza)`) {
		t.Errorf("no painel: %s", b)
	}
	if js := os.Getenv("PATCHD_CONVERSA_NAVEGADOR"); js != "" {
		// #nosec G204 -- o script de quem roda o teste
		out, err := exec.CommandContext(ctx, "node", js, srv.URL+conversa, sessaoAdmin, u).CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatal(err)
		}
	}
	manda("/dizer", "Voltou, obrigada!")
	if b := noPainel(); !strings.Contains(b, "Voltou, obrigada!") || !strings.Contains(b, "Conversando com Ana Souza") {
		t.Errorf("a resposta no painel: %s", b)
	}
	pagina(h, "POST", conversa+"/encerrar", sessaoAdmin, url.Values{"como": {"resolvida"}})
	time.Sleep(2100 * time.Millisecond) // a leitura de agora há pouco vale 2 s
	if b := le("/mensagens"); !strings.Contains(b, "A conversa acabou") || strings.Contains(b, "refresh") {
		t.Errorf("o fim na tela da pessoa: %s", b)
	}
	if ag.TalkCall() != nil {
		t.Error("a conversa que acabou ainda chama")
	}
	if len(outra) != 0 || len(abriu) != 0 {
		t.Error("abriu para outra conta, ou duas vezes")
	}
}
