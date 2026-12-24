package pkgstate

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var interpreter = regexp.MustCompile(`^(python[0-9.]*|perl|bash|sh|dash)$`)

// programName: o programa, sem a linha de comando. O unattended-upgrade é um script do Python: o nome é o do script.
func programName(argv []string) string {
	for i, a := range argv {
		base := path.Base(strings.TrimSpace(a))
		if base == "." || base == "/" || i > 0 && strings.HasPrefix(a, "-") {
			continue
		}
		if !interpreter.MatchString(base) || i == len(argv)-1 {
			return base
		}
	}
	return ""
}

// processAge: há quanto tempo o processo abriu, pelo /proc/<pid>/stat (o 22º campo, em centésimos de segundo desde a partida).
func processAge(stat, uptime string) time.Duration {
	i := strings.LastIndexByte(stat, ')') // o nome pode ter espaço e parêntese
	up := strings.Fields(uptime)
	if i < 0 || len(up) == 0 {
		return 0
	}
	f := strings.Fields(stat[i+1:])
	if len(f) < 20 {
		return 0
	}
	start, err1 := strconv.ParseFloat(f[19], 64)
	now, err2 := strconv.ParseFloat(up[0], 64)
	if err1 != nil || err2 != nil || now < start/100 {
		return 0
	}
	return time.Duration((now - start/100) * float64(time.Second))
}
