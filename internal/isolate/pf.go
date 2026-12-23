package isolate

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// No macOS, um trecho só nosso do pf, o filtro do próprio sistema. As regras principais da Apple já chamam tudo o que está em
// com.apple/, então nenhum arquivo muda e desfazer é esvaziar o trecho. O pf fica desligado de fábrica: ligá-lo devolve uma ficha,
// e ele desliga quando a última é devolvida. As regras não ficam depois do reinício: o agente as repõe na partida e a cada
// conferência. O código compila em todo sistema, para ser testado em qualquer um.

// pfAnchor: o trecho. O nome vem antes dos da Apple (200.AirDrop, 250.ApplicationFirewall), porque eles são lidos em ordem. Uma
// linha o esvazia, mesmo sem o agente: pfctl -a com.apple/000.patchd -F rules
const pfAnchor = "com.apple/000.patchd"

// pfTokenMark: a ficha, no que desfazer.
const pfTokenMark = "pf "

type pfFirewall struct {
	run func(ctx context.Context, stdin string, args ...string) (string, error) // o pfctl, com as duas saídas
}

// Refusal: sem a chamada da Apple nas regras principais, o nosso trecho não seria lido, e o Mac pareceria isolado.
func (f pfFirewall) Refusal() string {
	out, err := f.run(context.Background(), "", "-sr")
	if err != nil {
		return "o macOS não mostra as regras do pf: " + err.Error()
	}
	if !strings.Contains(out, `anchor "com.apple/*" all`) {
		return "as regras principais do pf deste Mac foram trocadas (outro firewall, ou o /etc/pf.conf mudou), e o isolamento não valeria"
	}
	return ""
}

// pfRules: a primeira regra que serve decide (quick).
func pfRules(p Plan) string {
	var b strings.Builder
	fam := func(a netip.Addr) string {
		if a.Is4() {
			return "inet"
		}
		return "inet6"
	}
	b.WriteString("pass quick on lo0 all\n")
	for _, s := range p.Servers {
		// flags any: a conexão que já estava aberta com o servidor continua.
		fmt.Fprintf(&b, "pass out quick %s proto tcp from any to %s port = %d flags any keep state\n", fam(s.Addr()), s.Addr(), s.Port())
	}
	for _, d := range p.DNS {
		fmt.Fprintf(&b, "pass out quick %s proto { udp tcp } from any to %s port = 53 keep state\n", fam(d), d)
	}
	// O DHCP e o ICMP, como no Linux.
	b.WriteString(`pass out quick proto udp from any port = 68 to any port = 67 keep state
pass in quick proto udp from any port = 67 to any port = 68 keep state
pass out quick proto udp from any port = 546 to any port = 547 keep state
pass in quick proto udp from any port = 547 to any port = 546 keep state
pass quick inet proto icmp all
pass quick inet6 proto ipv6-icmp all
block return out quick all
block drop in quick all
`)
	return b.String()
}

var pfToken = regexp.MustCompile(`(?m)oken : ([0-9]{1,20})\s*$`)

func (f pfFirewall) Apply(ctx context.Context, p Plan) (undo []string, err error) {
	was := f.Active(ctx)
	if _, err := f.run(ctx, pfRules(p), "-a", pfAnchor, "-f", "-"); err != nil {
		return nil, fmt.Errorf("criar as regras do pf: %w", err)
	}
	if !was { // de novo só se ele não estava ligado: cada pedido é uma ficha a devolver
		out, err := f.run(ctx, "", "-E")
		if m := pfToken.FindStringSubmatch(out); m != nil {
			undo = append(undo, pfTokenMark+m[1])
		}
		if err != nil {
			return undo, fmt.Errorf("ligar o pf: %w", err)
		}
	}
	// As conexões abertas antes passariam pelo estado guardado delas.
	if _, err := f.run(ctx, "", "-F", "states"); err != nil {
		return undo, fmt.Errorf("fechar as conexões abertas: %w", err)
	}
	if !f.Active(ctx) {
		return undo, errors.New("o macOS aceitou as regras do pf, e elas não estão valendo")
	}
	return undo, nil
}

func (f pfFirewall) Remove(ctx context.Context, undo []string) error {
	if _, err := f.run(ctx, "", "-a", pfAnchor, "-F", "rules"); err != nil {
		return fmt.Errorf("apagar as regras do pf: %w", err)
	}
	for _, u := range undo {
		if token, ok := strings.CutPrefix(u, pfTokenMark); ok {
			_, _ = f.run(ctx, "", "-X", token) // a de antes de um reinício não existe mais
		}
	}
	return nil
}

func (f pfFirewall) Active(ctx context.Context) bool {
	info, err := f.run(ctx, "", "-s", "info")
	if err != nil || !strings.Contains(info, "Status: Enabled") {
		return false
	}
	rules, err := f.run(ctx, "", "-a", pfAnchor, "-sr")
	return err == nil && strings.Contains(rules, "block return out quick all")
}

var pfPackets = regexp.MustCompile(`\bPackets: ([0-9]+)`)

// dropped: quantos pacotes de saída a nossa regra já barrou.
func (f pfFirewall) dropped(ctx context.Context) (uint64, bool) {
	out, err := f.run(ctx, "", "-a", pfAnchor, "-vsr")
	if err != nil {
		return 0, false
	}
	lines := strings.Split(out, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "block return out quick all") })
	if i < 0 || i+1 >= len(lines) {
		return 0, false
	}
	m := pfPackets.FindStringSubmatch(lines[i+1])
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseUint(m[1], 10, 64)
	return n, err == nil
}

// Proven: no macOS, a conexão barrada não é recusada na hora: espera. A prova é a conta da própria regra, antes e depois de uma
// tentativa.
func (f pfFirewall) Proven(ctx context.Context, server netip.AddrPort, try func(ctx context.Context, addr string)) bool {
	for _, addr := range []string{"192.0.2.1:443", netip.AddrPortFrom(server.Addr(), probePort).String()} {
		before, ok := f.dropped(ctx)
		if !ok {
			return false
		}
		try(ctx, addr)
		if after, ok := f.dropped(ctx); ok && after > before {
			return true
		}
	}
	return false
}
