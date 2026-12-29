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
