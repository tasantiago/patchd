package macinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

const rotulosDoGIMP = `#!/bin/zsh
case $label in
gimp)
    name="GIMP"
    type="dmg"
    ;;
gimpminusculo)
    name="Gimp"
    type="dmg"
    ;;
gimpsempre)
    name="GIMP"
    type="dmg"
    blockingProcesses=( NONE )
    ;;
calculado)
    name="Programa ${versao}"
    type="dmg"
    ;;
*)
esac
`

// O processo do GIMP é "gimp", e o Installomator procura "GIMP": sem a conferência do agente, ele trocaria o programa aberto.
func TestProgramaAbertoPeloExecutavel(t *testing.T) {
	const gimp = "/Applications/GIMP.app/Contents/MacOS/gimp"
	for _, c := range []struct {
		nome, rotulo, exe, processos string
		semPs                        bool
		adia                         bool
	}{
		{"aberto", "gimp", "gimp\n", "/sbin/launchd\n" + gimp + "\n/usr/libexec/opendirectoryd\n", false, true},
		{"aberto, e o rótulo escreve o nome de outro jeito", "gimpminusculo", "gimp\n", gimp + "\n", false, true},
		{"fechado", "gimp", "gimp\n", "/sbin/launchd\n", false, false},
		{"aberto de outra pasta: não é o que será trocado", "gimp", "gimp\n", "/Users/ana.souza/Applications/GIMP.app/Contents/MacOS/gimp\n", false, false},
		{"só um ajudante dele", "gimp", "gimp\n", "/Applications/GIMP.app/Contents/MacOS/gimp-debug-tool\n/Applications/GIMP.app/Contents/Helpers/gimp\n", false, false},
		{"não está instalado", "gimp", "", gimp + "\n/Applications/GIMP.app/Contents/MacOS/file does not exist\n", false, false},
		{"o Info.plist aponta para fora", "gimp", "../../../../bin/zsh\n", "/bin/zsh\n", false, false},
		{"o rótulo não diz o nome", "calculado", "gimp\n", gimp + "\n", false, false},
		{"o rótulo diz que pode ser trocado aberto", "gimpsempre", "gimp\n", gimp + "\n", false, false},
		{"o macOS não responde", "gimp", "gimp\n", "", true, false},
	} {
		t.Run(c.nome, func(t *testing.T) {
			soma := sha256.Sum256([]byte(rotulosDoGIMP))
			p := jobs.ThirdPartyParams{App: "gimp", Version: "3.2.8", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(rotulosDoGIMP)), Installer: jobs.InstallerInstallomator, Args: []string{c.rotulo}}
			instalou, leu := false, ""
			e := &Executor{Dir: t.TempDir(), Shell: "/bin/zsh", Root: t.TempDir(),
				Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
					return io.Copy(w, strings.NewReader(rotulosDoGIMP))
				},
				Run: func(_ context.Context, nome string, args []string, _ io.Writer) ([]byte, int, error) {
					switch nome {
					case pmsetPath:
						return nil, 0, nil
					case plutilPath:
						leu = args[len(args)-1]
						if c.exe == "" {
							return []byte("file does not exist"), 1, nil
						}
						return []byte(c.exe), 0, nil
					case psPath:
						if c.semPs {
							return nil, -1, errors.New("prazo")
						}
						if !slices.Equal(args, []string{"-axww", "-o", "comm="}) {
							t.Errorf("ps %q", args)
						}
						return []byte(c.processos), 0, nil
					}
					instalou = true
					return []byte("All done!"), 0, nil
				}}
			_, err := e.Install(t.Context(), 1, p)
			if instalou == c.adia {
				t.Errorf("chamou o Installomator: %v", instalou)
			}
			if (c.rotulo == "calculado" || c.rotulo == "gimpsempre") && leu != "" {
				t.Errorf("não havia o que conferir, e leu %q", leu)
			}
			if !c.adia {
				if err != nil {
					t.Errorf("%v", err)
				}
				return
			}
			// Na tela, o nome do programa; para o agente vigiar, o caminho que ele achou.
			var aberto *jobs.OpenError
			if !errors.Is(err, jobs.ErrRetry) || !errors.As(err, &aberto) || !strings.EqualFold(err.Error()[strings.Index(err.Error(), "programa aberto"):], "programa aberto (GIMP)") {
				t.Fatalf("%v", err)
			}
			if len(aberto.Names) != 1 || !strings.EqualFold(aberto.Names[0], gimp) || !strings.EqualFold(leu, "/Applications/GIMP.app/Contents/Info.plist") {
				t.Errorf("vigia %q, leu %q", aberto.Names, leu)
			}
		})
	}
}

// A vigia compara o mesmo caminho que a conferência achou. Pelo nome, o pgrep o leria como uma expressão, e um programa com parênteses no
// nome pareceria fechado: o pedido iria e voltaria a cada minuto.
func TestVigiaPeloCaminho(t *testing.T) {
	const exe = "/Applications/Catalogador (beta).app/Contents/MacOS/Catalogador (beta)"
	processos, codigo, erro := "/sbin/launchd\n"+exe+"\n", 0, error(nil)
	run := func(_ context.Context, nome string, _ []string, _ io.Writer) ([]byte, int, error) {
		if nome == pgrepPath {
			return nil, 1, nil
		}
		return []byte(processos), codigo, erro
	}
	confere := func(quando string, aberto, falha bool, nomes ...string) {
		t.Helper()
		if got, err := Open(t.Context(), nomes, run); got != aberto || (err != nil) != falha {
			t.Errorf("%s: %t %v", quando, got, err)
		}
	}
	confere("aberto", true, false, exe)
	confere("aberto, depois de um que fechou", true, false, "/Applications/Prancheta.app/Contents/MacOS/Prancheta", "Slack", exe)
	processos = "/sbin/launchd\n" + exe + " Helper\n"
	confere("fechado, com um ajudante", false, false, exe)
	processos, codigo = "", 1
	confere("o ps falhou", false, true, exe)
	erro = errors.New("prazo")
	confere("sem o ps", false, true, exe)

	if err := (&jobs.OpenError{Names: []string{exe, "Slack"}}).Error(); err != "programa aberto (Catalogador (beta), Slack)" {
		t.Error(err)
	}
}
