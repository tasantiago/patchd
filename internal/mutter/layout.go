package mutter

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/x11"
)

// O teclado como o Wayland o conta: o texto do XKB, com o que cada tecla escreve em cada disposição.

var (
	keyBlock    = regexp.MustCompile(`(?s)\bkey\s*<[^>]*>\s*\{(.*?)\};`)
	groupLevels = regexp.MustCompile(`(?:symbols\[(?:Group)?(\d+)\]\s*=\s*)?\[([^\]]*)\]`)
)

// parseKeymap diz o que as teclas escrevem numa das disposições (a primeira é a 0), e em que nível, como o x11.Layout. nil: o texto não tem teclas.
func parseKeymap(text string, group int) map[x11.Keysym]int {
	_, text, _ = strings.Cut(text, "xkb_symbols")
	out := map[x11.Keysym]int{}
	for _, k := range keyBlock.FindAllStringSubmatch(text, -1) {
		var groups []string
		for _, g := range groupLevels.FindAllStringSubmatch(k[1], -1) {
			if n, _ := strconv.Atoi(cmp.Or(g[1], "1")); n == len(groups)+1 {
				groups = append(groups, g[2])
			}
		}
		if len(groups) == 0 {
			continue
		}
		for level, name := range strings.Split(groups[group%len(groups)], ",") { // uma tecla com menos disposições que o teclado dá a volta
			s := keysymNamed(strings.TrimSpace(name))
			if _, ok := out[s]; s != 0 && !ok {
				out[s] = level
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Os nomes dos sinais, na ordem dos números: o ASCII que não é letra nem número, e o Latin-1. As versões novas mudaram três, e as mais novas mandam
// o número. O sinal de igual dá o número do nome seguinte.
const (
	asciiNames = "=20 space exclam quotedbl numbersign dollar percent ampersand apostrophe parenleft parenright asterisk plus comma minus period slash " +
		"=3a colon semicolon less equal greater question at =5b bracketleft backslash bracketright asciicircum underscore grave =7b braceleft bar braceright asciitilde "
	latinNames = "=a0 nobreakspace exclamdown cent sterling currency yen brokenbar section diaeresis copyright ordfeminine guillemotleft notsign hyphen registered macron " +
		"=b0 degree plusminus twosuperior threesuperior acute mu paragraph periodcentered cedilla onesuperior masculine guillemotright onequarter onehalf threequarters questiondown " +
		"=c0 Agrave Aacute Acircumflex Atilde Adiaeresis Aring AE Ccedilla Egrave Eacute Ecircumflex Ediaeresis Igrave Iacute Icircumflex Idiaeresis " +
		"=d0 ETH Ntilde Ograve Oacute Ocircumflex Otilde Odiaeresis multiply Oslash Ugrave Uacute Ucircumflex Udiaeresis Yacute THORN ssharp " +
		"=e0 agrave aacute acircumflex atilde adiaeresis aring ae ccedilla egrave eacute ecircumflex ediaeresis igrave iacute icircumflex idiaeresis " +
		"=f0 eth ntilde ograve oacute ocircumflex otilde odiaeresis division oslash ugrave uacute ucircumflex udiaeresis yacute thorn ydiaeresis " +
		"=ab guillemetleft =ba ordmasculine =bb guillemetright "
	otherNames = "=20ac EuroSign =aa9 emdash endash =aae ellipsis =ac9 trademark =ad0 leftsinglequotemark rightsinglequotemark leftdoublequotemark rightdoublequotemark =ae6 enfilledcircbullet " +
		"=fe50 dead_grave dead_acute dead_circumflex dead_tilde dead_macron dead_breve dead_abovedot dead_diaeresis dead_abovering dead_doubleacute dead_caron dead_cedilla dead_ogonek"
)

var keysymNames = func() map[string]x11.Keysym {
	out := map[string]x11.Keysym{}
	var next uint64
	for _, w := range strings.Fields(asciiNames + latinNames + otherNames) {
		if hex, ok := strings.CutPrefix(w, "="); ok {
			next, _ = strconv.ParseUint(hex, 16, 32)
			continue
		}
		out[w] = x11.Keysym(next)
		next++
	}
	return out
}()

// keysymNamed: o sinal pelo nome ("ccedilla", "a", "7", "U1E7D") ou pelo número ("0xe7"). 0: não é dos que se digitam aqui.
func keysymNamed(name string) x11.Keysym {
	if r, n := utf8.DecodeRuneInString(name); n == len(name) && (r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
		return x11.KeysymOf(r)
	}
	if hex, ok := strings.CutPrefix(name, "0x"); ok {
		n, _ := strconv.ParseUint(hex, 16, 32)
		return x11.Keysym(n)
	}
	if s, ok := keysymNames[name]; ok {
		return s
	}
	if hex, ok := strings.CutPrefix(name, "U"); ok && len(hex) >= 4 {
		if n, err := strconv.ParseUint(hex, 16, 21); err == nil {
			return x11.KeysymOf(rune(n)) // #nosec G115 -- até 21 bits
		}
	}
	return 0
}
