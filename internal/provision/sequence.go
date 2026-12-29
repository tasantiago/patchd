package provision

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A instalação pela ISO (docs/provisionamento-iso.md): um pen drive só para todos os computadores. Ele liga o ambiente da Microsoft (WinPE), fala com o
// servidor e mostra um código; quem está na frente dele escreve o código no painel, escolhe a sequência, e a imagem vem da pasta de rede do prédio.

// Sequence é o que se faz num computador, do disco vazio até os programas do setor.
type Sequence struct {
	ID        int64
	Name      string // "Windows 11 do atendimento"
	ImageID   int64  // uma imagem da casa (Answer.Own): os nomes, a conta e o domínio vêm dela
	File      string // o .wim, a partir da pasta de imagens: "win11\padrao.wim"
	Drivers   bool   // põe os drivers da pasta drivers\Fabricante\Modelo, se ela existir
	Standards []int64
	Active    bool
	UpdatedAt time.Time
	UpdatedBy string
}

// Share é uma pasta de rede com as imagens. Cada prédio pode ter a sua cópia, com os mesmos nomes dentro.
type Share struct {
	ID       int64
	Name     string   // o prédio, ou "todos"
	Path     string   // \\servidor\pasta
	Networks []string // as redes que a usam primeiro ("192.0.2.0/24"); vazio: quem escolhe é a pessoa
	User     string   // a conta que só lê a pasta
	Sealed   []byte   // a senha dela, fechada com a chave das integrações
	Active   bool

	UpdatedAt time.Time
	UpdatedBy string
}

// MaxNetworks: quantas redes uma pasta aceita.
const MaxNetworks = 40

var (
	// Sem o que o cmd, o net use ou o DISM interpretam: os caminhos vão para eles.
	sharePath = regexp.MustCompile(`^\\\\[A-Za-z0-9][A-Za-z0-9.-]{0,252}(\\[A-Za-z0-9_.$ -]{1,80}){1,8}$`)
	wimFile   = regexp.MustCompile(`(?i)^([A-Za-z0-9_][A-Za-z0-9_. -]{0,79}\\){0,6}[A-Za-z0-9_][A-Za-z0-9_. -]{0,79}\.wim$`)
	shareUser = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}\\[A-Za-z0-9][A-Za-z0-9._$-]{0,62}$|^[A-Za-z0-9][A-Za-z0-9._-]{0,62}@[A-Za-z0-9][A-Za-z0-9.-]{0,190}$`)
)

// Normalize limpa os campos.
func (s *Sequence) Normalize() {
	s.Name, s.File = Line(s.Name), strings.Trim(strings.ReplaceAll(Line(s.File), "/", `\`), `\`)
}

// Validate confere a sequência para a imagem dela.
func (s Sequence) Validate(i Image) error {
	if err := text("o nome da sequência", s.Name, 3, MaxImageName); err != nil {
		return err
	}
	switch {
	case i.ID == 0 || i.ID != s.ImageID:
		return errors.New("escolha a imagem")
	case i.Kind != KindWindows || !i.Answer.Own:
		return errors.New("a sequência da ISO instala uma imagem da casa (.wim): marque isso no cadastro da imagem")
	case i.Arch != "amd64":
		return errors.New("a ISO é para computadores de 64 bits comuns (amd64)")
	case !wimFile.MatchString(s.File) || strings.Contains(s.File, ".."):
		return errors.New(`diga o arquivo .wim a partir da pasta de imagens, sem acento, como win11\padrao.wim`)
	}
	return nil
}

// Normalize limpa os campos.
func (s *Share) Normalize() {
	s.Name, s.Path, s.User = Line(s.Name), strings.TrimRight(Line(s.Path), `\`), Line(s.User)
}

// Validate confere a pasta.
func (s Share) Validate() error {
	if err := text("o nome da pasta", s.Name, 3, MaxImageName); err != nil {
		return err
	}
	switch {
	case !sharePath.MatchString(s.Path) || strings.Contains(s.Path, ".."):
		return errors.New(`o caminho da pasta é o de rede, sem acento, como \\servidor.exemplo.local\imagens`)
	case !shareUser.MatchString(s.User):
		return errors.New(`a conta que lê a pasta leva o domínio, como EXEMPLO\leitura.imagens`)
	case len(s.Networks) > MaxNetworks:
		return fmt.Errorf("no máximo %d redes por pasta", MaxNetworks)
	}
	return nil
}

// CheckSharePassword confere a senha da conta da pasta: ela vai numa linha só.
func CheckSharePassword(p string) error {
	if p == "" || len(p) > 256 || strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errors.New("a senha da conta tem de 1 a 256 caracteres, numa linha só")
	}
	return nil
}

// ParseNetworks lê as redes, separadas por espaço, vírgula ou linha.
func ParseNetworks(s string) (out []string, err error) {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r <= ' ' }) {
		p, err := netip.ParsePrefix(f)
		if err != nil {
			return nil, fmt.Errorf("%q não é uma rede: escreva como 192.0.2.0/24", f)
		}
		if n := p.Masked().String(); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// Serves diz quantos bits a rede mais justa da pasta que contém ip tem; -1: nenhuma o contém.
func (s Share) Serves(ip netip.Addr) int {
	best := -1
	for _, n := range s.Networks {
		if p, err := netip.ParsePrefix(n); err == nil && p.Contains(ip.Unmap()) {
			best = max(best, p.Bits())
		}
	}
	return best
}

// ShareFor: a pasta do computador, pela rede em que ele está. 0: nenhuma a diz; com uma pasta só, é ela.
func ShareFor(l []Share, ip netip.Addr) int64 {
	id, best := int64(0), -1
	for _, s := range l {
		if n := s.Serves(ip); n > best {
			id, best = s.ID, n
		}
	}
	if id == 0 && len(l) == 1 {
		return l[0].ID
	}
	return id
}

// ChooseDisk prende a ficha ao disco que a pessoa confirmou no painel: só ele pode ser apagado sem perguntar.
func (o *Order) ChooseDisk(d Disk) { o.DiskID, o.DiskSeen = d.key(), &d }
