package macinstall

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// omni cria o omni.ja de um programa da Mozilla, com os arquivos dados.
func omni(t *testing.T, arq string, arquivos map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(arq), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(arq)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for nome, texto := range arquivos {
		w, err := z.Create(nome)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(texto))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
}

// O Firefox e o Thunderbird são atualizados no idioma que já está no Mac, e não no da pessoa que está com a sessão aberta, nem em inglês.
func TestMantemOIdioma(t *testing.T) {
	const firefox, thunderbird = "https://download.mozilla.org/?product=firefox-pkg-latest-ssl&os=osx&lang=", "https://download.mozilla.org/?product=thunderbird-latest&os=osx&lang="
	const noFirefox, noThunderbird = "/Applications/Firefox.app/Contents/Resources/", "/Applications/Thunderbird.app/Contents/Resources/"
	type jars map[string]map[string]string
	for _, c := range []struct {
		nome, rotulo string
		jars         jars
		quer         string
	}{
		{"em português", "firefoxpkg_intl", jars{noFirefox + "browser/omni.ja": {"update.locale": "pt-BR"}}, firefox + "pt-BR"},
		{"em inglês, num Mac em português", "firefoxpkg_intl", jars{noFirefox + "browser/omni.ja": {"update.locale": "en-US\n"}}, firefox + "en-US"},
		{"no outro arquivo", "firefoxpkg_intl", jars{noFirefox + "browser/omni.ja": {"outro": "x"}, noFirefox + "omni.ja": {"update.locale": "de"}}, firefox + "de"},
		{"só a lista de idiomas", "thunderbird_intl", jars{noThunderbird + "omni.ja": {"res/multilocale.txt": "pt-BR,en-US"}}, thunderbird + "pt-BR"},
		{"o idioma de outro programa não conta", "thunderbird_intl", jars{noFirefox + "browser/omni.ja": {"update.locale": "pt-BR"}}, ""},
		{"sem o Firefox", "firefoxpkg_intl", nil, ""},
		{"sem dizer o idioma", "firefoxpkg_intl", jars{noFirefox + "omni.ja": {"outro": "pt-BR"}}, ""},
		{"arquivo mexido", "firefoxpkg_intl", jars{noFirefox + "browser/omni.ja": {"update.locale": "pt-BR'; touch /tmp/x; '"}}, ""},
		{"outro rótulo", "googlechromepkg", jars{noFirefox + "browser/omni.ja": {"update.locale": "pt-BR"}}, ""},
	} {
		t.Run(c.nome, func(t *testing.T) {
			e, p, _ := montar(t)
			e.Root, p.Args = t.TempDir(), []string{c.rotulo}
			for arq, arquivos := range c.jars {
				omni(t, filepath.Join(e.Root, arq), arquivos)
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
	// Um omni.ja estragado não segura a atualização: ela segue sem o idioma.
	e, p, _ := montar(t)
	e.Root, p.Args = t.TempDir(), []string{"firefoxpkg_intl"}
	arq := filepath.Join(e.Root, noFirefox, "omni.ja")
	if err := os.MkdirAll(filepath.Dir(arq), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arq, []byte("não é um zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Install(t.Context(), 4, p); err != nil {
		t.Errorf("arquivo estragado: %v", err)
	}
}
