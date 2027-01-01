package vizinhos

import (
	"context"
	"encoding/binary"
	"net/netip"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// O ping e a tabela ARP pela biblioteca de rede do próprio Windows (iphlpapi), a mesma do ping.exe e do arp.exe: sem
// abrir programa nenhum e sem soquete bruto (docs/antivirus.md).
var (
	iphlpapi        = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreate  = iphlpapi.NewProc("IcmpCreateFile")
	procIcmpClose   = iphlpapi.NewProc("IcmpCloseHandle")
	procIcmpEcho    = iphlpapi.NewProc("IcmpSendEcho")
	procIPNetTable  = iphlpapi.NewProc("GetIpNetTable")
	pingAtOnce      = 16
	invalidHandleAt = ^uintptr(0)
)

// icmpEchoReply: o ICMP_ECHO_REPLY.
type icmpEchoReply struct {
	Address, Status, RTT uint32
	DataSize, Reserved   uint16
	Data                 uintptr
	TTL, TOS, Flags      uint8
	OptionsSize          uint8
	OptionsData          uintptr
}

// CanPing: a biblioteca tem o que é preciso.
func CanPing() bool {
	return procIcmpCreate.Find() == nil && procIcmpClose.Find() == nil && procIcmpEcho.Find() == nil
}

func pingOne(ip netip.Addr) (ttl int, ok bool) {
	h, _, _ := procIcmpCreate.Call()
	if h == 0 || h == invalidHandleAt {
		return 0, false
	}
	defer procIcmpClose.Call(h) //nolint:errcheck // fechar o que se abriu
	a := ip.As4()
	dst := binary.LittleEndian.Uint32(a[:]) // na memória, na ordem da rede
	text := []byte(pingText)
	var reply [64]uint64                                                                                    // alinhado, com folga para o texto de volta e um erro do ICMP
	n, _, _ := procIcmpEcho.Call(h, uintptr(dst), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), 0, // #nosec G103 -- IcmpSendEcho
		uintptr(unsafe.Pointer(&reply[0])), unsafe.Sizeof(reply), uintptr(pingWait/time.Millisecond)) // #nosec G103 -- IcmpSendEcho
	if n == 0 {
		return 0, false
	}
	r := (*icmpEchoReply)(unsafe.Pointer(&reply[0])) // #nosec G103 -- o que a função escreveu
	return int(r.TTL), r.Status == 0 && r.Address == dst && r.TTL > 0
}

// pingAll pergunta a cada endereço e devolve o TTL de quem respondeu.
func pingAll(ctx context.Context, ips []netip.Addr) (map[netip.Addr]int, error) {
	out := map[netip.Addr]int{}
	if !CanPing() {
		return nil, windows.ERROR_PROC_NOT_FOUND
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, pingAtOnce)
	for i, ip := range ips {
		if i > 0 && !pause(ctx, pingPace) {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if ttl, ok := pingOne(ip); ok {
				mu.Lock()
				out[ip] = ttl
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out, ctx.Err()
}
