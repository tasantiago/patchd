package installomator

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// O formato do script de verdade: um rótulo por bloco, ou vários com o mesmo bloco.
const scriptDeTeste = `#!/bin/zsh --no-rcs
label=$1
case $label in
longversion)
    printlog "Installomater: version $VERSION ($VERSIONDATE)" REQ
    exit 0
    ;;
valuesfromarguments)
    # no action necessary, all values should be provided in arguments
    ;;

# label descriptions start here
figma)
    name="Figma"
    type="zip"
    if [[ $(arch) == "arm64" ]]; then
        downloadURL="https://desktop.exemplo.local/mac-arm/Figma.zip"
    fi
    case $(arch) in
        arm64) x=1 ;;
    esac
    expectedTeamID="T8RA8NE3B7"
    ;;
firefoxpkg|\
firefoxpkg_intl)
    name="Firefox"
    type="pkg"
    ;;
firefox)
    name="Firefox"
    type="dmg"
    blockingProcesses=( firefox )
    ;;
vpnexemplo)
    name="VPN Exemplo"
    type="pkg"
    blockingProcesses=( NONE )
    ;;
vpnexemplo2)
    name="VPN Exemplo 2"
    type="pkg"
    blockingProcesses=( "NONE" )
    ;;
zoom)
    # o nome do pacote não é o do aplicativo
    name="Zoom"
    appName="zoom.us.app"
    type="pkg"
    ;;
microsoftoffice365)
    name="MicrosoftOffice365"
    type="updateronly"
    ;;
calculado)
    name="Programa ${versao}"
    type="dmg"
    ;;
whatsapp)
    name="WhatsApp"
    type="dmg"
    ;;
*)
    # unknown label
    name="Fora da lista"
    ;;
esac
depois)
    name="Depois da lista"
    ;;
`

func TestRotulos(t *testing.T) {
	l := Labels([]byte(scriptDeTeste))
	quer := []Label{{"figma", "Figma", false}, {"firefox", "Firefox", false}, {"firefoxpkg", "Firefox", false}, {"firefoxpkg_intl", "Firefox", false},
		{"vpnexemplo", "VPN Exemplo", true}, {"vpnexemplo2", "VPN Exemplo 2", true}, {"whatsapp", "WhatsApp", false}, {"zoom", "zoom.us", false}}
	if !slices.Equal(l, quer) {
		t.Errorf("rótulos: %v", l)
	}
	por := ByApp(l)
	if got := por[AppKey("FIREFOX")]; !slices.Equal(got, []string{"firefox", "firefoxpkg", "firefoxpkg_intl"}) {
		t.Errorf("do Firefox: %v", got)
	}
	if got := por[AppKey("\u200eWhatsApp")]; !slices.Equal(got, []string{"whatsapp"}) {
		t.Errorf("com a marca de direção no nome: %v", got)
	}
	if got := por[AppKey("zoom.us")]; !slices.Equal(got, []string{"zoom"}) {
		t.Errorf("do nome do aplicativo, e não do pacote: %v", got)
	}
	// O rótulo com o nome do programa vem antes de um mais curto.
	if got := ByApp([]Label{{ID: "ff", App: "Fire Fox"}, {ID: "firefox", App: "Fire Fox"}})["fire fox"]; got[0] != "firefox" {
		t.Errorf("ordem: %v", got)
	}
	if Labels([]byte("#!/bin/sh\necho outro script\n")) != nil {
		t.Error("um script sem a lista de rótulos deu rótulos")
	}
}

// Só se lê do cache o script com o SHA-256 da versão.
func TestRotulosDoCache(t *testing.T) {
	dir := t.TempDir()
	h := sha256.Sum256([]byte(scriptDeTeste))
	s := Script{Version: "10.10", SHA256: hex.EncodeToString(h[:])}
	if _, err := ReadLabels(dir, s); err == nil {
		t.Error("sem o arquivo")
	}
	arq := filepath.Join(dir, FileName(s.SHA256))
	if err := os.WriteFile(arq, []byte(scriptDeTeste), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := ReadLabels(dir, s); err != nil || len(l) != 8 {
		t.Errorf("%v %v", l, err)
	}
	if err := os.WriteFile(arq, []byte(strings.Replace(scriptDeTeste, "Figma", "Outro", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLabels(dir, s); err == nil || !strings.Contains(err.Error(), "não confere") {
		t.Errorf("trocado: %v", err)
	}
}
