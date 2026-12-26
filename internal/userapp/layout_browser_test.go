package userapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/myspace"
	"github.com/tasantiago/patchd/internal/protocol"
)

// TestLayoutDaCentralNoNavegador usa os handlers da Central e um canal simulado. Só envia ao
// navegador os documentos de teste. Não abre porta nem consulta o agente instalado.
func TestLayoutDaCentralNoNavegador(t *testing.T) {
	script := os.Getenv("PATCHD_CENTRAL_NAVEGADOR")
	if script == "" {
		t.Skip("defina PATCHD_CENTRAL_NAVEGADOR (scripts/e2e/central-navegador.js)")
	}
	loja := lojaDeTeste(0)
	longo := strings.Repeat("Programa", 14)
	loja.DisplayName = "Ana " + longo
	cat := loja.Catalog
	cat.Dark, cat.MyComputer, cat.Guides, cat.Printers = true, protocol.MyComputerOn, 1, 1
	cat.Items = append(cat.Items,
		protocol.SelfServiceItem{App: "exemplo", Name: longo, Action: "instalar", Category: "Ferramentas", Approval: true},
		protocol.SelfServiceItem{App: "editor", Name: "Editor", Installed: "4", Target: "5", Action: "atualizar"})
	cat.Reboot = &protocol.SelfServiceRebootState{Allowed: true, Pending: new(true)}
	cat.Systems = []protocol.SelfServiceSystem{{Name: "Correio", State: protocol.SystemSlow}, {Name: "Intranet", State: protocol.SystemUp}}
	cat.Windows = &protocol.SelfServiceWindowsState{Updates: []protocol.SelfServiceWinUpdate{{KB: "5127648", Title: "Atualização cumulativa", Restart: true}}}
	a := appDeTeste(&canal{loja: loja})
	now := a.now()
	cat.Requests = []protocol.SelfServiceJob{{ID: 1, App: "editor", Name: "Editor", State: "adiado", CloseAction: "atualizar", CreatedAt: now}}
	cat.Help = &protocol.SelfServiceHelpState{Tickets: []protocol.SelfServiceHelpView{
		{ID: 1, Category: "impressora", Text: "Não imprime", State: protocol.HelpAttending, Reply: "Qual impressora?", CreatedAt: now},
		{ID: 2, Category: "lento", Text: "Está lento", State: protocol.HelpDone, CanRate: true, CreatedAt: now},
	}}
	a.Version, a.system = "v0.0.0-teste", "windows"
	a.Solve, a.Printers = &SolveTools{}, &impressorasFalsas{}
	a.Space, _ = contaDeMentira(t)
	report := a.Space.Scan(t.Context())
	// Nomes compridos tanto nas cinco primeiras linhas quanto nas listas expandidas.
	for i := range 6 {
		dir := fmt.Sprintf("Projeto-%d-%s", i, longo)
		rel := filepath.Join(dir, "Fotos & vídeos", longo+".zip")
		size := int64(600-i*50) << 20
		report.Places = append(report.Places, myspace.Place{Name: dir, Bytes: size})
		report.Files = append(report.Files, myspace.File{Path: filepath.Join(a.Space.Home, rel), Rel: rel, Bytes: size, At: now})
	}
	a.space.report = &report
	call := a.Call
	a.Call = func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		switch r.Op {
		case localapi.OpShield:
			return localapi.Response{OK: true, Shield: vistaShield(false, 79)}, nil
		case localapi.OpGuides:
			return localapi.Response{OK: true, Guides: []protocol.SelfServiceGuide{{ID: 1, Title: "Instalar impressora", Text: "Abra Impressoras."}}}, nil
		case localapi.OpPrinters:
			return localapi.Response{OK: true, Printers: []protocol.SelfServicePrinter{{ID: 1, Name: "Colorida", Path: `\\srv\Cor`, Near: protocol.PrinterFloor}}}, nil
		case localapi.OpMyComputer:
			return localapi.Response{OK: true, MyComputer: &protocol.MyComputer{Items: []protocol.MyItem{
				{ID: "disco", Level: protocol.MyAct, Title: "Disco quase cheio"},
				{ID: "senha", Level: protocol.MyFine, Title: "Senha em dia"},
			}}}, nil
		}
		return call(ctx, r)
	}
	ler := func(app *App, caminho string) string {
		t.Helper()
		r := get(app, app.base()+caminho)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", caminho, r.Code)
		}
		b := r.Body.String()
		if strings.HasPrefix(caminho, "?aba=") && !strings.HasSuffix(strings.TrimSpace(b), "</html>") {
			t.Fatalf("%s: o template terminou antes de fechar a página", caminho)
		}
		return b
	}
	paginas := map[string]string{}
	for _, aba := range []string{"protecao", "atualizacoes", "loja", "loja&confirmar=exemplo", "loja&busca=nenhum", "pedidos", "reinicio",
		"computador", "espaco", "espaco&confirmar=lixeira", "impressoras", "resolver", "ajuda", "guias&guia=1", "sistemas"} {
		paginas[aba] = ler(a, "?aba="+aba)
		if strings.HasPrefix(aba, "espaco") && strings.Contains(paginas[aba], a.Space.Home) {
			t.Fatalf("%s: o caminho completo da conta aparece no HTML", aba)
		}
	}
	catalogoLinux := lojaDeTeste(0)
	catalogoLinux.Catalog.Dark = true
	catalogoLinux.Catalog.OS = &protocol.SelfServiceOSState{Total: 60, Updates: []protocol.SelfServiceOSUpdate{
		{Name: "firefox", Installed: "145", Target: "146", Exploited: true},
	}}
	linux := appDeTeste(&canal{loja: catalogoLinux})
	linux.system = "linux"
	paginas["atualizacoes&de=novo"] = ler(linux, "?aba=atualizacoes&de=novo")
	mac := macApp(&macDeTeste{mac: vezDaPessoa(), catalogo: protocol.SelfServiceCatalog{Dark: true}})
	paginas["mac"] = ler(mac, "?aba=mac")
	var dados bytes.Buffer
	if err := json.NewEncoder(&dados).Encode(map[string]any{
		"pages": paginas, "css": ler(a, "estilo.css"), "dark": ler(a, "escuro.css"),
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", script) // #nosec G204 -- script local indicado por quem executa o teste
	cmd.Stdin = &dados
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("navegador: %v\n%s", err, out)
	}
	t.Logf("navegador: %s", strings.TrimSpace(string(out)))
}
