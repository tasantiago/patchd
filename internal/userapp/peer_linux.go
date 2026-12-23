package userapp

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// No Linux, qualquer usuário lê a linha de comando dos processos dos outros (ps), e o endereço da
// página, com o segredo, vai na do navegador. Numa máquina com mais de uma pessoa conectada, o
// segredo sozinho não basta: a conexão tem de ser de um processo da própria pessoa. O dono de cada
// conexão está nas tabelas do kernel.

// tcpTables: as conexões IPv4 e as IPv6 (há navegador que usa um socket IPv6 também para 127.0.0.1).
var tcpTables = []string{"/proc/net/tcp", "/proc/net/tcp6"}

// ownPeer: quem está do outro lado da conexão local é a própria pessoa (ou o root).
func ownPeer(c net.Conn) bool {
	peer, err1 := netip.ParseAddrPort(c.RemoteAddr().String())
	self, err2 := netip.ParseAddrPort(c.LocalAddr().String())
	if err1 != nil || err2 != nil {
		return false
	}
	readable := false
	for _, table := range tcpTables {
		f, err := os.Open(table) // #nosec G304 -- caminhos fixos do kernel
		if err != nil {
			// Sem a tabela neste sistema, não há como saber: vale só o segredo, como antes. Um erro que
			// alguém de fora poderia causar (descritores esgotados) recusa.
			if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
				readable = true
			}
			continue
		}
		readable = true
		uid, ok := socketOwner(f, peer, self)
		_ = f.Close()
		if ok {
			return uid == os.Getuid() || uid == 0
		}
	}
	return !readable
}

// socketOwner acha na tabela a conexão que sai de local para remote e devolve o dono. A que já foi
// fechada pelo processo não conta (o kernel a mostra sem inode e como se fosse do root).
func socketOwner(r io.Reader, local, remote netip.AddrPort) (uid int, ok bool) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 || f[9] == "0" {
			continue
		}
		l, ok1 := kernelAddr(f[1])
		if !ok1 || l != local {
			continue
		}
		if rem, ok2 := kernelAddr(f[2]); !ok2 || rem != remote {
			continue
		}
		uid, err := strconv.Atoi(f[7])
		return uid, err == nil
	}
	return 0, false
}

// kernelAddr lê "0100007F:1F90": o endereço em palavras de 32 bits na ordem da máquina, e a porta.
func kernelAddr(s string) (netip.AddrPort, bool) {
	host, port, _ := strings.Cut(s, ":")
	b, err := hex.DecodeString(host)
	p, perr := strconv.ParseUint(port, 16, 16)
	if err != nil || perr != nil || len(b) != 4 && len(b) != 16 {
		return netip.AddrPort{}, false
	}
	for i := 0; i < len(b); i += 4 {
		binary.NativeEndian.PutUint32(b[i:], binary.BigEndian.Uint32(b[i:]))
	}
	a, _ := netip.AddrFromSlice(b)
	return netip.AddrPortFrom(a.Unmap(), uint16(p)), true
}
