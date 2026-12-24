package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/softpolicy"
	"github.com/tasantiago/patchd/internal/store"
)

func inventarioDoLinux() []protocol.Software {
	pacote := func(nome, titulo, versao string) protocol.Software {
		return protocol.Software{Name: nome, Title: titulo, Version: versao, Arch: "amd64", InstallDate: "2026-11-03", SourcePackage: nome, SourcePackageVersion: versao, Scope: "machine",
			Source: protocol.SourceDpkg}
	}
	return []protocol.Software{
		pacote("gimp", "Editor de Imagens GIMP", "2.10.36-3"), pacote("libgimp2.0t64", "", "2.10.36-3"), pacote("openssl", "", "3.0.13-0ubuntu3"), pacote("steam-launcher", "Steam", "1.0"),
		{Name: "firefox", Title: "Navegador Firefox", Version: "147.0-1", Publisher: "Mozilla", InstallDate: "2026-12-21", Scope: "machine", Uninstall: protocol.UninstallSnap, Source: "snap:firefox"},
		{Name: "core24", Version: "20261106", Publisher: "Canonical", Scope: "machine", SystemComponent: true, Source: "snap:core24"},
		{Name: "Calculator", Title: "Calculadora", Version: "51.1", Publisher: "flathub", Scope: "machine", Uninstall: protocol.UninstallFlatpak, Source: "flatpak:org.gnome.Calculator"},
		{Name: "Notes", Title: "Notas", Version: "2.1", Scope: "user", User: "ana", Source: "flatpak:com.exemplo.Notas"},
	}
}

func gravaLinux(t *testing.T, st *store.Memory, id, host string, sw []protocol.Software) {
	t.Helper()
	if _, err := st.SaveInventory(context.Background(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: fmt.Sprint("h-", id, len(sw)),
		OS: protocol.OSInfo{Family: "linux", ID: "ubuntu", Name: "Ubuntu", Version: "24.04", Arch: "amd64", Hostname: host}, Software: sw}); err != nil {
		t.Fatal(err)
	}
}

// No Linux cada peça do sistema é um pacote. A lista abre com o que a pessoa vê no menu, pelo nome do menu, e diz de que loja veio.
func TestAbaSoftwareDoLinux(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	const id = "92fc3b93-0003"
	gravaLinux(t, st, id, "NOTE-LX", inventarioDoLinux())
	if err := st.SetMachineCapabilities(context.Background(), id, []string{protocol.CapabilityUninstall}); err != nil {
		t.Fatal(err)
	}
	maq := "/painel/maquinas/" + id + "?aba=software"
	b := pagina(h, "GET", maq, sessaoAdmin, nil).Body.String()
	for _, tr := range []string{"Os 5 programas que aparecem no menu deste computador.", "Ver todos os 8 pacotes", "1–5 de 5",
		`Editor de Imagens GIMP<div class="muted nota"><code>gimp</code></div>`, `Navegador Firefox <span class="muted">· Snap</span><div class="muted nota"><code>firefox</code></div>`,
		`Calculadora <span class="muted">· Flatpak</span>`, "<td>só de ana</td>", "<td>03/11/2026</td>",
		`<input type="hidden" name="nome" value="Calculator"><input type="hidden" name="chave" value="flatpak:org.gnome.Calculator"><button class="perigo" type="submit">Remover Calculadora</button>`} {
		if !strings.Contains(b, tr) {
			t.Errorf("faltou %q", tr)
		}
	}
	if strings.Contains(b, "libgimp2.0t64") || strings.Contains(b, "core24") {
		t.Error("as peças ficam fora da primeira lista")
	}
	if i, j := strings.Index(b, "Calculadora"), strings.Index(b, "Steam"); i < 0 || i > j {
		t.Error("em ordem pelo nome do menu")
	}
	b = pagina(h, "GET", maq+"&todos=1", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "1–8 de 8") || !strings.Contains(b, "libgimp2.0t64") || !strings.Contains(b, "Só os 5 programas do menu") ||
		!strings.Contains(b, `core24 <span class="muted">· Snap</span> <span class="muted">· peça dos outros programas</span>`) {
		t.Errorf("todos os pacotes:\n%s", b)
	}
	// A busca procura em todos, com o programa antes das peças dele.
	b = pagina(h, "GET", maq+"&q=gimp", sessaoAdmin, nil).Body.String()
	if i, j := strings.Index(b, "Editor de Imagens GIMP"), strings.Index(b, "libgimp2.0t64"); i < 0 || j < i {
		t.Errorf("busca: %d %d", i, j)
	}
	if b := pagina(h, "GET", maq+"&q=imagens", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "<code>gimp</code>") {
		t.Error("a busca olha o nome do menu")
	}
	// O agente anterior não manda o nome do menu: a lista é a de antes.
	gravaLinux(t, st, id, "NOTE-LX", []protocol.Software{{Name: "openssl", Version: "3", Scope: "machine", Source: protocol.SourceDpkg}})
	if b := pagina(h, "GET", maq, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "1–1 de 1") || strings.Contains(b, "aparecem no menu") {
		t.Error("agente anterior")
	}
}

