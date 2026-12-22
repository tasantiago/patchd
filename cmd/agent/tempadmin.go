package main

import (
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// markTemps diz na segurança quem só é administrador por um tempo: não é um administrador novo a estranhar. A
// lista guardada pela coleta não muda.
func markTemps(p *protocol.Posture, temps []protocol.TempAdmin) *protocol.Posture {
	if p == nil || len(temps) == 0 {
		return p
	}
	c := *p
	c.Admins = slices.Clone(p.Admins)
	for i, a := range c.Admins {
		c.Admins[i].Temp = slices.ContainsFunc(temps, func(t protocol.TempAdmin) bool { return strings.EqualFold(t.Account, a.Name) })
	}
	return &c
}
