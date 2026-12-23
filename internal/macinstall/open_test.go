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
		{"fechado", "gimp", "gimp\n", "/sbin/launchd\n", false, false},
		{"aberto de outra pasta: não é o que será trocado", "gimp", "gimp\n", "/Users/ana.souza/Applications/GIMP.app/Contents/MacOS/gimp\n", false, false},
		{"só um ajudante dele", "gimp", "gimp\n", "/Applications/GIMP.app/Contents/MacOS/gimp-debug-tool\n/Applications/GIMP.app/Contents/Helpers/gimp\n", false, false},
		{"não está instalado", "gimp", "", gimp + "\n/Applications/GIMP.app/Contents/MacOS/file does not exist\n", false, false},
		{"o Info.plist aponta para fora", "gimp", "../../../../bin/zsh\n", "/bin/zsh\n", false, false},
		{"o rótulo não diz o nome", "calculado", "gimp\n", gimp + "\n", false, false},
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
			if c.rotulo != "gimp" && leu != "" {
				t.Errorf("sem saber qual é o programa, leu %q", leu)
			}
			if !c.adia {
				if err != nil {
					t.Errorf("%v", err)
				}
				return
			}
			var aberto *jobs.OpenError
			if !errors.Is(err, jobs.ErrRetry) || !errors.As(err, &aberto) || !slices.Equal(aberto.Names, []string{"gimp"}) {
				t.Errorf("%v", err)
			}
			if leu != "/Applications/GIMP.app/Contents/Info.plist" {
				t.Errorf("leu %q", leu)
			}
		})
	}
}
