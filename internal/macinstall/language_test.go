package macinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// O Firefox é atualizado no idioma que já está no Mac, e não no da pessoa que está com a sessão aberta, nem em inglês.
func TestMantemOIdiomaDoFirefox(t *testing.T) {
	const endereco = "https://download.mozilla.org/?product=firefox-pkg-latest-ssl&os=osx&lang="
	for _, c := range []struct{ nome, rotulo, ini, quer string }{
		{"em português", "firefoxpkg_intl", "[locale]\nlocale=pt-BR\n", endereco + "pt-BR"},
		{"em inglês, num Mac em português", "firefoxpkg_intl", "[locale]\nlocale=en-US\n", endereco + "en-US"},
		{"idioma sem região", "firefoxpkg_intl", "locale=de", endereco + "de"},
		{"sem o Firefox", "firefoxpkg_intl", "", ""},
		{"arquivo de outro jeito", "firefoxpkg_intl", "[locale]\nidioma=pt-BR\n", ""},
		{"arquivo mexido", "firefoxpkg_intl", "[locale]\nlocale=pt-BR'; touch /tmp/x; '\n", ""},
		{"em duas linhas", "firefoxpkg_intl", "locale=pt-BR'\nlocale=x&y\n", ""},
		{"outro programa", "googlechromepkg", "[locale]\nlocale=pt-BR\n", ""},
	} {
		t.Run(c.nome, func(t *testing.T) {
			e, p, _ := montar(t)
			e.Root, p.Args = t.TempDir(), []string{c.rotulo}
			if c.ini != "" {
				arq := filepath.Join(e.Root, firefoxLocale)
				if err := os.MkdirAll(filepath.Dir(arq), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(arq, []byte(c.ini), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := e.Install(t.Context(), 3, p); err != nil {
				t.Fatal(err)
			}
			log, _ := os.ReadFile(filepath.Join(e.LogDir, "installomator-job-3.log"))
			_, arg, mandou := strings.Cut(strings.SplitN(string(log), "\n", 2)[0], " updateTool= ")
			if mandou != (c.quer != "") {
				t.Fatalf("argumentos: %s", log)
			}
			if !mandou {
				return
			}
			// O Installomator avalia o argumento (eval): o & do endereço não pode cortar o comando.
			out, err := exec.Command("/bin/sh", "-c", `eval $1; printf %s "$downloadURL"`, "sh", arg).CombinedOutput()
			if err != nil || string(out) != c.quer {
				t.Errorf("avaliado: %q %v, e devia ser %q", out, err, c.quer)
			}
		})
	}
}
