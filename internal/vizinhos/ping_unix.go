//go:build !windows

package vizinhos

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/netip"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// openICMP: o soquete que recebe o pacote inteiro, com o TTL. O agente é root. O macOS dá o mesmo a qualquer conta pelo
// soquete de datagrama.
func openICMP() (int, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_RAW, unix.IPPROTO_ICMP)
	if err != nil && runtime.GOOS == "darwin" {
		fd, err = unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, unix.IPPROTO_ICMP)
	}
	if err != nil {
		return -1, err
	}
	unix.CloseOnExec(fd)
	tv := unix.NsecToTimeval(int64(200 * time.Millisecond))
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// CanPing: este computador deixa pingar.
func CanPing() bool {
	fd, err := openICMP()
	if err != nil {
		return false
	}
	_ = unix.Close(fd)
	return true
}

// pingAll pergunta a cada endereço e devolve o TTL de quem respondeu.
func pingAll(ctx context.Context, ips []netip.Addr) (map[netip.Addr]int, error) {
	out := map[netip.Addr]int{}
	if len(ips) == 0 {
		return out, nil
	}
	fd, err := openICMP()
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	id := uint16(rand.IntN(1 << 16)) // #nosec G404 G115 -- só para casar a resposta
	rctx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 1500)
		for rctx.Err() == nil {
			n, _, err := unix.Recvfrom(fd, buf, 0)
			if err != nil {
				if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
					continue
				}
				return
			}
			if from, seq, ttl, ok := echoReply(buf[:n], id); ok && int(seq) < len(ips) && ips[seq] == from {
				out[from] = ttl
			}
		}
	}()
	for i, ip := range ips {
		if i > 0 && !pause(ctx, pingPace) {
			break
		}
		// O endereço que a rede recusa na hora (sem rota, bloqueio) fica sem resposta, como os outros.
		_ = unix.Sendto(fd, echoRequest(id, uint16(i)), 0, &unix.SockaddrInet4{Addr: ip.As4()}) // #nosec G115 -- no máximo MaxSweep
	}
	pause(ctx, pingWait)
	stop()
	wg.Wait()
	return out, ctx.Err()
}
