package vizinhos

import (
	"context"
	"encoding/binary"
	"net/netip"
	"time"
)

// O ping de quem está em volta (docs/vizinhos.md, "Está ligado?"). Um pacote por endereço, devagar, com um texto que
// diz quem perguntou: a equipe de rede que o vir numa captura sabe o que é.
const (
	pingPace = 100 * time.Millisecond // um endereço a cada tanto: uma rede de 254 leva meio minuto
	pingWait = time.Second            // a resposta que demora mais que isso não conta
	pingText = "patchd: este computador esta ligado?"
)

// pause espera d. false: acabou o tempo de quem pediu.
func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// echoRequest monta a pergunta (ICMP tipo 8), com o resumo de verificação.
func echoRequest(id, seq uint16) []byte {
	b := make([]byte, 8, 8+len(pingText))
	b[0] = 8
	binary.BigEndian.PutUint16(b[4:], id)
	binary.BigEndian.PutUint16(b[6:], seq)
	b = append(b, pingText...)
	binary.BigEndian.PutUint16(b[2:], checksum(b))
	return b
}

func checksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	if len(b)%2 == 1 {
		s += uint32(b[len(b)-1]) << 8
	}
	for s > 0xffff {
		s = s>>16 + s&0xffff
	}
	return ^uint16(s) // #nosec G115 -- acima: cabe em 16 bits
}

// echoReply lê um pacote IPv4 inteiro. ok false: não é a resposta (tipo 0) a uma pergunta com este id.
func echoReply(p []byte, id uint16) (from netip.Addr, seq uint16, ttl int, ok bool) {
	if len(p) < 20 || p[0]>>4 != 4 || p[9] != 1 {
		return from, 0, 0, false
	}
	head := int(p[0]&0x0f) * 4
	if head < 20 || len(p) < head+8 {
		return from, 0, 0, false
	}
	m := p[head:]
	if m[0] != 0 || m[1] != 0 || binary.BigEndian.Uint16(m[4:]) != id || p[8] == 0 {
		return from, 0, 0, false
	}
	return netip.AddrFrom4([4]byte(p[12:16])), binary.BigEndian.Uint16(m[6:]), int(p[8]), true
}
