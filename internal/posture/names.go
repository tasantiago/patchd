package posture

import (
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O nome de quem está no grupo Administradores do Windows. O grupo guarda o número da conta (o SID); o nome, o computador pergunta ao domínio na hora.
// Sem falar com ele (fora da rede, logo depois de ligar, relação de confiança quebrada), vem só `DOMINIO\`, igual para todos: não é gente nova.

const noName = "(nome não informado)"

// Nameless diz se o Windows não soube o nome, e de que domínio é a conta.
func Nameless(name string) (domain string, ok bool) {
	domain, rest, ok := strings.Cut(name, `\`)
	return domain, ok && (rest == "" || rest == noName)
}

// Recall completa a leitura de agora com a anterior: pelo SID, quando os dois o têm; sem ele, com os que já se conhecia daquele domínio.
func Recall(old, now []protocol.PostureAdmin) []protocol.PostureAdmin {
	bySID, sids := map[string]protocol.PostureAdmin{}, map[string]bool{} // sids: os domínios de que a leitura anterior trouxe o SID
	for _, o := range old {
		d, none := Nameless(o.Name)
		if o.SID == "" {
			continue
		}
		if sids[strings.ToLower(d)] = true; !none {
			bySID[o.SID] = o
		}
	}
	out, lost := make([]protocol.PostureAdmin, 0, len(now)), []string{}
	for _, a := range now {
		d, none := Nameless(a.Name)
		if !none {
			out = append(out, a)
			continue
		}
		if o, ok := bySID[a.SID]; ok && a.SID != "" {
			a.Name, a.Group, a.Stale = o.Name, o.Group, true
			out = append(out, a)
		} else if a.SID != "" && sids[strings.ToLower(d)] { // entrou depois da leitura anterior: é novidade, e o número é o que se sabe
			a.Name = d + `\` + a.SID
			out = append(out, a)
		} else if !slices.ContainsFunc(lost, func(l string) bool { return strings.EqualFold(l, d) }) {
			lost = append(lost, d)
		}
	}
	for _, d := range lost {
		found := false
		for _, o := range old {
			if od, _, ok := strings.Cut(o.Name, `\`); !ok || o.Local || !strings.EqualFold(od, d) {
				continue
			}
			if _, none := Nameless(o.Name); none {
				continue
			}
			found = true
			if !slices.ContainsFunc(out, func(a protocol.PostureAdmin) bool { return strings.EqualFold(a.Name, o.Name) }) {
				o.Stale = true
				out = append(out, o)
			}
		}
		if !found {
			out = append(out, protocol.PostureAdmin{Name: d + `\` + noName, Stale: true})
		}
	}
	return out
}

// WasAdmin diz se quem aparece agora com este nome já estava no grupo na leitura anterior.
func WasAdmin(old, now []protocol.PostureAdmin, name string) bool {
	sid := ""
	if i := slices.IndexFunc(now, func(a protocol.PostureAdmin) bool { return a.Name == name }); i >= 0 {
		sid = now[i].SID
	}
	domain, _, _ := strings.Cut(name, `\`)
	return slices.ContainsFunc(old, func(o protocol.PostureAdmin) bool {
		if d, none := Nameless(o.Name); none { // na anterior, ninguém deste domínio tinha nome
			return strings.EqualFold(d, domain)
		}
		return !o.Disabled && (o.Name == name || sid != "" && o.SID == sid)
	})
}
