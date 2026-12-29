package linuxmedia

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// O espelho: de onde vêm os pacotes, quando a casa tem o dela. A confiança nunca é desligada para ele funcionar: no Ubuntu e no Debian, o APT confere a
// assinatura do arquivo da distribuição, venha de onde vier; no Fedora e no RHEL, o instalador não confere a dos pacotes, e por isso o espelho só vale por HTTPS.

var mirrorURL = regexp.MustCompile(`^https?://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?(/[A-Za-z0-9._~-]+)*/?$`)

// CheckMirror confere o endereço do espelho. A mensagem vai para a tela.
func CheckMirror(f Family, mirror string) error {
	switch {
	case mirror == "":
		return nil
	case len(mirror) > 300 || !mirrorURL.MatchString(mirror):
		return errors.New("o espelho é um endereço como https://espelho.exemplo.local/debian, sem usuário, senha nem interrogação")
	case f == Kickstart && !strings.HasPrefix(mirror, "https://"):
		return errors.New("no Fedora e no RHEL, o espelho tem de ser https://: o instalador deles não confere a assinatura dos pacotes, e por http qualquer um no caminho poderia trocá-los")
	}
	return nil
}

func (a Answer) mirror() string { return strings.TrimSuffix(a.Mirror, "/") }

// preseedMirror: as linhas do Debian. Sem espelho, o da distribuição.
func (a Answer) preseedMirror(p func(string, ...any)) {
	scheme, host, dir := "http", "deb.debian.org", "/debian"
	if u, err := url.Parse(a.mirror()); err == nil && u.Host != "" {
		scheme, host, dir = u.Scheme, u.Host, u.Path
		if dir == "" {
			dir = "/"
		}
	}
	p("d-i mirror/country string manual")
	if scheme == "https" {
		p("d-i mirror/protocol string https")
	}
	p("d-i mirror/%s/hostname string %s", scheme, host)
	p("d-i mirror/%s/directory string %s", scheme, dir)
	p("d-i mirror/%s/proxy string", scheme)
}

// autoinstallMirror: as do Ubuntu. Se o espelho não responde, a instalação para antes do disco: sem isto, ele instalaria só o que há na mídia, sem dizer.
func (a Answer) autoinstallMirror(p func(string, ...any)) {
	if a.Mirror == "" {
		return
	}
	p("  apt:")
	p("    mirror-selection:")
	p("      primary:")
	p("        - uri: %s", quoted(a.mirror()))
	p("    fallback: abort")
	p("    geoip: false")
}

// mirrorCA: as autoridades do sistema e, com ela, a da casa. Feito no %pre; a mídia não conhece a CA interna.
const mirrorCA = "/tmp/patchd-ca.pem"

// kickstartMirror: a origem da instalação, com o certificado conferido.
func (a Answer) kickstartMirror() string {
	return fmt.Sprintf("url --url=%s --sslcacert=file://%s", a.mirror(), mirrorCA)
}

// mirrorCheck roda antes de o instalador do Fedora e do RHEL tocar no disco: o espelho responde, com um certificado que vale, e tem o que instalar. Sem isto, ele
// só descobriria depois, e ficaria parado numa tela.
const mirrorCheck = `#!/bin/sh
# Confere o espelho dos pacotes, antes de tocar no disco. A CA da casa se junta as do instalador; nada deixa de ser conferido.
{{COMUM}}A=$(dirname "$0")
cat /etc/pki/tls/certs/ca-bundle.crt /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem "$A/ca.crt" 2>/dev/null > ` + mirrorCA + `
E=
for i in 1 2 3 4 5 6; do
  E=$(curl -fsSL -m 20 --cacert ` + mirrorCA + ` -o /dev/null '{{ESPELHO}}/.treeinfo' 2>&1) && exit 0
  sleep 5
done
MOTIVO="espelho dos pacotes: $E" sh "$A/sinal.sh" parou "$(cat /sys/class/dmi/id/product_serial 2>/dev/null)" >/dev/null
para "O ESPELHO DOS PACOTES NAO RESPONDEU COMO DEVIA." "{{ESPELHO}}: $(echo "$E" | tail -n 1 | cut -c1-120)"
`
