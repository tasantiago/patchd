package provision

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// MaxMedia: o texto que a mídia dá sobre ela mesma. Uma ISO da Microsoft tem 11 edições; com o detalhe de cada uma, cabe folgado.
const MaxMedia = 20000

// Media é o que a mídia diz dela: o patchd não recebe o arquivo, que tem vários GB. A pessoa cola o que o próprio sistema mostra (a saída do dism, o .disk/info do
// Ubuntu e do Debian, o .treeinfo do Fedora e do RHEL), e o engano aparece no cadastro, e não com o computador já apagado.
type Media struct {
	Images  []MediaImage // Windows: o que há dentro do .wim
	Product string       // Linux: do catálogo; vazio quando não se reconhece
	Name    string       // e como a mídia se chama
	Version string
	Arch    string // "amd64", "arm64", ou o que ela disser
}

// MediaImage é uma imagem dentro do .wim.
type MediaImage struct {
	Index               int
	Name, Arch, Version string // Arch e Version só com o detalhe daquela imagem
}

var (
	// "Ubuntu-Server 24.04.3 LTS "Noble Numbat" - Release amd64 (20250805)", "Debian GNU/Linux 13.1.0 "Trixie" - Official amd64 NETINST ..."
	diskInfo  = regexp.MustCompile(`^(\D+?)\s+(\d+(?:\.\d+)*)\b.* - .*\b(amd64|arm64|i386)\b`)
	mediaArch = map[string]string{"x64": "amd64", "amd64": "amd64", "x86_64": "amd64", "9": "amd64", "arm64": "arm64", "aarch64": "arm64", "12": "arm64", "x86": "x86", "i386": "x86", "0": "x86"}
	// O dism fala a língua do Windows; o Get-WindowsImage, inglês.
	mediaKeys = map[string]string{"index": "n", "índice": "n", "indice": "n", "imageindex": "n", "name": "nome", "nome": "nome", "imagename": "nome", "architecture": "arq", "arquitetura": "arq", "version": "versao", "versão": "versao"}
	// builds: a versão do Windows pelo número que o .wim traz.
	builds = map[string]string{"19045": "22H2", "22621": "22H2", "22631": "23H2", "26100": "24H2", "26200": "25H2", "17763": "2019", "20348": "2022"}
)

// ReadMedia lê o que a pessoa colou.
func ReadMedia(s string) (m Media, err error) {
	section := ""
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if d := diskInfo.FindStringSubmatch(l); d != nil && len(m.Images) == 0 {
			m.Name, m.Version, m.Arch = d[1], d[2], mediaArch[d[3]]
			continue
		}
		if strings.HasPrefix(l, "[") {
			section = strings.ToLower(strings.Trim(l, "[]"))
			continue
		}
		if section != "" { // o .treeinfo
			k, v, _ := strings.Cut(l, "=")
			switch k, v = strings.ToLower(strings.TrimSpace(k)), Line(v); section + "." + k {
			case "general.family", "release.name", "product.name":
				m.Name = cmp.Or(m.Name, v)
			case "general.version", "release.version", "product.version":
				m.Version = cmp.Or(m.Version, v)
			case "general.arch", "tree.arch":
				m.Arch = cmp.Or(m.Arch, mediaArch[v], v)
			}
			continue
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		key, v := mediaKeys[strings.ToLower(strings.TrimSpace(k))], Line(v)
		if key == "n" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 99 {
				return m, errors.New("não entendi o número de uma das imagens")
			}
			// O detalhe de uma, colado depois da lista, completa a que já está nela.
			at := slices.IndexFunc(m.Images, func(x MediaImage) bool { return x.Index == n })
			if at < 0 {
				at, m.Images = len(m.Images), append(m.Images, MediaImage{Index: n})
			} else {
				x := m.Images[at]
				m.Images = append(slices.Delete(m.Images, at, at+1), x)
				at = len(m.Images) - 1
			}
			continue
		}
		if len(m.Images) == 0 {
			continue // o cabeçalho do dism também tem uma versão: a dele
		}
		switch x := &m.Images[len(m.Images)-1]; key {
		case "nome":
			x.Name = v
		case "arq":
			x.Arch = cmp.Or(mediaArch[strings.ToLower(v)], v)
		case "versao":
			x.Version = v
		}
	}
	slices.SortFunc(m.Images, func(a, b MediaImage) int { return a.Index - b.Index })
	if len(m.Images) == 0 && (m.Name == "" || m.Version == "") {
		return m, errors.New("não reconheci o que a mídia diz: cole a saída inteira do comando, ou o conteúdo inteiro do arquivo")
	}
	if len(m.Images) == 0 {
		m.Product = guessProduct(KindOther, strings.ReplaceAll(m.Name, "-", " "))
	}
	return m, nil
}

