package provision

import (
	"strings"
	"testing"
)

const listaDism = `
Ferramenta de Gerenciamento e Manutenção de Imagens de Implantação
Versão: 10.0.26100.5074

Detalhes da imagem : D:\sources\install.wim

Índice : 1
Nome : Windows 11 Home
Descrição : Windows 11 Home
Tamanho : 18.000.000.000 bytes

Índice : 6
Nome : Windows 11 Pro
Descrição : Windows 11 Pro
Tamanho : 18.500.000.000 bytes

A operação foi concluída com êxito.
`

const detalheDism = `
Deployment Image Servicing and Management tool
Version: 10.0.26100.1

Details for image : D:\sources\install.wim

Index : 6
Name : Windows 11 Pro
WIM Bootable : No
Architecture : %ARQ%
Version : 10.0.26200
ServicePack Build : 6584
Edition : Professional
`

const treeinfo = `[checksums]
images/boot.iso = sha256:aa

[general]
arch = x86_64
family = Red Hat Enterprise Linux
name = Red Hat Enterprise Linux 9.4
version = 9.4

[tree]
arch = x86_64
`

// O que cada mídia diz de si, como sai do comando ou do arquivo.
func TestLerAMidia(t *testing.T) {
	m, err := ReadMedia(strings.ReplaceAll(listaDism+strings.ReplaceAll(detalheDism, "%ARQ%", "x64"), "\n", "\r\n"))
	if err != nil || len(m.Images) != 2 || m.Images[0] != (MediaImage{Index: 1, Name: "Windows 11 Home"}) || m.Images[1] != (MediaImage{Index: 6, Name: "Windows 11 Pro", Arch: "amd64", Version: "10.0.26200"}) {
		t.Errorf("a lista com o detalhe: %+v %v", m, err)
	}
	if m, err := ReadMedia("ImageIndex       : 1\nImageName        : Padrao da casa\nArchitecture     : 9\n"); err != nil || len(m.Images) != 1 || m.Images[0].Arch != "amd64" || m.String() != "uma imagem: Padrao da casa" {
		t.Errorf("do PowerShell: %+v %v", m, err)
	}
	for texto, quer := range map[string]Media{
		`Ubuntu 24.04.3 LTS "Noble Numbat" - Release amd64 (20250805.1)`:                         {Product: "ubuntu", Name: "Ubuntu", Version: "24.04.3", Arch: "amd64"},
		`Ubuntu-Server 24.04.3 LTS "Noble Numbat" - Release arm64 (20250805)`:                    {Product: "ubuntu-server", Name: "Ubuntu-Server", Version: "24.04.3", Arch: "arm64"},
		`Debian GNU/Linux 13.1.0 "Trixie" - Official amd64 NETINST with firmware 20250906-10:21`: {Product: "debian", Name: "Debian GNU/Linux", Version: "13.1.0", Arch: "amd64"},
		`Linux Mint 22.1 "Xia" - Release amd64 20250110`:                                         {Product: "derivado", Name: "Linux Mint", Version: "22.1", Arch: "amd64"},
		treeinfo: {Product: "rhel", Name: "Red Hat Enterprise Linux", Version: "9.4", Arch: "amd64"},
		"[general]\nfamily = Rocky Linux\nversion = 10.0\narch = aarch64\n": {Product: "rocky", Name: "Rocky Linux", Version: "10.0", Arch: "arm64"},
	} {
		if m, err := ReadMedia(texto); err != nil || m.Images != nil || m.Product != quer.Product || m.Name != quer.Name || m.Version != quer.Version || m.Arch != quer.Arch {
			t.Errorf("%.40s: %+v %v", texto, m, err)
		}
	}
	for _, ruim := range []string{"", "oi", "Versão: 10.0.26100.1", "Index : mil", "[general]\n", "Erro: 2\nO sistema não pode encontrar o arquivo especificado."} {
		if m, err := ReadMedia(ruim); err == nil {
			t.Errorf("%q: aceitou %+v", ruim, m)
		}
	}
}

func TestCadastroContraAMidia(t *testing.T) {
	com := func(arq string) string { return strings.ReplaceAll(listaDism+detalheDism, "%ARQ%", arq) }
	win := Image{Name: "Windows da casa", OS: Windows, Kind: KindWindows, Product: "windows-11", Edition: "windows 11 pro", Media: com("x64")}
	own := win
	own.Edition, own.Answer = "Windows 11 Pro", Answer{Own: true, Index: 6}
	ubu := Image{Name: "Ubuntu novo", OS: Linux, Kind: KindUbuntu, Media: `Ubuntu 24.04.3 LTS "Noble" - Release amd64 (1)`}
	for nome, c := range map[string]struct {
		base Image
		muda func(*Image)
		erro string // vazio: vale
		tem  string // a versão que fica
	}{
		"a edição está":              {base: win, tem: "25H2"},
		"a edição não está":          {base: win, muda: func(i *Image) { i.Edition = "Windows 11 Enterprise" }, erro: "Ela tem: 1, Windows 11 Home; 6, Windows 11 Pro"},
		"sem edição, com duas":       {base: win, muda: func(i *Image) { i.Edition = "" }, erro: "em branco"},
		"outra arquitetura":          {base: win, muda: func(i *Image) { i.Media = com("arm64") }, erro: "é para arm64"},
		"32 bits":                    {base: win, muda: func(i *Image) { i.Media = com("x86") }, erro: "é para x86"},
		"o número existe":            {base: own, tem: "25H2"},
		"o número não existe":        {base: own, muda: func(i *Image) { i.Answer.Index = 2 }, erro: "número 2 não está"},
		"uma só preenche a edição":   {base: win, muda: func(i *Image) { i.Edition, i.Media = "", "Index : 1\nName : Windows 11 Pro\n" }},
		"mídia de Linux no Windows":  {base: win, muda: func(i *Image) { i.Media = ubu.Media }, erro: "é do Linux"},
		"o sistema vem da mídia":     {base: ubu, tem: "24.04.3"},
		"a versão com menos detalhe": {base: ubu, muda: func(i *Image) { i.Version = "24.04 LTS" }, tem: "24.04 LTS"},
		"outra versão":               {base: ubu, muda: func(i *Image) { i.Version = "26.04" }, erro: "da versão 24.04.3"},
		"outro sistema":              {base: ubu, muda: func(i *Image) { i.Product = "ubuntu-server" }, erro: "a mídia é do Ubuntu Desktop"},
		"derivado":                   {base: ubu, muda: func(i *Image) { i.Media = `Linux Mint 22.1 "Xia" - Release amd64 1` }, erro: "Escolha “Outra ferramenta”"},
		"texto que não diz nada":     {base: ubu, muda: func(i *Image) { i.Media = "nada" }, erro: "não reconheci"},
		"sem a mídia":                {base: ubu, muda: func(i *Image) { i.Media, i.Version = "", "26.04" }, tem: "26.04"},
	} {
		i := c.base
		if c.muda != nil {
			c.muda(&i)
		}
		i.Normalize()
		err := i.Validate()
		if c.erro == "" && (err != nil || c.tem != "" && i.Version != c.tem) || c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro)) {
			t.Errorf("%s: %v (versão %q)", nome, err, i.Version)
		}
	}
}
