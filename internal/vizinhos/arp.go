// Package vizinhos é o lado do agente dos vizinhos (docs/vizinhos.md): lê a tabela ARP da
// máquina, sonda os vizinhos em poucas portas, varre a rede da máquina quando o painel pede e
// guarda a lista que vai no estado do check-in. Sem o pacote descoberta do servidor (que
// traria a biblioteca de WinRM para o agente).
package vizinhos

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// Entry: uma linha da tabela ARP.
type Entry struct {
	IP  netip.Addr
	MAC string // aa:bb:cc:dd:ee:ff
}

// normMAC: o MAC em minúsculas, com dois dígitos por byte e dois-pontos ("0:1b:2c..." do
// macOS e "00-1B-2C-..." do Windows viram "00:1b:2c:..."). "" para o que não é endereço de
// uma placa: vazio, zerado, broadcast ou multicast.
func normMAC(s string) string {
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(s)), func(r rune) bool { return r == ':' || r == '-' })
	if len(parts) != 6 {
		return ""
	}
	var b [6]byte
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 16, 8)
		if err != nil || len(p) > 2 {
			return ""
		}
		b[i] = byte(v)
	}
	if b == [6]byte{} || b == [6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff} || b[0]&1 == 1 {
		return ""
	}
	out := make([]string, 6)
	for i, v := range b {
		out[i] = strconv.FormatUint(uint64(v)|0x100, 16)[1:]
	}
	return strings.Join(out, ":")
}

func entry(ip, mac string) (Entry, bool) {
	a, err := netip.ParseAddr(ip)
	m := normMAC(mac)
	if err != nil || !a.Is4() || m == "" {
		return Entry{}, false
	}
	return Entry{IP: a, MAC: m}, true
}

// ParseProcARP lê o /proc/net/arp do Linux (só as entradas completas: flag 0x2).
func ParseProcARP(r io.Reader) []Entry {
	var out []Entry
	sc := bufio.NewScanner(r)
	first := true
	for sc.Scan() {
		if first { // o cabeçalho
			first = false
			continue
		}
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			continue
		}
		flags, err := strconv.ParseUint(strings.TrimPrefix(f[2], "0x"), 16, 32)
		if err != nil || flags&0x2 == 0 {
			continue
		}
		if e, ok := entry(f[0], f[3]); ok {
			out = append(out, e)
		}
	}
	return out
}

var (
	// Windows: "  192.0.2.1           00-11-22-33-44-55     dinâmico" (o tipo vem na língua do sistema).
	winARP = regexp.MustCompile(`^\s*(\d{1,3}(?:\.\d{1,3}){3})\s+([0-9A-Fa-f]{2}(?:-[0-9A-Fa-f]{2}){5})\s`)
	// macOS: "? (192.0.2.1) at 0:11:22:3:44:55 on en0 ifscope [ethernet]".
	bsdARP = regexp.MustCompile(`\((\d{1,3}(?:\.\d{1,3}){3})\) at ([0-9A-Fa-f]{1,2}(?::[0-9A-Fa-f]{1,2}){5}) `)
)

// ParseArpA lê a saída do "arp -a" do Windows ou do "arp -an" do macOS.
func ParseArpA(text string) []Entry {
	var out []Entry
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := winARP.FindStringSubmatch(line + " ")
		if m == nil {
			m = bsdARP.FindStringSubmatch(line)
		}
		if m == nil {
			continue
		}
		if e, ok := entry(m[1], m[2]); ok {
			out = append(out, e)
		}
	}
	return out
}

// parseIPNet lê a tabela ARP como a biblioteca do Windows a entrega (MIB_IPNETTABLE): a contagem e, de 24 em 24 bytes, a
// placa, o tamanho do MAC, o MAC, o endereço e o tipo.
func parseIPNet(b []byte) []Entry {
	const row, macLen, invalid = 24, 6, 2
	if len(b) < 4 {
		return nil
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	var out []Entry
	for ; n > 0 && len(b) >= row; n, b = n-1, b[row:] {
		if binary.LittleEndian.Uint32(b[4:]) != macLen || binary.LittleEndian.Uint32(b[20:]) == invalid {
			continue
		}
		if e, ok := entry(netip.AddrFrom4([4]byte(b[16:20])).String(), net.HardwareAddr(b[8:14]).String()); ok {
			out = append(out, e)
		}
	}
	return out
}
