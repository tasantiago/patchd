package winmedia

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/credential"
)

// O passo que guarda o agente, rodado pelo cmd de verdade, com o Windows e o ProgramData em pastas do teste. A imagem da casa pode ter vindo com o agente já
// registrado, ou instalado sem rede: nos dois casos, a identidade de lá não pode ir para este computador, e o resto da pasta fica.
func TestImagemQueTrouxeOAgente(t *testing.T) {
	const espera = "offline-enrollment.json"
	for nome, veio := range map[string][]string{"sem agente": nil, "registrado": {credential.FileName, credential.BoxKeyFile}, "instalado sem rede": {espera}} {
		t.Run(nome, func(t *testing.T) {
			dir := t.TempDir()
			pen, dados, win := filepath.Join(dir, "pen"), filepath.Join(dir, "dados", "patchd"), filepath.Join(dir, "win")
			for _, d := range []string{pen, dados, win} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for p, c := range pacote(t, Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11 Pro", Agent: []byte("msi")}) {
				p = filepath.Join(pen, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(c), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range append(slices.Clone(veio), "outro.txt") {
				if err := os.WriteFile(filepath.Join(dados, f), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c := exec.Command("cmd", "/c", filepath.Join(pen, "patchd", "agente.cmd"), pen)
			c.Env = append(os.Environ(), "WINDIR="+win, "ProgramData="+filepath.Dir(dados))
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			sobrou, err := os.ReadDir(dados)
			if err != nil || len(sobrou) != 1 || sobrou[0].Name() != "outro.txt" {
				t.Errorf("sobrou na pasta do agente: %v %v", sobrou, err)
			}
			nota, err := os.ReadFile(filepath.Join(pen, "patchd", "instalacao.txt"))
			if err != nil || strings.Contains(string(nota), "a identidade dele saiu") != (len(veio) > 0) || !strings.Contains(string(nota), "agente guardado") {
				t.Errorf("instalacao.txt: %q %v", nota, err)
			}
			fim, err := os.ReadFile(filepath.Join(win, "Setup", "Scripts", "SetupComplete.cmd"))
			if err != nil || !strings.Contains(string(fim), `if exist "%~dp0patchd.cmd" call "%~dp0patchd.cmd"`) {
				t.Errorf("SetupComplete.cmd: %q %v", fim, err)
			}
			for _, f := range []string{"patchd-agente.msi", "patchd.cmd"} {
				if _, err := os.Stat(filepath.Join(win, "Setup", "Scripts", f)); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

// O confere.cmd rodado pelo cmd de verdade, com cada resultado que a conferência pode dar. Só o número combinado deixa seguir; com a imagem da casa, o disco certo chega
// ao aplica.cmd. O defeito que este teste segura: num .cmd, um "set" antes de ler o errorlevel o apaga, e tudo parava.
func TestConferenciaDecideQuemSegue(t *testing.T) {
	kit := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11", Agent: []byte("msi")}
	propria := kit
	propria.Own, propria.Answer.Index = true, 1
	apaga, apagaPropria := kit, propria
	apaga.Answer.WipeDisk0, apagaPropria.Answer.WipeDisk0 = true, true
	semSerie := propria
	semSerie.Serial = ""
	for _, c := range []struct {
		nome  string
		k     Kit
		sai   int
		disco string // o que chega ao aplica.cmd; vazio: não chega
		segue bool   // o instalador da Microsoft segue
		marca bool   // o pen drive guardou que ia apagar, antes de seguir
		corta string // o arquivo que chegou pela metade ao pen drive
	}{
		{"mídia da Microsoft, conferido", kit, 77, "", true, false, ""}, {"mídia da Microsoft, recusado", kit, 1, "", false, false, ""}, {"mídia da Microsoft não conhece o 100", kit, 100, "", false, false, ""},
		{"apagar sem perguntar", apaga, 77, "", true, true, ""}, {"apagar sem perguntar, recusado", apaga, 1, "", false, false, ""}, {"apagar com a imagem da casa", apagaPropria, 77, "0", false, true, ""},
		{"imagem da casa, disco 0", propria, 77, "0", false, false, ""}, {"imagem da casa, escolheu o 0", propria, 100, "0", false, false, ""}, {"imagem da casa, escolheu o 3", propria, 103, "3", false, false, ""},
		{"imagem da casa, recusado", propria, 1, "", false, false, ""}, {"imagem da casa, sem o cscript", propria, 9009, "", false, false, ""}, {"imagem da casa, tudo certo não basta", propria, 0, "", false, false, ""},
		{"sem série, escolheu o 1", semSerie, 101, "1", false, false, ""}, {"sem série, recusado", semSerie, 1, "", false, false, ""},
		{"mídia da Microsoft, agente cortado", kit, 77, "", false, false, "patchd/patchd-agente.msi"}, {"apagar sem perguntar, resposta cortada", apaga, 77, "", false, false, "autounattend.xml"},
		{"sem série, a imagem cortada", semSerie, 101, "", false, false, "patchd/resposta.xml"},
	} {
		t.Run(strings.ReplaceAll(c.nome, ",", ""), func(t *testing.T) { // a vírgula iria para o nome da pasta, e o cmd corta nela
			t.Parallel()
			pen := t.TempDir()
			arquivos := pacote(t, c.k)
			arquivos["patchd/confere.vbs"] = fmt.Sprintf("WScript.Quit %d\r\n", c.sai)
			if de, ok := arquivos["patchd/aplica.cmd"]; ok { // o de mentira, com o tamanho do de verdade, que a conferência confere
				novo := "@echo off\r\n> %1\\aplicou.txt echo disco=%2\r\nexit 0\r\n" // o redirecionamento antes: em "echo 0> x", o cmd lê "0>"
				arquivos["patchd/aplica.cmd"] = novo + strings.Repeat(" ", len(de)-len(novo))
			}
			if c.corta != "" {
				arquivos[c.corta] = arquivos[c.corta][:1]
			}
			for p, conteudo := range arquivos {
				p = filepath.Join(pen, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(conteudo), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// Quem para fica parado, à espera de alguém: o prazo o encerra.
			ctx, cancela := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancela()
			cmd := exec.CommandContext(ctx, "cmd", "/c", filepath.Join(pen, "patchd", "confere.cmd"), pen)
			cmd.WaitDelay = time.Second
			tecla, _, err := os.Pipe() // aberta e muda: o pause espera
			if err != nil {
				t.Fatal(err)
			}
			defer tecla.Close()
			cmd.Stdin = tecla
			out, err := cmd.CombinedOutput()
			b, _ := os.ReadFile(filepath.Join(pen, "aplicou.txt"))
			if _, err := os.Stat(filepath.Join(pen, "patchd", "inicio.txt")); (err == nil) != c.marca {
				t.Errorf("a marca de que ia apagar: %v, quero %v", err, c.marca)
			}
			quer := ""
			if c.disco != "" {
				quer = "disco=" + c.disco
			}
			if g := strings.TrimSpace(string(b)); g != quer {
				t.Errorf("o aplica.cmd recebeu %q, quero %q; tela: %s", g, quer, out)
			}
			parou := ctx.Err() != nil
			if quer := !c.segue && c.disco == ""; parou != quer || (!parou && err != nil) {
				t.Errorf("parou=%v (%v), quero %v; tela: %s", parou, err, quer, out)
			}
			if c.corta != "" && !strings.Contains(string(out), "o arquivo "+strings.ReplaceAll(c.corta, "/", `\`)+" falta, ou nao esta inteiro") {
				t.Errorf("parou sem dizer que arquivo: %s", out)
			}
			if parou && !strings.Contains(string(out), "NADA FOI APAGADO") {
				t.Errorf("parou sem dizer: %s", out)
			}
		})
	}
}
