package thirdparty

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestCask(t *testing.T) {
	var pedidos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pedidos = append(pedidos, r.URL.Path)
		switch r.URL.Path {
		case "/api/cask/figma.json":
			w.Write([]byte(`{"token": "figma", "name": ["Figma", "Figma Desktop"], "version": "126.13.7", "artifacts": [{"uninstall": [{"quit": "com.figma.Desktop"}]}, {"app": ["Figma.app"]}, {"zap": [{"trash": ["~/x"]}]}]}`))
		case "/api/cask/zoom.json":
			w.Write([]byte(`{"token": "zoom", "name": ["Zoom"], "version": "7.3.0.93366", "artifacts": [{"pkg": ["zoomusInstallerFull.pkg"]}], "deprecated": false}`))
		case "/api/cask/velho.json":
			w.Write([]byte(`{"token": "velho", "name": [], "version": "1.0", "artifacts": [{"app": ["Velho.app", {"target": "Outro.app"}]}], "disabled": true}`))
		case "/api/cask/fora.json":
			http.Error(w, "manutenção", http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewClient("patchd-teste")
	c.HomebrewURL = srv.URL
	ctx := t.Context()
	f, err := c.Cask(ctx, "figma")
	if err != nil || f.Token != "figma" || f.Name != "Figma" || f.Version != "126.13.7" || !slices.Equal(f.Apps, []string{"Figma.app"}) || f.Retired {
		t.Errorf("figma: %+v %v", f, err)
	}
	if !f.Installs("figma") || f.Installs("Figma Beta") {
		t.Error("o aplicativo que o cask instala")
	}
	if z, err := c.Cask(ctx, "zoom"); err != nil || len(z.Apps) != 0 || z.Installs("zoom.us") {
		t.Errorf("um pacote: %+v %v", z, err)
	}
	if v, err := c.Cask(ctx, "velho"); err != nil || !v.Retired || v.Name != "" || !slices.Equal(v.Apps, []string{"Velho.app"}) {
		t.Errorf("descontinuado: %+v %v", v, err)
	}
	if _, err := c.Cask(ctx, "naoexiste"); !errors.Is(err, ErrNoCask) {
		t.Errorf("que não existe: %v", err)
	}
	// Fora do ar não é "não existe": a tela manda tentar de novo, em vez de procurar outro nome.
	if _, err := c.Cask(ctx, "fora"); err == nil || errors.Is(err, ErrNoCask) {
		t.Errorf("fora do ar: %v", err)
	}
	pedidos = nil
	for _, ruim := range []string{"", "../cask", "a/b", "Figma", "figma?x=1", "-x", strings.Repeat("a", 81)} {
		if _, err := c.Cask(ctx, ruim); err == nil {
			t.Errorf("%q aceito", ruim)
		}
	}
	if len(pedidos) != 0 {
		t.Errorf("um nome inválido saiu do servidor: %q", pedidos)
	}
}

func TestNomesNoHomebrew(t *testing.T) {
	for _, c := range []struct{ app, rotulo, quer string }{
		{"GitHub Desktop", "githubdesktop", "github-desktop githubdesktop github-desktop-app"},
		{"Figma", "figma", "figma figma-app"},
		{"HandBrake", "handbrake", "handbrake handbrake-app"}, // o do HandBrake é handbrake-app
		{"zoom.us", "zoom", "zoomus zoom zoomus-app"},
		{"logioptions+", "logitechoptionsplus", "logioptions+ logitechoptionsplus logioptions+-app"},
		{"Visual  Studio - Code", "visualstudiocode", "visual-studio-code visualstudiocode visual-studio-code-app"},
		{"画图", "draw", "draw"}, // um nome sem letra que sirva: resta o rótulo
	} {
		if got := strings.Join(CaskTokens(c.app, c.rotulo), " "); got != c.quer {
			t.Errorf("%s: %q, e devia ser %q", c.app, got, c.quer)
		}
	}
}

// As versões são as que os programas mostraram num Mac de verdade, e as que o Homebrew publicava no mesmo dia (23/12/2026).
func TestQuantoDaVersaoSeCompara(t *testing.T) {
	for _, c := range []struct {
		nome, macs, homebrew string
		partes               int
		ref, erro            string
	}{
		{"a mesma versão", "126.13.7", "126.13.7", 0, "126.13.7", ""},
		{"com o build depois da vírgula", "4.99.0", "4.103.0,249122", 0, "4.103.0", ""},
		{"o Word mostra só o começo", "16.117|16.118", "16.118.26121439", 2, "16.118", ""},
		{"o Zoom põe o build entre parênteses", "7.3.0 (93366)", "7.3.0.93366", 3, "7.3.0", ""},
		{"o Google Drive", "135.0", "135.0.1", 2, "135.0", ""},
		{"o GitHub Desktop, com o commit colado", "4.0.1", "4.0.1-53be01da", 3, "4.0.1", ""},
		{"o LibreOffice mostra mais do que o Homebrew publica", "26.8.4.1", "26.8.4", 0, "26.8.4", ""},
		{"um Mac adiantado, pela atualização do próprio programa", "11.4.6", "11.4.5", 0, "11.4.5", ""},
		{"vale o Mac que mostra mais", "26.228|26.228.1122", "26.228.1122.0003", 3, "26.228.1122", ""},
		{"em qualquer ordem", "26.228.1122|26.228", "26.228.1122.0003", 3, "26.228.1122", ""},
		{"o que não se lê não conta", "beta|1.2", "1.2.3", 2, "1.2", ""},
		{"o Brave usa outra numeração", "159.1.101.68", "1.101.68.0,201.68", 0, "", "as duas numerações são diferentes"},
		{"basta um Mac com a outra numeração", "1.0.1.2|159.1.101.68", "1.101.68.0", 0, "", "os Macs mostram 159.1.101.68"},
		{"o Sublime Text escreve Build", "Build 4215", "4215", 0, "", "não é um número que se compare"},
		{"sem versão nos Macs", "", "1.0", 0, "", "não é um número que se compare"},
		{"o Homebrew sem número", "1.0", "latest", 0, "", "a versão do Homebrew (latest) não é um número"},
		{"cinco partes e um texto", "1.2.3.4.5", "1.2.3.4.5-6", 0, "", "a versão do Homebrew (1.2.3.4.5-6) não é um número"},
	} {
		partes, ref, err := MacParts(strings.Split(c.macs, "|"), c.homebrew)
		if c.erro != "" {
			if err == nil || !strings.Contains(err.Error(), c.erro) {
				t.Errorf("%s: %d %q %v", c.nome, partes, ref, err)
			}
			continue
		}
		if err != nil || partes != c.partes || ref != c.ref {
			t.Errorf("%s: %d %q %v; esperava %d %q", c.nome, partes, ref, err, c.partes, c.ref)
		}
	}
}

// A regra incluída vale como as do manifesto, e só entra se for do Windows ou de um Mac pelo Installomator.
func TestIncluirDeMac(t *testing.T) {
	in := MacInput{Name: "Figma", App: "Figma", Label: "figma", Cask: "figma"}
	a, err := BuildMac(in)
	if err != nil || a.Key() != "figma/macos" || !a.ForMac() || a.Source.String() != "homebrew:figma" || a.Category != CategoryFeed {
		t.Fatalf("%+v %v", a, err)
	}
	if !a.MatchesSoftware(protocol.Software{Name: "Figma", Version: "1"}) || a.MatchesSoftware(protocol.Software{Name: "Figma Beta", Version: "1"}) {
		t.Error("o nome no Mac é o nome inteiro")
	}
	if b, err := BuildMac(MacInput{Name: "Desenho", App: "draw.io (teste)", Label: "drawio", Cask: "drawio", Parts: 2}); err != nil || b.ID != "desenho" || b.Source.Parts != 2 ||
		!b.MatchesSoftware(protocol.Software{Name: "draw.io (teste)", Version: "1"}) || b.MatchesSoftware(protocol.Software{Name: "drawxio (teste)", Version: "1"}) {
		t.Errorf("nome com sinais: %+v %v", b, err)
	}
	for nome, ruim := range map[string]MacInput{
		"sem nome":           {App: "Figma", Label: "figma", Cask: "figma"},
		"sem o nome no Mac":  {Name: "Figma", Label: "figma", Cask: "figma"},
		"duas linhas":        {Name: "Fig\nma", App: "Figma", Label: "figma", Cask: "figma"},
		"nome sem letra":     {Name: "画图", App: "Figma", Label: "figma", Cask: "figma"},
		"rótulo com comando": {Name: "Figma", App: "Figma", Label: "figma; rm", Cask: "figma"},
		"sem rótulo":         {Name: "Figma", App: "Figma", Cask: "figma"},
		"cask fora da forma": {Name: "Figma", App: "Figma", Label: "figma", Cask: "../figma"},
		"partes demais":      {Name: "Figma", App: "Figma", Label: "figma", Cask: "figma", Parts: 5},
	} {
		if _, err := BuildMac(ruim); err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
	base, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	junta := func(regras ...any) (Manifest, []error) {
		var raw []json.RawMessage
		for _, r := range regras {
			b, _ := json.Marshal(r)
			raw = append(raw, b)
		}
		return WithCustom(base, raw)
	}
	outro, _ := BuildMac(MacInput{Name: "Programa Novo", App: "Programa Novo", Label: "programanovo", Cask: "programa-novo"})
	if m, errs := junta(outro); len(errs) != 0 || !m.Has("programa-novo/macos") {
		t.Errorf("incluído: %v", errs)
	}
	ja, _ := BuildMac(MacInput{Name: "Google Chrome", App: "Google Chrome", Label: "googlechrome", Cask: "google-chrome"})
	linux := outro
	linux.OS = "linux"
	soAviso := App{ID: "aviso", OS: "macos", Name: "Aviso", Category: CategoryEOL, Match: "^Aviso$"}
	if m, errs := junta(ja, linux, soAviso, outro, outro); len(errs) != 4 || len(m.Apps) != len(base.Apps)+1 {
		t.Errorf("repetido, de outro sistema e sem instalador: %d erros %v", len(errs), errs)
	}
}
