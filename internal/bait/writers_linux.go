package bait

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// writes: quanto cada processo já mandou gravar no disco (/proc/<pid>/io).
func writes() map[uint32]written {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := map[uint32]written{}
	for _, d := range dirs {
		pid, err := strconv.ParseUint(d.Name(), 10, 32)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", d.Name(), "io")) // #nosec G304 -- só /proc/<número>
		if err != nil {
			continue
		}
		if cmd, err := os.ReadFile(filepath.Join("/proc", d.Name(), "cmdline")); err == nil && len(cmd) == 0 { // #nosec G304 -- idem
			continue // do próprio núcleo, que grava por todos: não diz quem foi
		}
		name, _ := os.ReadFile(filepath.Join("/proc", d.Name(), "comm")) // #nosec G304 -- idem
		for l := range strings.Lines(string(raw)) {
			if v, ok := strings.CutPrefix(l, "write_bytes: "); ok {
				n, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
				out[uint32(pid)] = written{strings.TrimSpace(string(name)), n} // #nosec G115 -- lido com 32 bits
			}
		}
	}
	return out
}
