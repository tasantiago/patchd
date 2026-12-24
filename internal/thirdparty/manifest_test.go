package thirdparty

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefault(t *testing.T) {
	m, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.For("windows")) < 15 || len(m.For("macos")) < 3 {
		t.Errorf("regras: %d windows, %d macos", len(m.For("windows")), len(m.For("macos")))
	}
}

func TestParseRecusa(t *testing.T) {
	casos := map[string]string{
		`{"version": 2, "apps": []}`: "versão 2",
		`{"version": 1, "apps": [{"id": "x", "os": "freebsd", "category": "eol", "match": "x"}]}`:                                                                "use windows, macos ou linux",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "feed", "match": "x"}]}`:                                                               "exige source",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "feed", "match": "x", "source": {"type": "ftp", "id": "a"}}]}`:                         "fonte \"ftp\"",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "minimum", "match": "x", "min_version": "Auto"}]}`:                                     "min_version numérica",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "feed", "match": "x", "source": {"type": "chrome", "id": "mac", "parts": 2}}]}`:          "parts só vale",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "feed", "match": "x", "source": {"type": "homebrew", "id": "x", "parts": 5}}]}`:          "parts só vale",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "feed", "match": "x", "source": {"type": "homebrew", "id": "x", "parts": -1}}]}`:         "parts só vale",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "eol", "match": "(x"}]}`:                                                               "match:",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "eol", "match": "x", "version_from": "name"}]}`:                                        "exige um grupo",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "talvez", "match": "x"}]}`:                                                             "categoria \"talvez\"",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "eol", "match": "x", "publiser": "y"}]}`:                                               "unknown field",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "eol", "match": "x"}, {"id": "x", "os": "windows", "category": "eol", "match": "y"}]}`: "repetida",
	}
	for entrada, trecho := range casos {
		if _, err := Parse([]byte(entrada)); err == nil || !strings.Contains(err.Error(), trecho) {
			t.Errorf("%s: %v (queria %q)", entrada, err, trecho)
		}
	}
}

func TestLoadComManifestoLocal(t *testing.T) {
	local := `{"version": 1, "apps": [
	  {"id": "google-chrome", "os": "windows", "name": "Chrome (política)", "category": "minimum", "match": "^Google Chrome$", "min_version": "150"},
	  {"id": "java-8", "os": "windows", "name": "Java 8", "category": "minimum", "publisher": "^Oracle", "match": "^Java 8 Update", "min_version": "8.0.5030"}]}`
	path := filepath.Join(t.TempDir(), "local.json")
	if err := os.WriteFile(path, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	padrao, _ := Default()
	if len(m.Apps) != len(padrao.Apps)+1 {
		t.Errorf("regras: %d (padrão %d)", len(m.Apps), len(padrao.Apps))
	}
	// A regra local substitui a do padrão no mesmo lugar; a nova vai para o fim.
	win := m.For("windows")
	if win[0].Key() != "google-chrome/windows" || win[0].Category != CategoryMinimum || win[len(win)-1].ID != "java-8" {
		t.Errorf("ordem depois da fusão: %s ... %s", win[0].Key(), win[len(win)-1].Key())
	}
	if _, err := Load(filepath.Join(t.TempDir(), "nao-existe.json")); err == nil {
		t.Error("manifesto local inexistente deveria falhar")
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"154.0.8037.93": "154.0.8037.93", "26.02.00.0": "26.02.00.0", "140.17.0esr": "140.17.0",
		"1.2.99.317.g9bd8c54d": "1.2.99.317", " 8.9.7 ": "8.9.7", "26": "26",
	} {
		if got, ok := Normalize(in); !ok || got != want {
			t.Errorf("%q: %q %t", in, got, ok)
		}
	}
	for _, in := range []string{"", "Auto Updatable", "2022-12-02 15:42:16.000-04:00", "3.14-64", "v1.2"} {
		if got, ok := Normalize(in); ok {
			t.Errorf("%q deveria ser recusada: %q", in, got)
		}
	}
}

// install (Aula 14.1): a lista do que o patchd pode instalar.
func TestInstall(t *testing.T) {
	m, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	com := map[string]string{}
	for _, a := range m.For("windows") {
		if a.Install != nil {
			com[a.ID] = a.Install.Winget + " " + a.Install.Type
		}
	}
	want := map[string]string{
		"google-chrome": "Google.Chrome ", "mozilla-firefox": "Mozilla.Firefox.pt-BR ", "mozilla-firefox-esr": "Mozilla.Firefox.ESR.pt-BR ",
		"7zip": "7zip.7zip exe", "notepad-plus-plus": "Notepad++.Notepad++ nullsoft", "vscode": "Microsoft.VisualStudioCode ",
		"powershell-7": "Microsoft.PowerShell wix", "libreoffice": "TheDocumentFoundation.LibreOffice ",
		"adobe-acrobat": "Adobe.Acrobat.Reader.64-bit exe", "python-3.14": "Python.Python.3.14 burn",
		"python-3.13": "Python.Python.3.13 burn", "python-3.12": "Python.Python.3.12 burn", "python-3.11": "Python.Python.3.11 burn",
		"nodejs-22": "OpenJS.NodeJS.22 wix",
	}
	// As linhas do Temurin (Java): JRE e JDK de cada uma, o MSI de 64 bits do winget.
	for _, major := range []string{"8", "11", "17", "21", "25"} {
		for _, kind := range []string{"JRE", "JDK"} {
			want["temurin-"+major+"-"+strings.ToLower(kind)] = "EclipseAdoptium.Temurin." + major + "." + kind + " wix"
		}
	}
	if len(com) != len(want) {
		t.Errorf("regras com install: %v", com)
	}
	for id, w := range want {
		if com[id] != w {
			t.Errorf("%s: %q; esperava %q", id, com[id], w)
		}
	}
	// Assinantes medidos nos labs da 14.4 e da 14.5 (Get-AuthenticodeSignature e o log do
	// agente). O 7-Zip não é assinado: exigir assinatura impediria a atualização. O Firefox
	// ESR, medido na Aula 18.2: o mesmo assinante do Firefox.
	signers := map[string]string{}
	for _, a := range m.For("windows") {
		if a.Install != nil && a.Install.Signer != "" {
			signers[a.ID] = a.Install.Signer
		}
	}
	wantSigners := map[string]string{
		"google-chrome": "Google LLC", "notepad-plus-plus": "NOTEPAD++", "mozilla-firefox": "Mozilla Corporation", "mozilla-firefox-esr": "Mozilla Corporation",
		"vscode": "Microsoft Corporation", "powershell-7": "Microsoft Corporation", "libreoffice": "The Document Foundation",
		"adobe-acrobat": "Adobe Inc.", "python-3.14": "Python Software Foundation",
		"python-3.13": "Python Software Foundation", "python-3.12": "Python Software Foundation", "python-3.11": "Python Software Foundation",
		// Medidos na assinatura dos MSI (node-v22.23.5-x64.msi e o JRE 8u512 do Temurin, 17/11/2026).
		"nodejs-22": "OpenJS Foundation",
	}
	wantProcs := map[string]string{"vscode": "Code.exe", "mozilla-firefox": "firefox.exe", "mozilla-firefox-esr": "firefox.exe",
		"7zip": "7zFM.exe,7zG.exe", "notepad-plus-plus": "notepad++.exe", "libreoffice": "soffice.exe",
		"adobe-acrobat": "Acrobat.exe,AcroRd32.exe", "python-3.14": "python.exe,pythonw.exe", "python-3.13": "python.exe,pythonw.exe",
		"python-3.12": "python.exe,pythonw.exe", "python-3.11": "python.exe,pythonw.exe", "nodejs-22": "node.exe"}
	for id := range want {
		if strings.HasPrefix(id, "temurin-") {
			wantSigners[id] = "Eclipse Foundation"
			wantProcs[id] = "java.exe,javaw.exe"
		}
	}
	if !maps.Equal(signers, wantSigners) {
		t.Errorf("assinantes padrão: %v", signers)
	}
	// Processos (Aula 14.6b, o VS Code medido no job 33: Code.exe aberto, Inno código 5; Aula
	// 15.10, os demais programas que o patchd instala e que travam arquivos quando abertos).
	procs := map[string]string{}
	for _, a := range m.For("windows") {
		if a.Install != nil && len(a.Install.Processes) > 0 {
			procs[a.ID] = strings.Join(a.Install.Processes, ",")
		}
	}
	if !maps.Equal(procs, wantProcs) {
		t.Errorf("processos padrão: %v", procs)
	}
	regra := func(extra string) string {
		return `{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "minimum", "match": "x", "min_version": "1"` + extra + `}]}`
	}
	for entrada, trecho := range map[string]string{
		regra(`, "install": {"winget": "Chrome"}`):                                                                                                                            "fora da forma Fabricante.Programa",
		regra(`, "install": {"winget": "Google.Chrome", "type": "msix"}`):                                                                                                     `install.type "msix"`,
		regra(`, "install": {"winget": "Google.Chrome", "scope": "user"}`):                                                                                                    "unknown field",
		regra(`, "install": {"winget": "Google.Chrome", "processes": ["C:\\x\\chrome.exe"]}`):                                                                                 "não é o nome de um executável",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "minimum", "match": "x", "min_version": "1", "install": {"winget": "a.b"}}]}`:                         "no macOS, install leva installomator",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "minimum", "match": "x", "min_version": "1", "install": {"installomator": "Chrome"}}]}`:               "no macOS, install leva installomator",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "minimum", "match": "x", "min_version": "1", "install": {"installomator": "a", "winget": "a.b"}}]}`:   "leva só installomator",
		`{"version": 1, "apps": [{"id": "x", "os": "macos", "category": "eol", "match": "x", "install": {"installomator": "a"}}]}`:                                            "exige categoria feed",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "minimum", "match": "x", "min_version": "1", "install": {"installomator": "a", "winget": "a.b"}}]}`: "installomator só vale para macos",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "eol", "match": "x", "install": {"winget": "a.b"}}]}`:                                               "exige categoria feed, minimum ou lifecycle",
		// As fontes novas: Evergreen (com filtro), a segunda fonte e o endoflife.date.
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "feed", "match": "x", "source": {"type": "evergreen", "id": "a/b"}}]}`:                                    "nome do aplicativo no Evergreen",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "feed", "match": "x", "source": {"type": "winget", "id": "a.b", "filter": {"Channel": "Stable"}}}]}`:      "filter só vale para a fonte evergreen",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "feed", "match": "x", "source": {"type": "evergreen", "id": "A", "filter": {"Channel": "a,b"}}}]}`:        "filter",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "minimum", "match": "x", "min_version": "1", "check": {"type": "evergreen", "id": "A"}}]}`:                "só vale na categoria feed",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "feed", "match": "x", "source": {"type": "winget", "id": "a.b"}, "check": {"type": "nada", "id": "A"}}]}`: "check: fonte",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "lifecycle", "match": "x"}]}`:                                                                             "exige lifecycle",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "lifecycle", "match": "x", "lifecycle": "python", "source": {"type": "winget", "id": "a.b"}}]}`:           "não tem source",
		`{"version": 1, "apps": [{"id": "x", "os": "windows", "category": "eol", "match": "x", "lifecycle": "Python"}]}`:                                                            "em minúsculas",
		// Aula 20.5 (F2): assinatura exigida ou o motivo de não ter.
		regra(`, "install": {"winget": "Google.Chrome"}`):                                                 "install exige signer",
		regra(`, "install": {"winget": "Google.Chrome", "unsigned_reason": "  "}`):                        "install exige signer",
		regra(`, "install": {"winget": "Google.Chrome", "signer": "Google LLC", "unsigned_reason": "x"}`): "escolha um",
		regra(`, "install": {"winget": "Google.Chrome", "unsigned_reason": "a\nb"}`):                      "uma linha",
	} {
		if _, err := Parse([]byte(entrada)); err == nil || !strings.Contains(err.Error(), trecho) {
			t.Errorf("%s: %v (queria %q)", entrada, err, trecho)
		}
	}
	if _, err := Parse([]byte(regra(`, "install": {"winget": "Empresa.Sistema", "signer": "Empresa\tLtda"}`))); err == nil {
		t.Error("assinante com tabulação devia ser recusado")
	}
	if _, err := Parse([]byte(regra(`, "install": {"winget": "Empresa.Sistema", "type": "msi", "signer": "Empresa Ltda"}`))); err != nil {
		t.Errorf("regra local com install: %v", err)
	}
}

// A tabela do guia do Mac é a lista das regras: quem acrescenta um programa acrescenta lá, e quem tira, tira.
func TestProgramasDosMacsNoGuia(t *testing.T) {
	b, err := os.ReadFile("../../docs/macos.md")
	if err != nil {
		t.Fatal(err)
	}
	_, resto, _ := strings.Cut(string(b), "| Para | Programas |\n|---|---|\n")
	noGuia := map[string]bool{}
	for l := range strings.Lines(resto) {
		celulas := strings.Split(l, "|")
		if len(celulas) != 4 {
			break
		}
		for p := range strings.SplitSeq(celulas[2], ",") {
			noGuia[strings.TrimSpace(p)] = true
		}
	}
	m, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range m.For("macos") {
		if a.Install == nil {
			continue
		}
		if !noGuia[a.Name] {
			t.Errorf("%s não está na tabela de docs/macos.md", a.Name)
		}
		delete(noGuia, a.Name)
	}
	for p := range noGuia {
		t.Errorf("%q está na tabela de docs/macos.md e não tem regra", p)
	}
}
