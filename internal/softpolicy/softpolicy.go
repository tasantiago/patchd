// Package softpolicy diz quais programas a instituição não autoriza (docs/programas-nao-
// autorizados.md): a lista é do admin, por nome e fabricante; aqui ficam a regra e a comparação
// com o inventário. Nada é removido sozinho.
package softpolicy

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rule é uma linha da lista.
type Rule struct {
	ID        int64
	Name      string // o programa; ver Match
	Publisher string // vazio: qualquer fabricante
	OS        string // windows, linux, darwin; vazio: qualquer sistema
	Reason    string // por que não pode, para quem atende
}

const (
	maxText   = 120
	maxReason = 300
	minName   = 3
)

// Clean arruma e confere a regra.
func (r Rule) Clean() (Rule, error) {
	one := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	r.Name, r.Publisher, r.Reason = one(r.Name), one(r.Publisher), one(r.Reason)
	switch {
	case letters(r.Name) < minName:
		return r, errors.New("diga o nome do programa com pelo menos 3 letras ou números")
	case utf8.RuneCountInString(r.Name) > maxText || utf8.RuneCountInString(r.Publisher) > maxText:
		return r, errors.New("o nome e o fabricante têm até 120 caracteres")
	case r.Publisher != "" && letters(r.Publisher) < 2:
		return r, errors.New("o fabricante precisa de pelo menos 2 letras")
	case utf8.RuneCountInString(r.Reason) > maxReason:
		return r, errors.New("o motivo tem até 300 caracteres")
	case r.OS != "" && !slices.Contains([]string{"windows", "linux", "darwin"}, r.OS):
		return r, errors.New("sistema desconhecido")
	}
	return r, nil
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// Match diz se a regra pega o programa. Sem asterisco, o texto vale como palavra inteira em
// qualquer parte do nome ("AnyDesk" pega "AnyDesk 8.0", e "VNC" não pega "RealVNC"); com
// asterisco, o texto descreve o nome todo ("*VNC*"). Maiúsculas não importam.
func (r Rule) Match(os, name, publisher string) bool {
	return (r.OS == "" || r.OS == os) && matchText(r.Name, name) && (r.Publisher == "" || matchText(r.Publisher, publisher))
}

func matchText(pattern, s string) bool {
	pattern, s = fold(pattern), fold(s)
	if !strings.Contains(pattern, "*") {
		return hasWords(s, pattern)
	}
	parts := strings.Split(pattern, "*")
	first, last := parts[0], parts[len(parts)-1]
	if !strings.HasPrefix(s, first) || len(s) < len(first)+len(last) || !strings.HasSuffix(s, last) {
		return false
	}
	s = s[len(first) : len(s)-len(last)]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return true
}

func fold(s string) string {
	// O "µ" (U+00B5) e o "μ" (U+03BC) do µTorrent são o mesmo para quem lê.
	return strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(s), " ")), "\u00b5", "\u03bc")
}

// hasWords: sub aparece em s sem letra nem número encostado.
func hasWords(s, sub string) bool {
	for from := 0; sub != ""; {
		i := strings.Index(s[from:], sub)
		if i < 0 {
			return false
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+len(sub):])
		if !word(before) && !word(after) {
			return true
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		from = i + n
	}
	return false
}

func word(r rune) bool { return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

// Preset é um grupo de sugestões: a lista de cada instituição é dela; estas são as que mais
// aparecem em incidente, para começar sem digitar.
type Preset struct {
	ID, Label, Reason string
	Names             []string
}

// Presets: as sugestões, na ordem da tela.
var Presets = []Preset{
	{"remoto", "Acesso remoto de fora", "Acesso remoto sem controle da TI: é a porta mais usada em golpe de falso suporte.",
		[]string{"AnyDesk", "TeamViewer*", "Supremo Remote*", "Ammyy*", "UltraViewer", "AeroAdmin", "Splashtop*", "LogMeIn*", "HopToDesk", "RemotePC", "Radmin*"}},
	{"torrent", "Troca de arquivos (torrent)", "Troca de arquivos: direito autoral, banda da rede e programa contaminado.",
		[]string{"µTorrent", "uTorrent*", "BitTorrent*", "qBittorrent", "Vuze", "eMule", "Ares Galaxy*"}},
	{"ativador", "Ativadores e senhas", "Ativador ilegal ou programa que extrai senha: costuma vir com vírus.",
		[]string{"KMSpico*", "KMSAuto*", "KMS Tools*", "Cain & Abel", "Mimikatz*"}},
	{"vpn", "VPN e túnel particulares", "Abre um caminho para a rede interna, ou para fora dela, sem passar pelo firewall.",
		[]string{"Hola VPN*", "Hola Browser*", "NordVPN*", "ExpressVPN*", "ProtonVPN*", "Proton VPN*", "LogMeIn Hamachi", "ngrok*", "Psiphon*", "Tor Browser"}},
	{"minerador", "Mineração de moedas", "Gasta energia e processador, e quase sempre é invasão.",
		[]string{"NiceHash*", "XMRig*", "MinerGate*", "PhoenixMiner*"}},
}

// PresetByID acha o grupo.
func PresetByID(id string) (Preset, bool) {
	i := slices.IndexFunc(Presets, func(p Preset) bool { return p.ID == id })
	if i < 0 {
		return Preset{}, false
	}
	return Presets[i], true
}
