package macinstall

import (
	"os"
	"path/filepath"
	"regexp"
)

// O Firefox tem um instalador para cada idioma. O rótulo firefoxpkg_intl escolhe o da pessoa que está com a sessão aberta; sem ninguém,
// ou com o Mac num idioma e o Firefox em outro, a atualização trocaria o idioma dele, e a pessoa abriria o navegador em inglês. Quando já
// há um Firefox no Mac, o pedido vai com o endereço do idioma dele. (O rótulo do Thunderbird, thunderbird_intl, já faz isso sozinho.)
const (
	firefoxLabel  = "firefoxpkg_intl"
	firefoxLocale = "/Applications/Firefox.app/Contents/Resources/locale.ini"
	firefoxURL    = "https://download.mozilla.org/?product=firefox-pkg-latest-ssl&os=osx&lang="
)

// installedLocale: "locale=pt-BR" no locale.ini. Só o que tem a forma de um idioma: o valor entra num argumento que o Installomator avalia.
var installedLocale = regexp.MustCompile(`(?m)^locale=([a-z]{2,3}(?:-[A-Za-z]{2,8})?)\s*$`)

// keepLanguage: os argumentos que mantêm o idioma do programa instalado; nenhum quando não há o que manter.
func keepLanguage(root, label string) []string {
	if label != firefoxLabel {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(root, firefoxLocale)) // #nosec G304 -- caminho fixo
	if err != nil {
		return nil
	}
	m := installedLocale.FindSubmatch(b)
	if m == nil {
		return nil
	}
	return []string{"downloadURL='" + firefoxURL + string(m[1]) + "'"}
}