// String: numa linha, para a tela.
func (m Media) String() string {
	switch len(m.Images) {
	case 0:
		return strings.Join(slices.DeleteFunc([]string{m.Name, m.Version, m.Arch}, func(s string) bool { return s == "" }), " ")
	case 1:
		return fmt.Sprintf("uma imagem: %s", m.Images[0].Name)
	}
	return fmt.Sprintf("%d imagens dentro do arquivo", len(m.Images))
}

// chosen: a imagem do .wim que a ficha vai instalar.
func (m Media) chosen(i Image) (MediaImage, bool) {
	for _, x := range m.Images {
		if i.Answer.Own && x.Index == i.Answer.Index || !i.Answer.Own && strings.EqualFold(x.Name, i.Edition) {
			return x, true
		}
	}
	return MediaImage{}, false
}

// fromMedia completa o que ficou em branco com o que a mídia diz.
func (i *Image) fromMedia() {
	m, err := ReadMedia(i.Media)
	if i.Media == "" || err != nil {
		return
	}
	if len(m.Images) == 0 {
		i.Product, i.Version = cmp.Or(i.Product, m.Product), cmp.Or(i.Version, m.Version)
		return
	}
	if len(m.Images) == 1 && !i.Answer.Own {
		i.Edition = cmp.Or(i.Edition, m.Images[0].Name)
	}
	if x, ok := m.chosen(*i); ok && i.Version == "" {
		if p := strings.Split(x.Version, "."); len(p) > 2 {
			i.Version = builds[p[2]]
		}
	}
}

// checkMedia: o cadastro e a mídia dizem a mesma coisa.
func (i Image) checkMedia() error {
	if i.Media == "" {
		return nil
	}
	m, err := ReadMedia(i.Media)
	if err != nil {
		return err
	}
	if windows := len(m.Images) > 0; windows != (i.OS == Windows) {
		return fmt.Errorf("a mídia é do %s, e o instalador escolhido não", map[bool]string{true: "Windows", false: "Linux"}[windows])
	}
	arch := m.Arch
	if len(m.Images) > 0 {
		x, ok := m.chosen(i)
		if !ok {
			var l []string
			for _, x := range m.Images {
				l = append(l, fmt.Sprintf("%d, %s", x.Index, cmp.Or(x.Name, "sem nome")))
			}
			what := fmt.Sprintf("a edição “%s”", i.Edition)
			if i.Answer.Own {
				what = fmt.Sprintf("a imagem de número %d", i.Answer.Index)
			} else if i.Edition == "" {
				what = "a edição, que está em branco"
			}
			return fmt.Errorf("%s não está na mídia. Ela tem: %s", what, strings.Join(l, "; "))
		}
		arch = x.Arch
	} else {
		if p, _ := ProductOf(i.Product); m.Product != "" && m.Product != i.Product {
			q, _ := ProductOf(m.Product)
			return fmt.Errorf("a mídia é do %s, e o cadastro diz %s", q.Label, cmp.Or(p.Label, "outro sistema"))
		}
		if !sameVersion(i.Version, m.Version) {
			return fmt.Errorf("a mídia é da versão %s, e o cadastro diz %s", m.Version, i.Version)
		}
	}
	if arch != "" && arch != i.Arch {
		return fmt.Errorf("a mídia é para %s, e o cadastro diz %s", arch, i.Arch)
	}
	return nil
}

// sameVersion: "24.04" e "24.04.3" são a mesma, uma dita com mais detalhe. O que não começa por número não se compara.
func sameVersion(a, b string) bool {
	a, _, _ = strings.Cut(a, " ")
	if a == "" || b == "" || a[0] < '0' || a[0] > '9' {
		return true
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	n := min(len(x), len(y))
	return slices.Equal(x[:n], y[:n])
}