func TestProgramasDoParqueNoLinux(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	gravaLinux(t, st, "92fc3b93-0003", "LX-A", inventarioDoLinux())
	gravaLinux(t, st, "92fc3b93-0004", "LX-B", inventarioDoLinux()[:3])
	const lista = "/painel/inventario/programas?so=linux"
	b := pagina(h, "GET", lista, sessaoAdmin, nil).Body.String()
	for _, tr := range []string{`>Editor de Imagens GIMP</a><div class="muted nota"><code>gimp</code></div></td><td>—</td><td class="num">2</td>`, `>Navegador Firefox</a> <span class="muted">· Snap</span>`,
		"os outros 3 pacotes são peças do sistema", "mostrar todos</a>"} {
		if !strings.Contains(b, tr) {
			t.Errorf("faltou %q", tr)
		}
	}
	if strings.Contains(b, ">openssl</a>") {
		t.Error("o que não está no menu fica fora da primeira lista")
	}
	b = pagina(h, "GET", lista+"&sistema=1", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, ">openssl</a>") || !strings.Contains(b, "Esconder os 3 componentes") {
		t.Errorf("todos, com o caminho de volta:\n%s", b)
	}
	if b := pagina(h, "GET", lista+"&q=openssl", sessaoAdmin, nil).Body.String(); !strings.Contains(b, ">openssl</a>") {
		t.Error("a busca procura em todos")
	}
	b = pagina(h, "GET", "/painel/inventario/programa?so=linux&nome=firefox&fab=Mozilla", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "<h1>Navegador Firefox</h1>") || !strings.Contains(b, "Linux · pelo Snap") || !strings.Contains(b, ">LX-A</a>") {
		t.Errorf("página do programa:\n%s", b)
	}
}

// O programa do Snap e o do Flatpak saem pela mesma tela; a peça dos outros, não.
func TestRemoverDoSnapEDoFlatpakPeloPainel(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const id = "92fc3b93-0003"
	gravaLinux(t, st, id, "NOTE-LX", inventarioDoLinux())
	if err := st.SetMachineCapabilities(ctx, id, []string{protocol.CapabilityUninstall}); err != nil {
		t.Fatal(err)
	}
	remove := func(nome, chave string) string {
		r := pagina(h, "POST", "/painel/maquinas/"+id+"/software/remover", sessaoAdmin, url.Values{"nome": {nome}, "chave": {chave}})
		if r.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d", nome, r.Code)
		}
		return r.Header().Get("Location")
	}
	for nome, chave := range map[string]string{"firefox": "snap:firefox", "Calculator": "flatpak:org.gnome.Calculator"} {
		if l := remove(nome, chave); !strings.Contains(l, "criado=1") {
			t.Errorf("%s: %s", nome, l)
		}
	}
	list, err := st.Jobs(ctx, id, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("%d jobs, %v", len(list), err)
	}
	for _, c := range []struct{ nome, chave, quer string }{{"core24", "snap:core24", "peça de outros programas do Snap"}, {"Notes", "flatpak:com.exemplo.Notas", "instalação por usuário"},
		{"firefox", "snap:outro", "não está no inventário"}} {
		if l, _ := url.QueryUnescape(remove(c.nome, c.chave)); !strings.Contains(l, c.quer) {
			t.Errorf("%s: %s", c.nome, l)
		}
	}
}

// A lista de não autorizados reconhece o programa pelo nome que as pessoas conhecem, e não só pelo do pacote.
func TestNaoAutorizadoPeloNomeDoMenu(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	if _, err := st.AddSoftwareRule(ctx, store.SoftwareRule{Rule: softpolicy.Rule{Name: "Editor de Imagens GIMP", OS: "linux"}, CreatedBy: "ti"}); err != nil {
		t.Fatal(err)
	}
	gravaLinux(t, st, "92fc3b93-0003", "NOTE-LX", inventarioDoLinux())
	b := pagina(h, "GET", "/painel/inventario/nao-autorizados", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "NOTE-LX") || !strings.Contains(b, "gimp") {
		t.Errorf("não achou:\n%s", b)
	}
}
