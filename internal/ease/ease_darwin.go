package ease

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

const (
	defaults = "/usr/bin/defaults"
	pgrep    = "/usr/bin/pgrep"
	opener   = "/usr/bin/open"

	universal = "x-apple.systempreferences:com.apple.Accessibility-Settings.extension"
	keyboard  = "x-apple.systempreferences:com.apple.Keyboard-Settings.extension"
)

var run platform.Runner = platform.ExecRunner{Timeout: 5 * time.Second}

func pages() map[string]string {
	return map[string]string{
		PageKeyboard: universal, PageLanguage: keyboard, PageMouse: "x-apple.systempreferences:com.apple.Mouse-Settings.extension", PageDisplay: "x-apple.systempreferences:com.apple.Displays-Settings.extension",
		PageBar: "x-apple.systempreferences:com.apple.Desktop-Settings.extension", Magnifier: universal, Reader: universal, Contrast: universal, Gray: universal, Colors: universal,
	}
}

// flags: as chaves da Acessibilidade do macOS que contam o que está ligado agora.
var flags = map[string]string{"slowKey": SlowKeys, "stickyKey": Sticky, "mouseDriver": MouseKeys, "closeViewZoomedIn": Magnifier, "increaseContrast": Contrast, "grayscale": Gray, "whiteOnBlack": Colors}

func read(ctx context.Context) (s State) {
	if out, err := run.Run(ctx, defaults, "read", "com.apple.universalaccess"); err == nil {
		s.Read = true
		s.On = parseFlags(string(out), flags)
	}
	if _, err := run.Run(ctx, pgrep, "-x", "VoiceOver"); err == nil {
		s.On = append(s.On, Reader)
	}
	if out, err := run.Run(ctx, defaults, "read", "com.apple.HIToolbox", "AppleSelectedInputSources"); err == nil {
		s.Read = true
		if l := parseMacLayouts(string(out)); len(l) > 0 {
			s.Layout = &l[0]
		}
	}
	if out, err := run.Run(ctx, defaults, "read", "com.apple.HIToolbox", "AppleEnabledInputSources"); err == nil {
		s.Others = parseMacLayouts(string(out))
	}
	return s
}

func off(context.Context, string) error { return ErrUnsupported }
func use(context.Context, string) error { return ErrUnsupported }

func open(ctx context.Context, page string) error {
	_, err := run.Run(ctx, opener, page)
	return err
}
