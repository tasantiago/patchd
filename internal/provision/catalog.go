package provision

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Product é um sistema do catálogo: qual instalador ele usa, e desde que versão esse instalador lê a resposta que o patchd escreve.
type Product struct {
	ID, Label, Kind string
	Since           string // vazio: qualquer uma
	words           []string
}

// Products: o catálogo. Uma distribuição nova entra aqui, com o instalador dela.
var Products = []Product{
	{"windows-11", "Windows 11", KindWindows, "", []string{"windows 11"}},
	{"windows-10", "Windows 10", KindWindows, "", []string{"windows 10"}},
	{"windows-server", "Windows Server", KindWindows, "", []string{"windows server"}},
	{"ubuntu", "Ubuntu Desktop", KindUbuntu, "23.04", []string{"ubuntu"}}, // antes, a mídia da área de trabalho trazia o Ubiquity
	{"ubuntu-server", "Ubuntu Server", KindUbuntu, "20.04", []string{"ubuntu server"}},
	{"debian", "Debian", KindDebian, "11", []string{"debian"}},
	{"fedora", "Fedora", KindKickstart, "38", []string{"fedora"}},
	{"rhel", "Red Hat Enterprise Linux", KindKickstart, "8", []string{"rhel", "red hat"}},
	{"rocky", "Rocky Linux", KindKickstart, "8", []string{"rocky"}},
	{"alma", "AlmaLinux", KindKickstart, "8", []string{"alma"}},
	{"oracle", "Oracle Linux", KindKickstart, "8", []string{"oracle"}},
	{"centos-stream", "CentOS Stream", KindKickstart, "9", []string{"centos"}},
	{"derivado", "Outro Linux (Mint, Zorin, Pop!_OS, openSUSE...)", KindOther, "", []string{"mint", "zorin", "pop!_os", "opensuse"}},
}

// ProductOf: o produto; o segundo é falso quando ele não está no catálogo.
func ProductOf(id string) (Product, bool) {
	for _, p := range Products {
		if p.ID == id {
			return p, true
		}
	}
	return Product{}, false
}

// guessProduct: o que o nome e a edição dizem, para as imagens de antes do catálogo. Vazio: não dizem, ou dizem mais de um.
func guessProduct(kind string, texts ...string) (id string) {
	s, best := " "+strings.ToLower(strings.Join(texts, " "))+" ", 0
	for _, p := range Products {
		for _, w := range p.words {
			if i := strings.Index(s, " "+w); i < 0 || p.Kind != kind && kind != KindOther {
				continue
			}
			switch {
			case strings.HasPrefix(p.ID, "ubuntu") && strings.HasPrefix(id, "ubuntu"), len(id) == 0:
				if len(w) > best {
					id, best = p.ID, len(w)
				}
			case id != p.ID:
				return ""
			}
		}
	}
	return id
}

// checkProduct: o produto, a versão e o instalador combinam. Um engano aqui só apareceria com o computador já na bancada, ou depois de apagado.
func (i Image) checkProduct() error {
	if i.Kind == KindOther { // quem instala é outra ferramenta: o patchd só acompanha
		return nil
	}
	p, ok := ProductOf(i.Product)
	switch {
	case !ok:
		return errors.New("escolha o sistema da imagem na lista")
	case p.Kind == KindOther:
		return fmt.Errorf("%s: o instalador não lê os arquivos que o patchd escreve. Escolha “Outra ferramenta” e acompanhe a ficha sem o pen drive", p.Label)
	case p.Kind != i.Kind:
		return fmt.Errorf("%s com o instalador “%s” não funciona: o dele é “%s”", p.Label, KindLabel(i.Kind), KindLabel(p.Kind))
	case p.Since != "" && i.Version != "" && older(i.Version, p.Since):
		return fmt.Errorf("%s %s: o pen drive serve da versão %s em diante", p.Label, i.Version, p.Since)
	}
	return nil
}

// older compara o começo numérico de uma versão ("22.04.5 LTS", "9") com a mínima. O que não começa por número não se compara.
func older(v, since string) bool {
	parts := func(s string) (out [2]int, ok bool) {
		s, _, _ = strings.Cut(strings.TrimSpace(s), " ")
		for i, x := range strings.SplitN(s, ".", 3) {
			n, err := strconv.Atoi(x)
			if err != nil || i > 1 {
				break
			}
			out[i], ok = n, true
		}
		return out, ok
	}
	a, ok := parts(v)
	b, _ := parts(since)
	return ok && (a[0] < b[0] || a[0] == b[0] && a[1] < b[1])
}

// releases: o ID que cada distribuição escreve no /etc/os-release.
var releases = map[string]string{"ubuntu": "ubuntu", "ubuntu-server": "ubuntu", "debian": "debian", "fedora": "fedora", "rhel": "rhel", "rocky": "rocky", "alma": "almalinux", "oracle": "ol",
	"centos-stream": "centos"}

// Matches: o sistema que voltou é o que a imagem instala. Falso só com certeza: outra família, outra distribuição, outra versão principal, outro Windows.
func (i Image) Matches(family, id, name, version string) bool {
	if family != i.OS {
		return false
	}
	p, ok := ProductOf(i.Product)
	if !ok {
		return true
	}
	if i.OS == Windows {
		return p.Kind != KindWindows || strings.Contains(strings.ToLower(name), strings.ToLower(p.Label))
	}
	if want := releases[p.ID]; want == "" || id == "" {
		return true
	} else if want != id {
		return false
	}
	major := func(s string) string {
		s = strings.TrimSpace(s)
		return s[:len(s)-len(strings.TrimLeft(s, "0123456789"))]
	}
	a, b := major(i.Version), major(version)
	return a == "" || b == "" || a == b
}
