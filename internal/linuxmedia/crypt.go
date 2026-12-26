package linuxmedia

import (
	"crypto/rand"
	"crypto/sha512"
	"strings"
)

// O resumo de senha que o instalador do Linux espera no arquivo de resposta: o SHA-512-crypt do /etc/shadow (akkadia.org/drepper/SHA-crypt.txt).

const (
	cryptAlphabet = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	cryptRounds   = 5000 // o de costume: sem ele escrito, é este
)

// HashPassword resume a senha com um sal novo: "$6$sal$resumo".
func HashPassword(password string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = cryptAlphabet[b[i]&63]
	}
	return sha512Crypt(password, string(b))
}

func sha512Crypt(password, salt string) string {
	p, s := []byte(password), []byte(salt)
	// repeat: o resumo repetido até o tamanho.
	repeat := func(sum []byte, n int) []byte {
		out := make([]byte, 0, n+len(sum))
		for len(out) < n {
			out = append(out, sum...)
		}
		return out[:n]
	}
	b := sha512.Sum512([]byte(password + salt + password))
	h := sha512.New()
	h.Write(p)
	h.Write(s)
	h.Write(repeat(b[:], len(p)))
	for n := len(p); n > 0; n >>= 1 {
		if n&1 != 0 {
			h.Write(b[:])
		} else {
			h.Write(p)
		}
	}
	a := h.Sum(nil)
	h.Reset()
	for range p {
		h.Write(p)
	}
	pp := repeat(h.Sum(nil), len(p))
	h.Reset()
	for range 16 + int(a[0]) {
		h.Write(s)
	}
	ss := repeat(h.Sum(nil), len(s))
	for i := range cryptRounds {
		h.Reset()
		if i&1 != 0 {
			h.Write(pp)
		} else {
			h.Write(a)
		}
		if i%3 != 0 {
			h.Write(ss)
		}
		if i%7 != 0 {
			h.Write(pp)
		}
		if i&1 != 0 {
			h.Write(a)
		} else {
			h.Write(pp)
		}
		a = h.Sum(nil)
	}
	var out strings.Builder
	out.WriteString("$6$" + salt + "$")
	put := func(x, y, z byte, n int) {
		for v := uint(x)<<16 | uint(y)<<8 | uint(z); n > 0; n-- {
			out.WriteByte(cryptAlphabet[v&63])
			v >>= 6
		}
	}
	// A ordem dos bytes é a da especificação: três índices que giram 21 a cada volta.
	x, y, z := 0, 21, 42
	for range 21 {
		put(a[x], a[y], a[z], 4)
		x, y, z = y+1, z+1, x+1
	}
	put(0, 0, a[63], 2)
	return out.String()
}
