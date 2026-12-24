package isolate

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
)

// No Linux, uma tabela só nossa no nftables: não toca nas regras do firewalld, do ufw nem de
// ninguém, e desfazer é apagar a tabela. Ela não fica depois do reinício: o agente a repõe na
// partida e a cada conferência. O código compila em todo sistema, para ser testado em qualquer um.

// nftTable: a tabela. Uma linha a apaga, mesmo sem o agente: nft delete table inet patchd_isolamento
const nftTable = "patchd_isolamento"

type nftFirewall struct {
	run    func(ctx context.Context, stdin string, args ...string) error // o nft
	exists func() bool                                                   // perguntado a cada vez: o painel o instala depois do agente
}

func (n nftFirewall) Refusal() string {
	if !n.exists() {
		return "este computador não tem o nftables (o comando nft)"
	}
	return ""
}

// nftScript: a troca inteira é uma transação do nft: ou entra tudo, ou nada muda. O "add table"
// antes do "delete" faz o apagar valer também quando ela ainda não existe.
func nftScript(p Plan) string {
	var in, out strings.Builder
	fam := func(a netip.Addr) string {
		if a.Is4() {
			return "ip"
		}
		return "ip6"
	}
	for _, s := range p.Servers {
		fmt.Fprintf(&out, "\t\t%s daddr %s tcp dport %d accept\n", fam(s.Addr()), s.Addr(), s.Port())
		fmt.Fprintf(&in, "\t\t%s saddr %s tcp sport %d accept\n", fam(s.Addr()), s.Addr(), s.Port())
	}
	for _, d := range p.DNS {
		for _, proto := range []string{"udp", "tcp"} {
			fmt.Fprintf(&out, "\t\t%s daddr %s %s dport 53 accept\n", fam(d), d, proto)
			fmt.Fprintf(&in, "\t\t%s saddr %s %s sport 53 accept\n", fam(d), d, proto)
		}
	}
	// O DHCP (para não perder o endereço) e o ICMP (o IPv6 não anda sem ele, e o ping serve a
	// quem atende). O reject na saída faz o programa desistir na hora, em vez de esperar.
	return fmt.Sprintf(`add table inet %[1]s
delete table inet %[1]s
table inet %[1]s {
	chain entrada {
		type filter hook input priority -350; policy drop;
		iif "lo" accept
%[2]s		udp sport 67 udp dport 68 accept
		udp sport 547 udp dport 546 accept
		meta l4proto { icmp, ipv6-icmp } accept
	}
	chain saida {
		type filter hook output priority -350; policy drop;
		oif "lo" accept
%[3]s		udp sport 68 udp dport 67 accept
		udp sport 546 udp dport 547 accept
		meta l4proto { icmp, ipv6-icmp } accept
		reject with icmpx type admin-prohibited
	}
	chain passagem {
		type filter hook forward priority -350; policy drop;
	}
}
`, nftTable, in.String(), out.String())
}

func (n nftFirewall) Apply(ctx context.Context, p Plan) ([]string, error) {
	if err := n.run(ctx, nftScript(p), "-f", "-"); err != nil {
		return nil, fmt.Errorf("criar as regras do nftables: %w", err)
	}
	return nil, nil
}

func (n nftFirewall) Remove(ctx context.Context, _ []string) error {
	if err := n.run(ctx, fmt.Sprintf("add table inet %[1]s\ndelete table inet %[1]s\n", nftTable), "-f", "-"); err != nil {
		return fmt.Errorf("apagar as regras do nftables: %w", err)
	}
	return nil
}

func (n nftFirewall) Active(ctx context.Context) bool {
	return n.run(ctx, "", "list", "table", "inet", nftTable) == nil
}
