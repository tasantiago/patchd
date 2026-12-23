package macinstall

import (
	"archive/zip"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// O Firefox e o Thunderbird têm um instalador para cada idioma, e os rótulos do Installomator escolhem o da pessoa que está com a sessão
// aberta. Sem ninguém, ou com o Mac num idioma e o programa em outro, a atualização trocaria o idioma dele, e a pessoa abriria o navegador
// em inglês. Quando o programa já está no Mac, o pedido vai com o endereço do idioma dele.
var mozillaApps = map[string]struct{ app, url string }{
	"firefoxpkg_intl":  {"/Applications/Firefox.app", "https://download.mozilla.org/?product=firefox-pkg-latest-ssl&os=osx&lang="},
	"thunderbird_intl": {"/Applications/Thunderbird.app", "https://download.mozilla.org/?product=thunderbird-latest&os=osx&lang="},
}

// localeForm: o valor entra num argumento que o Installomator avalia, e só passa o que tem a forma de um idioma ("pt-BR", "de").
var localeForm = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,8})?$`)

// keepLanguage: os argumentos que mantêm o idioma do programa instalado; nenhum quando não há o que manter.
func keepLanguage(root, label string) []string {
	m, ok := mozillaApps[label]
	if !ok {
		return nil
	}
	lang := installedLanguage(filepath.Join(root, m.app))
	if lang == "" {
		return nil
	}
	return []string{"downloadURL='" + m.url + lang + "'"}
}

// installedLanguage lê o idioma de um programa da Mozilla. Ele fica dentro do omni.ja, que é um zip.
func installedLanguage(app string) string {
	for _, f := range []struct{ jar, name string }{{"browser/omni.ja", "update.locale"}, {"omni.ja", "update.locale"}, {"omni.ja", "res/multilocale.txt"}} {
		if l := localeIn(filepath.Join(app, "Contents/Resources", f.jar), f.name); l != "" {
			return l
		}
	}
	return ""
}

func localeIn(jar, name string) string {
	z, err := zip.OpenReader(jar)
	if err != nil {
		return ""
	}
	defer z.Close()
	f, err := z.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return ""
	}
	lang, _, _ := strings.Cut(string(b), ",") // o multilocale.txt pode trazer mais de um; o primeiro é o do programa
	if lang = strings.TrimSpace(lang); !localeForm.MatchString(lang) {
		return ""
	}
	return lang
}
