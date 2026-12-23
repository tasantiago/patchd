package pendrive

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

func read(context.Context) State { return readFrom("/sys", "/proc/self/mountinfo", "/etc/modprobe.d") }

// readFrom lê os discos cujo caminho passa por um USB e onde cada um está aberto.
func readFrom(sys, mounts, modprobe string) (s State) {
	disks, err := os.ReadDir(filepath.Join(sys, "block"))
	if err != nil {
		return s
	}
	s.Read, s.Blocked = true, forbidden(modprobe)
	where := mounted(mounts)
	line := func(dir, name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name)) // #nosec G304 -- o /sys do núcleo
		return strings.TrimSpace(string(b))
	}
	for _, e := range disks {
		dir, err := filepath.EvalSymlinks(filepath.Join(sys, "block", e.Name()))
		if size := line(dir, "size"); err != nil || !strings.Contains(dir, "/usb") || size == "" || size == "0" { // sem cartão, a leitora tem tamanho zero
			continue
		}
		d := Drive{Name: line(dir, "device/vendor") + " " + line(dir, "device/model"), Trouble: Closed}
		parts, _ := filepath.Glob(filepath.Join(dir, "*", "partition"))
		for _, at := range append([]string{dir}, dirsOf(parts)...) {
			if m := where[line(at, "dev")]; m != "" {
				d.At, d.Trouble = m, ""
				break
			}
		}
		s.Drives = append(s.Drives, d)
	}
	return s
}

func dirsOf(files []string) (out []string) {
	for _, f := range files {
		out = append(out, filepath.Dir(f))
	}
	return out
}

// mounted: do número do disco (8:17) à pasta em que ele está aberto.
func mounted(path string) map[string]string {
	out := map[string]string{}
	b, _ := os.ReadFile(path) // #nosec G304 -- o /proc do núcleo
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) > 4 && out[f[2]] == "" {
			out[f[2]] = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\134`, `\`).Replace(f[4])
		}
	}
	return out
}

var noStorage = regexp.MustCompile(`(?m)^\s*(?:blacklist\s+usb[-_]storage(?:\s|$)|install\s+usb[-_]storage\s+(?:/usr)?/bin/(?:true|false)\b)`)

// forbidden: a TI desligou o driver de pen drive.
func forbidden(dir string) bool {
	l, _ := filepath.Glob(filepath.Join(dir, "*.conf"))
	return slices.ContainsFunc(l, func(f string) bool {
		b, err := os.ReadFile(f) // #nosec G304 -- a configuração do sistema
		return err == nil && noStorage.Match(b)
	})
}
