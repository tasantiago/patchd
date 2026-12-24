package mutter

import (
	"testing"

	"github.com/tasantiago/patchd/internal/x11"
)

// O mesmo teclado (us+intl e br), como o GNOME 46 e o 50 o mandam: um com nomes, o outro com números.
const (
	teclado46 = `xkb_keymap {
xkb_types "(unnamed)" { type "ONE_LEVEL" { modifiers= none; map[none]= 1; }; };
xkb_symbols "(unnamed)" {
	name[Group1]="English (US, intl., with dead keys)";
	name[Group2]="Portuguese (Brazil)";

	key <ESC>                {	[          Escape ] };
	key <AE06>               {
		symbols[Group1]= [               6, dead_circumflex,      onequarter,     asciicircum ],
		symbols[Group2]= [               6,  dead_diaeresis,         notsign,       diaeresis ]
	};
	key <AC01>               {	[               a,               A ] };
	key <AC03>               {
		type= "FOUR_LEVEL",
		symbols[Group1]= [               d,               D,             eth,             ETH ],
		symbols[Group2]= [               d,               D,           U1E7D,        EuroSign ]
	};
	key <AC10>               {
		symbols[Group1]= [       semicolon,           colon,       paragraph,          degree ],
		symbols[Group2]= [        ccedilla,        Ccedilla,      dead_acute, dead_doubleacute ]
	};
	key <AC11>               {
		symbols[Group1]= [      dead_acute,  dead_diaeresis,      apostrophe,        quotedbl ],
		symbols[Group2]= [      dead_tilde, dead_circumflex,      asciitilde,     asciicircum ]
	};
	key <AE07>               {	[               7,       ampersand,    guillemetleft,        NoSymbol ] };
	modifier_map Shift { <LFSH> };
};
};`
	teclado50 = `xkb_keymap {
xkb_symbols "pc_us(intl)_br_2_inet(evdev)" {
	name[1]="English (US, intl., with dead keys)";
	name[2]="Portuguese (Brazil)";

	key <ESC> {	[ 0xff1b ] };
	key <AE06> {
		symbols[1]= [ 0x36, 0xfe52, 0xbc, 0x5e ],
		symbols[2]= [ 0x36, 0xfe57, 0xac, 0xa8 ]
	};
	key <AC01> {	[ 0x61, 0x41 ] };
	key <AC03> {
		type= "FOUR_LEVEL",
		symbols[1]= [ 0x64, 0x44, 0xf0, 0xd0 ],
		symbols[2]= [ 0x64, 0x44, 0x1001e7d, 0x20ac ]
	};
	key <AC10> {
		symbols[1]= [ 0x3b, 0x3a, 0xb6, 0xb0 ],
		symbols[2]= [ 0xe7, 0xc7, 0xfe51, 0xfe59 ]
	};
	key <AC11> {
		symbols[1]= [ 0xfe51, 0xfe57, 0x27, 0x22 ],
		symbols[2]= [ 0xfe53, 0xfe52, 0x7e, 0x5e ]
	};
	key <AE07> {	[ 0x37, 0x26, 0xab, NoSymbol ] };
};
};`
)

func TestTecladoDoWayland(t *testing.T) {
	quer := []map[x11.Keysym]int{
		{'6': 0, '^': 3, 'a': 0, 'A': 1, 'd': 0, ';': 0, ':': 1, 0xb0: 3, 0xfe51: 0, 0xfe52: 1, 0xfe57: 1, '"': 3, '7': 0, '&': 1, 0xab: 2},
		{'6': 0, '^': 3, '~': 2, 'a': 0, 'A': 1, 'd': 0, 0x1001e7d: 2, 0x20ac: 3, 0xe7: 0, 0xc7: 1, 0xfe51: 2, 0xfe53: 0, 0xfe52: 1, 0xfe57: 1, '7': 0, '&': 1, 0xab: 2},
	}
	fora := [][]x11.Keysym{{'~', 0xe7, 0xfe53, 0x20ac}, {';', ':', '"'}}
	for versao, texto := range map[string]string{"46": teclado46, "50": teclado50} {
		for grupo := range quer {
			m := parseKeymap(texto, grupo)
			for s, nivel := range quer[grupo] {
				if n, ok := m[s]; !ok || n != nivel {
					t.Errorf("GNOME %s, disposição %d, sinal %#x: %d %v; quero %d", versao, grupo, s, n, ok, nivel)
				}
			}
			for _, s := range fora[grupo] {
				if n, ok := m[s]; ok {
					t.Errorf("GNOME %s, disposição %d: o sinal %#x não está nela, e veio no nível %d", versao, grupo, s, n)
				}
			}
		}
	}
	for _, ruim := range []string{"", "xkb_symbols", "xkb_keymap { xkb_symbols { key <A> { }; }; };", "xkb_symbols { key <A> { [ NoSymbol, NadaDisso, 0xzz, Uzz ] }; };"} {
		if m := parseKeymap(ruim, 1); m != nil {
			t.Errorf("%q: %v", ruim, m)
		}
	}
}

// Os nomes e os números andam juntos: o primeiro e o último de cada trecho da tabela.
func TestNomesDosSinais(t *testing.T) {
	for nome, quer := range map[string]x11.Keysym{"space": ' ', "slash": '/', "colon": ':', "at": '@', "bracketleft": '[', "grave": '`', "braceleft": '{', "asciitilde": '~', "nobreakspace": 0xa0,
		"macron": 0xaf, "degree": 0xb0, "questiondown": 0xbf, "Agrave": 0xc0, "Idiaeresis": 0xcf, "ETH": 0xd0, "ssharp": 0xdf, "agrave": 0xe0, "ae": 0xe6, "idiaeresis": 0xef, "eth": 0xf0, "ydiaeresis": 0xff,
		"guillemotleft": 0xab, "guillemetleft": 0xab, "ordmasculine": 0xba, "guillemetright": 0xbb, "EuroSign": 0x20ac, "endash": 0xaaa, "ellipsis": 0xaae, "trademark": 0xac9, "rightdoublequotemark": 0xad3,
		"enfilledcircbullet": 0xae6, "dead_grave": 0xfe50, "dead_diaeresis": 0xfe57, "dead_abovering": 0xfe58, "dead_caron": 0xfe5a, "dead_cedilla": 0xfe5b, "dead_ogonek": 0xfe5c, "7": '7', "z": 'z', "Z": 'Z', "U20AC": 0x10020ac, "NoSymbol": 0, "": 0, "Escape": 0} {
		if s := keysymNamed(nome); s != quer {
			t.Errorf("%s: %#x; quero %#x", nome, s, quer)
		}
	}
	for r, s := range deadKeys {
		if keysymOfDead := keysymNamed(map[rune]string{0x300: "dead_grave", 0x301: "dead_acute", 0x302: "dead_circumflex", 0x303: "dead_tilde", 0x308: "dead_diaeresis", 0x30a: "dead_abovering", 0x30c: "dead_caron", 0x327: "dead_cedilla"}[r]); keysymOfDead != s {
			t.Errorf("acento %#x: %#x e %#x", r, s, keysymOfDead)
		}
	}
}
