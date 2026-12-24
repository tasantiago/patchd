package mutter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/tasantiago/patchd/internal/x11"
)

// O teclado: o GNOME só digita o que está na disposição em uso ("ã" não é tecla de teclado nenhum), e não diz quando não digitou. Por isso o texto
// vai como uma pessoa o digitaria: a tecla da letra; ou a do acento e a da letra; ou, sem nenhuma das duas, o Ctrl+Shift+U e o número dela, que os
// programas do GNOME entendem.

// deadKeys: a tecla de cada acento, pelo número dele no Unicode.
var deadKeys = map[rune]x11.Keysym{0x300: 0xfe50, 0x301: 0xfe51, 0x302: 0xfe52, 0x303: 0xfe53, 0x308: 0xfe57, 0x30a: 0xfe58, 0x30c: 0xfe5a, 0x327: 0xfe5b}

// oldNames: os sinais que o teclado chama por um número anterior ao Unicode.
var oldNames = map[rune]x11.Keysym{'€': 0x20ac, '–': 0xaaa, '—': 0xaa9, '…': 0xaae, '‘': 0xad0, '’': 0xad1, '“': 0xad2, '”': 0xad3, '•': 0xae6, '™': 0xac9}

// with: o que se segura para a tecla escrever o que ela tem em cada nível. O GNOME também aperta por conta própria, mas o 42 aperta tarde (a
// maiúscula sai minúscula), e nenhum aperta os dois juntos.
var with = [][]x11.Keysym{nil, {x11.KeyShift}, {x11.KeyLevel3}, {x11.KeyLevel3, x11.KeyShift}}

// stroke: a combinação que escreve s; nil: a disposição não o tem.
func stroke(s x11.Keysym, layout map[x11.Keysym]int) []x11.Keysym {
	level, ok := layout[s]
	if !ok || level >= len(with) {
		return nil
	}
	return append(slices.Clone(with[level]), s)
}

// strokes: as combinações que escrevem r, na ordem; byNumber: pelo número dela. Sem saber a disposição (nil), só as letras sem acento são tecla
// certa.
func strokes(r rune, layout map[x11.Keysym]int) (l [][]x11.Keysym, byNumber bool) {
	for _, s := range []x11.Keysym{x11.KeysymOf(r), oldNames[r]} {
		if one := stroke(s, layout); one != nil {
			return [][]x11.Keysym{one}, false
		}
	}
	switch {
	case r >= 'A' && r <= 'Z':
		return [][]x11.Keysym{{x11.KeyShift, x11.KeysymOf(r)}}, false
	case r < 0x80:
		return [][]x11.Keysym{{x11.KeysymOf(r)}}, false
	}
	if parts := []rune(norm.NFD.String(string(r))); len(parts) == 2 {
		accent, letter := stroke(deadKeys[parts[1]], layout), stroke(x11.KeysymOf(parts[0]), layout)
		if accent != nil && letter != nil {
			return [][]x11.Keysym{accent, letter}, false
		}
	}
	l = [][]x11.Keysym{{x11.KeyControl, x11.KeyShift, 'u'}}
	for _, digit := range strconv.FormatInt(int64(r), 16) {
		l = append(l, []x11.Keysym{x11.KeysymOf(digit)})
	}
	return append(l, []x11.Keysym{' '}), true
}

// currentLayout é o que o teclado da pessoa escreve agora. O Wayland só o conta a quem tem uma janela; o servidor X que o GNOME mantém para os
// programas antigos recebe dele o mesmo teclado, e conta. nil: não se sabe.
func currentLayout(ctx context.Context) map[x11.Keysym]int {
	x, err := x11.Dial(os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY"))
	if err != nil {
		return nil
	}
	defer x.Close()
	layout, err := x.Layout(layoutInUse(func(key string) string {
		out, _ := exec.CommandContext(ctx, "/usr/bin/gsettings", "get", "org.gnome.desktop.input-sources", key).Output() // #nosec G204 -- programa e chaves fixos
		return string(out)
	}))
	if err != nil {
		return nil
	}
	return layout
}

var inputSource = regexp.MustCompile(`\('[^']*', '[^']*'\)`)

// layoutInUse: qual das disposições da pessoa está valendo, pelo lugar dela na lista. A usada por último é a primeira das mru-sources.
func layoutInUse(setting func(key string) string) int {
	used := inputSource.FindString(setting("mru-sources"))
	return max(0, slices.Index(inputSource.FindAllString(setting("sources"), -1), used))
}

// capsLights: a luz do Caps Lock de cada teclado.
var capsLights = "/sys/class/leds/*::capslock/brightness"

func capsLockOn() bool {
	lights, _ := filepath.Glob(capsLights)
	return slices.ContainsFunc(lights, func(p string) bool {
		b, err := os.ReadFile(p) // #nosec G304 -- os arquivos do padrão acima
		return err == nil && strings.TrimSpace(string(b)) != "0"
	})
}

// Type digita o texto onde estiver o cursor.
func (s *Screen) Type(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	layout := s.layout(ctx)
	cancel()
	if capsLockOn() { // ligado, ele trocaria maiúscula por minúscula
		if err := s.Press(x11.KeyCapsLock); err != nil {
			return err
		}
		defer func() { _ = s.Press(x11.KeyCapsLock) }()
	}
	for _, r := range text {
		l, byNumber := strokes(r, layout)
		pause := keyPause
		if byNumber {
			pause = numberPause
		}
		for _, keys := range l {
			if err := s.Press(keys...); err != nil {
				return err
			}
			time.Sleep(pause)
		}
		if byNumber {
			time.Sleep(wakePause)
		}
	}
	return nil
}
