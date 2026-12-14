// Package totp: o código de 6 dígitos dos autenticadores (Google Authenticator, Microsoft
// Authenticator, FreeOTP...), RFC 6238 com SHA-1 e passos de 30 segundos, o padrão que todos
// leem pelo QR (otpauth://). Usado pelo robô do Telegram (docs/telegram.md).
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- o HMAC-SHA1 é o do RFC 6238 e o único que todos os autenticadores aceitam
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	Period    = 30 // segundos por passo
	Digits    = 6
	SecretLen = 20 // bytes (160 bits, o recomendado pela RFC 4226)
	// Skew: aceita o passo anterior e o seguinte (relógio do celular um pouco fora).
	Skew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret sorteia o segredo.
func NewSecret() []byte {
	s := make([]byte, SecretLen)
	_, _ = rand.Read(s) // crypto/rand não falha (Go 1.24+)
	return s
}

// Text: o segredo como o autenticador pede na digitação manual (base32, em grupos de 4).
func Text(secret []byte) string {
	s := b32.EncodeToString(secret)
	var b strings.Builder
	for i := 0; i < len(s); i += 4 {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(s[i:min(i+4, len(s))])
	}
	return b.String()
}

// URI: o otpauth:// do QR. issuer e account aparecem no aplicativo.
func URI(secret []byte, issuer, account string) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{"secret": {b32.EncodeToString(secret)}, "issuer": {issuer}, "algorithm": {"SHA1"},
		"digits": {fmt.Sprint(Digits)}, "period": {fmt.Sprint(Period)}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Step: o passo do instante.
func Step(t time.Time) int64 { return t.Unix() / Period }

func code(secret []byte, step int64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) // #nosec G115 -- passo de um instante depois de 1970
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	h := m.Sum(nil)
	off := h[len(h)-1] & 0x0f
	v := binary.BigEndian.Uint32(h[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, v%mod)
}

// Code: o código do passo.
func Code(secret []byte, step int64) string { return code(secret, step, Digits) }

// Verify confere o código em now, com a folga de Skew passos, e devolve o passo que bateu
// (quem chama recusa um passo já usado: o mesmo código não vale duas vezes).
func Verify(secret []byte, given string, now time.Time) (int64, bool) {
	given = strings.ReplaceAll(strings.TrimSpace(given), " ", "")
	if len(given) != Digits {
		return 0, false
	}
	s := Step(now)
	for d := int64(-Skew); d <= Skew; d++ {
		if subtle.ConstantTimeCompare([]byte(Code(secret, s+d)), []byte(given)) == 1 {
			return s + d, true
		}
	}
	return 0, false
}
