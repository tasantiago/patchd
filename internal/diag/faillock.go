package diag

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var faillockOption = regexp.MustCompile(`(?m)^[^#\n]*?\b(deny|unlock_time)\s*=\s*(\d+|never)`)

// pamFaillock: as opções que o PAM passa ao pam_faillock, uma por linha.
func pamFaillock(text string) string {
	var out []string
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "#") && strings.Contains(line, "pam_faillock") {
			out = append(out, strings.Fields(line)...)
		}
	}
	return strings.Join(out, "\n")
}

// faillockCounts: a conta passou do limite de senhas erradas, e a trava ainda vale. As senhas erradas saem do "faillock --user", na hora
// do computador; o limite e o prazo, da configuração (o padrão é 3 senhas e 10 minutos).
func faillockCounts(text, conf string, now time.Time) bool {
	deny, unlock := 3, 10*time.Minute
	for _, m := range faillockOption.FindAllStringSubmatch(conf, -1) {
		n, err := strconv.Atoi(m[2])
		switch {
		case m[1] == "deny" && err == nil && n > 0:
			deny = n
		case m[1] == "unlock_time" && (err != nil || n == 0): // never: só um administrador destrava
			unlock = 0
		case m[1] == "unlock_time":
			unlock = time.Duration(n) * time.Second
		}
	}
	count, last := 0, time.Time{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if len(line) < len(time.DateTime) || !strings.HasSuffix(line, " V") {
			continue
		}
		at, err := time.ParseInLocation(time.DateTime, line[:len(time.DateTime)], now.Location())
		if err != nil {
			continue
		}
		count++
		if at.After(last) {
			last = at
		}
	}
	return count >= deny && (unlock == 0 || now.Sub(last) < unlock)
}
