// Package bioschange diz o que mudou na BIOS de um inventário para o seguinte, e se a mudança veio do patchd (docs/bios-mudancas.md).
package bioschange

import (
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosplain"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O que não é configuração do fabricante.
const (
	Password   = "@senha"      // a senha de administrador
	SecureBoot = "@secureboot" // como o Windows ou o Linux a vê
	Version    = "@versao"
)

// De onde veio a mudança.
const (
	ByPatchd  = "patchd"   // um job do patchd pediu
	ByVersion = "versao"   // veio junto com uma BIOS nova
	Outside   = "por_fora" // na tela da BIOS, ou por outro programa
)

// Max: mais que isso num inventário é a BIOS que voltou ao padrão de fábrica; o que passa não é guardado um a um.
const Max = 200

// Change é uma mudança.
type Change struct {
	Name, From, To string
	Weaker         bool // o computador ficou menos protegido
	Cause          string
	Job            int64 // ByPatchd
}

// Diff compara duas leituras da mesma placa. O que faltou numa das duas não conta: não se sabe.
func Diff(old, now *protocol.Hardware) []Change {
	if old == nil || now == nil || old.Firmware == nil || now.Firmware == nil || old.SerialNumber != now.SerialNumber {
		return nil
	}
	var out []Change
	if a, b := strings.TrimSpace(old.BIOSVersion), strings.TrimSpace(now.BIOSVersion); a != "" && b != "" && a != b {
		out = append(out, Change{Name: Version, From: a, To: b})
	}
	x, y := old.Firmware, now.Firmware
	if x.AdminPassword != nil && y.AdminPassword != nil && *x.AdminPassword != *y.AdminPassword {
		out = append(out, Change{Name: Password, From: withPassword(*x.AdminPassword), To: withPassword(*y.AdminPassword), Weaker: !*y.AdminPassword})
	}
	if x.SecureBoot != nil && y.SecureBoot != nil && *x.SecureBoot != *y.SecureBoot {
		out = append(out, Change{Name: SecureBoot, From: onOff(*x.SecureBoot), To: onOff(*y.SecureBoot), Weaker: !*y.SecureBoot})
	}
	if x.Interface != y.Interface {
		return out
	}
	was := map[string]string{}
	for _, s := range x.Settings {
		was[s.Name] = s.Value
	}
	for _, s := range y.Settings {
		// Só as escolhas: um texto, um número e a ordem de inicialização mudam sozinhos (um pen drive ligado entra na lista).
		if v, ok := was[s.Name]; ok && v != s.Value && s.Kind == protocol.BIOSKindEnum && !s.ReadOnly && len(out) < Max {
			out = append(out, Change{Name: s.Name, From: v, To: s.Value, Weaker: weaker(s)})
		}
	}
	return out
}

func withPassword(on bool) string {
	if on {
		return "com senha"
	}
	return "sem senha"
}

func onOff(on bool) string {
	if on {
		return "ligada"
	}
	return "desligada"
}

// weaker: o valor novo abre uma porta que o padrão da casa fecha.
func weaker(s protocol.BIOSSetting) bool {
	open, known := biosstd.USBBootOpen(s)
	return known && open
}

// Attribute diz de onde veio cada mudança. asked: o que os jobs do patchd pediram, do mais novo ao mais velho.
func Attribute(changes []Change, asked []Asked) {
	upgraded := slices.ContainsFunc(changes, func(c Change) bool { return c.Name == Version })
	for i := range changes {
		c := &changes[i]
		c.Cause = Outside
		if upgraded {
			c.Cause = ByVersion
		}
		for _, a := range asked {
			if a.covers(*c) {
				c.Cause, c.Job = ByPatchd, a.Job
				break
			}
		}
	}
}

// Asked é o que um job pediu à BIOS.
type Asked struct {
	Job      int64
	Changes  []biosconfig.Change
	Password bool // gravou a senha
}

func (a Asked) covers(c Change) bool {
	switch c.Name {
	case Password:
		return a.Password && !c.Weaker
	case SecureBoot:
		return slices.ContainsFunc(a.Changes, func(x biosconfig.Change) bool { return strings.Contains(biosconfig.Norm(x.Name), "secureboot") })
	}
	return slices.ContainsFunc(a.Changes, func(x biosconfig.Change) bool { return x.Name == c.Name && x.Value == c.To })
}

// Title é o nome do que mudou, para quem lê.
func (c Change) Title() string {
	switch c.Name {
	case Password:
		return "Senha de administrador"
	case SecureBoot:
		return "Inicialização segura (Secure Boot)"
	case Version:
		return "Versão da BIOS"
	}
	return biosplain.Title(c.Name)
}

// Text: "Iniciar por pendrive ou HD externo: Desligado → Ligado".
func (c Change) Text() string {
	from, to := c.From, c.To
	if !strings.HasPrefix(c.Name, "@") {
		from, to = biosplain.Value(c.Name, from), biosplain.Value(c.Name, to)
	}
	return c.Title() + ": " + from + " → " + to
}
