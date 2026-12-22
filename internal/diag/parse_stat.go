package diag

import (
	"strconv"
	"strings"
	"time"
)

// parseStat: uma linha do /proc/<pid>/stat. O nome, entre parênteses, pode ter espaços e
// parênteses: vale o último.
func parseStat(line string, page uint64) (proc, bool) {
	open, end := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')')
	if open < 0 || end < open {
		return proc{}, false
	}
	f := strings.Fields(line[end+1:])
	if len(f) < 22 {
		return proc{}, false
	}
	u, err1 := strconv.ParseInt(f[11], 10, 64)
	s, err2 := strconv.ParseInt(f[12], 10, 64)
	rss, err3 := strconv.ParseUint(f[21], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return proc{}, false
	}
	return proc{name: line[open+1 : end], cpu: time.Duration(u+s) * 10 * time.Millisecond, mem: rss * page}, true
}

// parsePS: "ps -Aceo pid=,pcpu=,rss=,comm=" do macOS (a CPU é a de um núcleo; rss em KiB).
func parsePS(text string, cpus int) []proc {
	var out []proc
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		pid, err1 := strconv.ParseInt(f[0], 10, 64)
		pct, err2 := strconv.ParseFloat(strings.Replace(f[1], ",", ".", 1), 64)
		rss, err3 := strconv.ParseUint(f[2], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		out = append(out, proc{pid: pid, pct: pct / float64(max(cpus, 1)), mem: rss * 1024, name: strings.Join(f[3:], " ")})
	}
	return out
}
