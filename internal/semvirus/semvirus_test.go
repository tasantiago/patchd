// Package semvirus guarda uma regra do projeto (docs/antivirus.md): o que roda nos computadores não pode parecer um vírus. Só tem o teste.
package semvirus

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// proibidas: os textos que as regras de detecção procuram dentro de um executável, em minúsculas. Um programa que os tem, mesmo para se defender
// deles, parece o próprio ataque.
var proibidas = map[string]string{
	"encodedcommand":                "o comando do PowerShell vai às claras (internal/cmdexec)",
	"frombase64string":              "nada chega embrulhado ao computador",
	"downloadstring":                "o agente baixa pelo servidor, e não pelo PowerShell",
	"downloadfile":                  "idem",
	"invoke-expression":             "idem",
	"invoke-webrequest":             "idem",
	"bitsadmin":                     "idem",
	"certutil":                      "idem",
	"mshta":                         "a lista do vigia vai pelo resumo de cada palavra (internal/sensor/words.go)",
	"regsvr32":                      "idem",
	"scrobj":                        "idem",
	"psexec":                        "o Windows se instala pelo .msi (docs/instalar-no-windows.md)",
	"mimikatz":                      "nem o nome",
	"sekurlsa":                      "nem o nome",
	"vssadmin":                      "as cópias de sombra se leem pelo WMI",
	"wbadmin":                       "os backups se leem pelo registro de eventos",
	"disablerealtimemonitoring":     "o agente não mexe no antivírus",
	"add-mppreference":              "idem",
	"set-mppreference":              "idem",
	"virtualallocex":                "o agente não escreve na memória de outro programa",
	"createremotethread":            "idem",
	"setwindowshookex":              "o agente não escuta o teclado",
	"getasynckeystate":              "idem",
	"entry]\ntype=application\nnam": "a assinatura do Ekoms, no ClamAV: o nome vem antes do tipo (cmd/agent/userapp_unix.go)",
	"ipc$":                          "a regra pública do EternalRomance casa com ele; o compartilhamento se reconhece pelo tipo (internal/sensor/shares.go)",
}

// inteiras: as que só valem sozinhas, porque fazem parte de outras palavras.
var inteiras = map[string]string{
	"bypass": "a política do PowerShell é RemoteSigned: roda o que o agente gravou (internal/scriptexec)",
	"-enc":   "o comando do PowerShell vai às claras",
}

// TestOQueVaiParaOComputadorNaoPareceVirus lê os textos de todo o código que entra no agente e na Central, nos três sistemas.
func TestOQueVaiParaOComputadorNaoPareceVirus(t *testing.T) {
	arquivos := map[string]bool{}
	for _, sistema := range []string{"windows", "linux", "darwin"} {
		var out []byte
		for volta := 1; ; volta++ { // o go list baixa o que é só do outro sistema, e a rede do CI às vezes falha
			cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", `{{if .Module}}{{if .Module.Main}}{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{end}}{{end}}`, "./cmd/agent", "./cmd/app",
				"./internal/winmedia", "./internal/linuxmedia") // e os scripts do pen drive de instalação
			cmd.Dir = filepath.Join("..", "..")
			cmd.Env = append(os.Environ(), "GOOS="+sistema, "GOARCH=amd64", "CGO_ENABLED=0")
			var falha strings.Builder
			cmd.Stderr = &falha
			var err error
			if out, err = cmd.Output(); err == nil {
				break
			}
			if volta == 3 {
				t.Fatalf("go list para o %s: %v: %s", sistema, err, falha.String())
			}
		}
		for nome := range strings.Lines(strings.ReplaceAll(string(out), "\r", "")) {
			if nome = strings.TrimSpace(nome); nome != "" {
				arquivos[nome] = true
			}
		}
	}
	if len(arquivos) < 400 {
		t.Fatalf("poucos arquivos: %d", len(arquivos))
	}
	set := token.NewFileSet()
	for nome := range arquivos {
		f, err := parser.ParseFile(set, nome, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			s = strings.ToLower(s)
			for p, porque := range proibidas {
				if strings.Contains(s, p) {
					t.Errorf("%s: %q: %s", set.Position(lit.Pos()), p, porque)
				}
			}
			if porque := inteiras[strings.TrimSpace(s)]; porque != "" {
				t.Errorf("%s: %q: %s", set.Position(lit.Pos()), s, porque)
			}
			return true
		})
	}
}
