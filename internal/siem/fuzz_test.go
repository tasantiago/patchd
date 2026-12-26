package siem

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/store"
)

// FuzzLinha: com qualquer texto vindo de fora, um evento é uma linha só, o CEF tem os sete separadores do cabeçalho e o JSON se lê de volta.
func FuzzLinha(f *testing.F) {
	f.Add("ana", "login.recusado", "PC-1", "motivo", "192.0.2.1")
	f.Add("a|b=c\\", "x\n<1>", "\r\n", "sessão #1 · sh · 5 s · a", "telegram")
	f.Add("\x00\xff", strings.Repeat("a.", 50), "\u2028", "}{\"", "::ffff:192.0.2.1")
	f.Fuzz(func(t *testing.T, user, action, target, detail, remote string) {
		e := FromAudit(store.AuditEvent{ID: 1, At: quando, Username: user, Action: action, Target: target, Detail: detail, Remote: remote}, nil, rotulo)
		s := FromSecurity(store.SecurityEvent{ID: 1, At: quando, Action: action, Target: target, Detail: detail, Remote: remote}, nil)
		for _, x := range []Event{e, s} {
			c, j := x.Line(CEF, target, "v1"), x.Line(JSON, target, "v1")
			if bytes.ContainsAny(c, "\r\n") || bytes.ContainsAny(j, "\r\n") {
				t.Fatalf("mais de uma linha: %q %q", c, j)
			}
			for _, l := range [][]byte{c, j} {
				if p := bytes.SplitN(l, []byte(" "), 8); len(p) != 8 || string(p[1][:4]) != "2026" || string(p[3]) != "patchd" || string(p[6]) != "-" {
					t.Fatalf("cabeçalho: %q", l)
				}
			}
			text := func(l []byte) []byte { return bytes.SplitN(l, []byte(" "), 8)[7] }
			if !json.Valid(text(j)) || !utf8.Valid(j) {
				t.Fatalf("JSON: %q", j)
			}
			body, _ := strings.CutPrefix(string(text(c)), "CEF:0|")
			n, esc := 0, false
			for k := 0; k < len(body) && n < 6; k++ {
				switch {
				case esc:
					esc = false
				case body[k] == '\\':
					esc = true
				case body[k] == '|':
					if n++; n == 6 && !strings.HasPrefix(body[k+1:], "rt=1798211045120 externalId=") {
						t.Fatalf("CEF: %q", c)
					}
				}
			}
			if n != 6 {
				t.Fatalf("CEF sem os separadores: %q", c)
			}
		}
	})
}
