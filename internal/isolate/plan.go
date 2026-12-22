// Package isolate corta a rede de um computador suspeito (docs/isolar.md): ele só fala com o
// servidor do patchd (e o relé), com o DNS e com o DHCP. Serve para o incidente: o programa
// malicioso para de se espalhar e de falar para fora, e a TI continua vendo e agindo pelo patchd.
//
// O isolamento tem prazo e se desfaz sozinho: no fim do prazo; e na hora em que entra, se o
// agente deixar de alcançar o servidor (senão ninguém conseguiria soltar a máquina).
package isolate

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// Plan é o que continua permitido.
type Plan struct {
	Servers []netip.AddrPort // o servidor do patchd e o relé, já resolvidos (TCP)
	DNS     []netip.Addr
}

// Normalize ordena e tira os repetidos, para dois planos iguais serem iguais.
func (p Plan) Normalize() Plan {
	s := slices.Clone(p.Servers)
	for i := range s {
		s[i] = netip.AddrPortFrom(s[i].Addr().Unmap().WithZone(""), s[i].Port())
	}
	d := slices.Clone(p.DNS)
	for i := range d {
		d[i] = d[i].Unmap().WithZone("")
	}
	s = slices.DeleteFunc(s, func(a netip.AddrPort) bool { return !a.Addr().IsValid() || a.Addr().IsUnspecified() || a.Port() == 0 })
	d = slices.DeleteFunc(d, func(a netip.Addr) bool { return !a.IsValid() || a.IsUnspecified() || a.IsLoopback() })
	slices.SortFunc(s, netip.AddrPort.Compare)
	slices.SortFunc(d, netip.Addr.Compare)
	return Plan{Servers: slices.Compact(s), DNS: slices.Compact(d)}
}

// Equal: os dois planos (já normalizados) permitem o mesmo.
func (p Plan) Equal(o Plan) bool {
	return slices.Equal(p.Servers, o.Servers) && slices.Equal(p.DNS, o.DNS)
}

// Strings: o plano como se guarda e se lê no log.
func (p Plan) String() string {
	var s []string
	for _, a := range p.Servers {
		s = append(s, a.String())
	}
	for _, a := range p.DNS {
		s = append(s, "DNS "+a.String())
	}
	return strings.Join(s, ", ")
}

// ports: as portas TCP que cada endereço mantém; a 53 também vale em UDP.
func (p Plan) ports() (addrs []netip.Addr, tcp map[netip.Addr][]uint16) {
	tcp = map[netip.Addr][]uint16{}
	add := func(a netip.Addr, port uint16) {
		if _, ok := tcp[a]; !ok {
			addrs = append(addrs, a)
		}
		if !slices.Contains(tcp[a], port) {
			tcp[a] = append(tcp[a], port)
		}
	}
	for _, s := range p.Servers {
		add(s.Addr(), s.Port())
	}
	for _, d := range p.DNS {
		add(d, 53)
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	for _, l := range tcp {
		slices.Sort(l)
	}
	return addrs, tcp
}

// otherAddrs: as faixas de todos os endereços (IPv4 e IPv6) menos os de keep e os da própria
// máquina, no formato início-fim.
func otherAddrs(keep []netip.Addr) []string {
	out := gaps(netip.MustParseAddr("0.0.0.0"), netip.MustParseAddr("255.255.255.255"), keep, netip.MustParsePrefix("127.0.0.0/8"))
	return append(out, gaps(netip.MustParseAddr("::"), netip.MustParseAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), keep, netip.MustParsePrefix("::/127"))...)
}

// gaps: de first a last, menos os de keep da mesma família e o prefixo local.
func gaps(first, last netip.Addr, keep []netip.Addr, local netip.Prefix) []string {
	type span struct{ from, to netip.Addr }
	holes := []span{{local.Addr(), lastOf(local)}}
	for _, a := range keep {
		if a.Is4() == first.Is4() && !local.Contains(a) {
			holes = append(holes, span{a, a})
		}
	}
	slices.SortFunc(holes, func(x, y span) int { return x.from.Compare(y.from) })
	var out []string
	add := func(from, to netip.Addr) {
		switch from.Compare(to) {
		case 0:
			out = append(out, from.String())
		case -1:
			out = append(out, from.String()+"-"+to.String())
		}
	}
	at := first
	for _, h := range holes {
		if p := h.from.Prev(); p.IsValid() && p.Is4() == first.Is4() {
			add(at, p)
		}
		if at = h.to.Next(); !at.IsValid() {
			return out
		}
	}
	add(at, last)
	return out
}

func lastOf(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

// otherPorts: as faixas de todas as portas menos as de keep (em ordem).
func otherPorts(keep ...uint16) string {
	var out []string
	from := 0
	for _, p := range keep {
		if to := int(p) - 1; from < to {
			out = append(out, fmt.Sprintf("%d-%d", from, to))
		} else if from == to {
			out = append(out, fmt.Sprint(from))
		}
		from = int(p) + 1
	}
	if from < 65535 {
		out = append(out, fmt.Sprintf("%d-65535", from))
	} else if from == 65535 {
		out = append(out, "65535")
	}
	return strings.Join(out, ",")
}
