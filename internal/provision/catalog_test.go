package provision

import (
	"strings"
	"testing"
)

// T09 e A11: a combinação que não funciona é recusada na hora de cadastrar, e o texto diz qual é e qual seria a certa.
func TestCatalogoRecusaOQueNaoCombina(t *testing.T) {
	for nome, c := range map[string]struct {
		kind, produto, versao string
		erro                  []string // vazio: aceita
	}{
		"preseed no Ubuntu":            {KindDebian, "ubuntu", "24.04", []string{"Ubuntu Desktop", "Debian", "o dele é “Ubuntu"}},
		"kickstart no Debian":          {KindKickstart, "debian", "13", []string{"Debian", "o dele é “Debian”"}},
		"autoinstall no Rocky":         {KindUbuntu, "rocky", "10", []string{"Rocky Linux"}},
		"Windows num instalador Linux": {KindUbuntu, "windows-11", "", []string{"Windows 11"}},
		"derivado sem perfil":          {KindUbuntu, "derivado", "22", []string{"Outra ferramenta"}},
		"Ubuntu de antes do Subiquity": {KindUbuntu, "ubuntu", "22.04.5 LTS", []string{"22.04.5 LTS", "23.04 em diante"}},
		"RHEL 7":                       {KindKickstart, "rhel", "7.9", []string{"8 em diante"}},
		"fora da lista":                {KindDebian, "slackware", "15", []string{"na lista"}},
		"sem dizer":                    {KindDebian, "", "", []string{"na lista"}},
		"Ubuntu Server 22.04":          {KindUbuntu, "ubuntu-server", "22.04.5 LTS", nil},
		"Ubuntu 24.04":                 {KindUbuntu, "ubuntu", "24.04", nil},
		"RHEL 10.1":                    {KindKickstart, "rhel", "10.1", nil},
		"Debian sem versão":            {KindDebian, "debian", "", nil},
		"Debian pelo nome":             {KindDebian, "debian", "trixie", nil},
		"Windows 11":                   {KindWindows, "windows-11", "25H2", nil},
		"outra ferramenta":             {KindOther, "derivado", "22", nil},
		"outra ferramenta, sem dizer":  {KindOther, "", "", nil},
	} {
		i := Image{Name: "Imagem da casa", Kind: c.kind, Product: c.produto, Version: c.versao, OS: KindOS(c.kind)}
		if i.OS == "" {
			i.OS = Linux
		}
		i.Normalize()
		err := i.Validate()
		if (err == nil) != (len(c.erro) == 0) {
			t.Errorf("%s: %v", nome, err)
		}
		for _, x := range c.erro {
			if err != nil && !strings.Contains(err.Error(), x) {
				t.Errorf("%s: %q sem %q", nome, err, x)
			}
		}
	}
}

// As imagens de antes do catálogo ganham o produto pelo nome, quando ele não deixa dúvida.
func TestProdutoPeloNome(t *testing.T) {
	for nome, c := range map[string]struct{ kind, quer string }{
		"Windows 11 Pro 25H2, padrão": {KindWindows, "windows-11"}, "Ubuntu 26.04": {KindUbuntu, "ubuntu"}, "Ubuntu Server 24.04": {KindUbuntu, "ubuntu-server"},
		"Fedora 45 Workstation": {KindKickstart, "fedora"}, "RHEL 10": {KindKickstart, "rhel"}, "Padrão da casa": {KindWindows, ""},
		"Rocky ou Alma": {KindKickstart, ""}, "Ubuntu da casa": {KindDebian, ""}, "Linux Mint 22": {KindOther, "derivado"},
	} {
		if g := guessProduct(c.kind, nome, ""); g != c.quer {
			t.Errorf("%s: %q, quero %q", nome, g, c.quer)
		}
	}
	for _, p := range Products {
		if p.Kind != KindOther && KindOS(p.Kind) == "" || p.Label == "" {
			t.Errorf("%s: sem instalador ou sem nome", p.ID)
		}
	}
}

// O que voltou é o que a imagem instala? Só se diz que não com o que se sabe.
func TestSistemaQueVoltou(t *testing.T) {
	for _, c := range []struct {
		produto, versao      string
		familia, id, nome, v string
		quer                 bool
	}{
		{"ubuntu", "24.04.2 LTS", Linux, "ubuntu", "Ubuntu", "24.04", true},
		{"ubuntu-server", "", Linux, "ubuntu", "Ubuntu", "24.04", true},
		{"ubuntu", "24.04", Linux, "debian", "Debian GNU/Linux", "13", false},
		{"ubuntu", "24.04", Linux, "ubuntu", "Ubuntu", "22.04", false},
		{"debian", "13", Linux, "debian", "Debian GNU/Linux", "", true}, // a de testes não diz a versão
		{"rhel", "9.4", Linux, "rhel", "Red Hat Enterprise Linux", "9.6", true},
		{"alma", "9", Linux, "almalinux", "AlmaLinux", "9.6", true},
		{"alma", "9", Linux, "rocky", "Rocky Linux", "9.6", false},
		{"oracle", "9", Linux, "ol", "Oracle Linux Server", "9.6", true},
		{"windows-11", "25H2", Windows, "windows", "Windows 11 Pro", "10.0.26200", true},
		{"windows-11", "", Windows, "windows", "Windows 10 Pro", "10.0.19045", false},
		{"derivado", "22", Linux, "linuxmint", "Linux Mint", "22", true},
		{"", "", Linux, "fedora", "Fedora Linux", "45", true},   // a de antes do catálogo
		{"fedora", "45", Linux, "", "Fedora Linux", "45", true}, // o agente não disse qual é
		{"fedora", "45", Windows, "windows", "Windows 11 Pro", "", false},
	} {
		if g := (Image{OS: imagemOS(c.produto), Product: c.produto, Version: c.versao}).Matches(c.familia, c.id, c.nome, c.v); g != c.quer {
			t.Errorf("%s %s voltou como %s %s: %v", c.produto, c.versao, c.nome, c.v, g)
		}
	}
}

func imagemOS(produto string) string {
	if strings.HasPrefix(produto, "windows") {
		return Windows
	}
	return Linux
}
