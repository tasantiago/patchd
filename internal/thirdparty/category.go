package thirdparty

import (
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A categoria padrão de um programa na loja da Central (protocol.StoreCategories), quando a
// oferta não escolhe outra: a dos programas do catálogo do patchd e, para os incluídos pelo
// painel, a que o nome do pacote sugere (zoom, vlc, gimp...). Sem pista: "outros".

var storeByID = map[string]string{
	"google-chrome": "navegadores", "mozilla-firefox": "navegadores", "mozilla-firefox-esr": "navegadores",
	"adobe-acrobat": "escritorio", "libreoffice": "escritorio",
	"7zip": "utilitarios", "notepad-plus-plus": "utilitarios",
	"vscode": "desenvolvimento", "powershell-7": "desenvolvimento",
	"google-drive": "utilitarios", "microsoft-windows-app": "utilitarios",
	// Os da lista do Linux que o nome não explica.
	"chromium": "navegadores", "corretor-portugues": "escritorio", "evince": "escritorio", "okular": "escritorio", "pdfarranger": "escritorio", "xournalpp": "escritorio", "kdenlive": "multimidia",
	"deja-dup": "utilitarios", "ferramentas-de-rede": "utilitarios", "filezilla": "utilitarios", "flameshot": "utilitarios", "gnome-disks": "utilitarios", "gparted": "utilitarios", "hplip": "utilitarios",
	"openconnect": "utilitarios", "openvpn": "utilitarios", "pastas-de-rede": "utilitarios", "remmina": "utilitarios", "simple-scan": "utilitarios", "wireshark": "utilitarios", "zenity": "utilitarios", "leitor-da-tela": "utilitarios",
}

// As pistas pelo identificador (o do catálogo ou o que o painel gerou do nome), na ordem.
var storeHints = []struct {
	category string
	words    []string
}{
	{"navegadores", []string{"chrome", "firefox", "edge", "brave", "opera", "vivaldi", "browser", "navegador"}},
	{"comunicacao", []string{"zoom", "teams", "slack", "skype", "webex", "whatsapp", "telegram", "thunderbird", "outlook", "jitsi", "discord", "signal"}},
	{"escritorio", []string{"office", "word", "excel", "pdf", "acrobat", "foxit", "libreoffice", "openoffice", "onlyoffice", "sumatra", "powerpoint", "onenote", "notion", "drawio"}},
	{"multimidia", []string{"vlc", "gimp", "inkscape", "audacity", "obs", "spotify", "paint", "krita", "irfanview", "handbrake", "media", "video", "audio", "player", "figma", "canva"}},
	{"desenvolvimento", []string{"python", "node", "nodejs", "temurin", "jdk", "java", "git", "vscode", "code", "putty", "winscp", "dbeaver", "postman", "powershell", "sql", "github", "iterm2", "docker"}},
	{"utilitarios", []string{"7zip", "zip", "rar", "notepad", "jre", "runtime", "redist", "vcredist", "keepass", "greenshot", "everything", "treesize", "anydesk", "teamviewer",
		"rustdesk", "onedrive", "dropbox", "nextcloud", "keka", "unarchiver", "cyberduck", "keepassxc", "bitwarden", "1password", "tailscale", "citrix"}},
	{"sistemas", []string{"irpf", "receita", "sistema", "esocial", "sped", "certificado", "token", "assinador", "pje"}},
}

// DefaultStoreCategory: a categoria do programa na loja quando a oferta não escolhe.
func DefaultStoreCategory(appID string) string {
	if c, ok := storeByID[appID]; ok {
		return c
	}
	id := strings.ToLower(appID)
	// O runtime do Java é utilitário; o JDK, desenvolvimento (a pista do "jre" vem antes).
	if strings.HasPrefix(id, "temurin-") && strings.HasSuffix(id, "-jre") {
		return "utilitarios"
	}
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '.' || r == '_' })
	for _, h := range storeHints {
		for _, w := range h.words {
			for _, p := range parts {
				if p == w || len(w) >= 5 && strings.HasPrefix(p, w) {
					return h.category
				}
			}
		}
	}
	return protocol.StoreOther
}
