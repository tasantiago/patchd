// Package inuse diz por que um arquivo só abre para leitura: quem está com ele, ou o que impede de gravar. O Word, o
// Excel, o PowerPoint e o LibreOffice deixam, ao lado do arquivo aberto, uma marca com o nome de quem o abriu. É para "Um
// arquivo só abre para leitura" da Central (docs/resolver.md), com a conta da própria pessoa: o arquivo não é lido nem
// mudado, e nada sai do computador.
package inuse

import (
	"cmp"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/texto"
)

// Mark é a marca de quem está com o arquivo.
type Mark struct {
	Name    string    // como o programa chama a pessoa: "Ana Souza"
	Account string    // a conta dela: EXEMPLO\ana.souza; vazio: não se sabe
	Host    string    // o computador; só o LibreOffice diz
	At      time.Time // desde quando
	Mine    bool      // é a própria pessoa
}

// Who: "Ana Souza (EXEMPLO\ana.souza)".
func (m Mark) Who() string {
	if m.Name != "" && m.Account != "" && !strings.EqualFold(m.Name, m.Account) {
		return m.Name + " (" + m.Account + ")"
	}
	return cmp.Or(m.Name, m.Account)
}

// File é o que se viu de um arquivo.
type File struct {
	Path     string
	Mark     *Mark
	Locked   bool     // alguém, ou algum programa, não deixa gravar nele agora
	Programs []string // os deste computador que o têm aberto
	Denied   bool     // a conta da pessoa só pode ler
	ReadOnly bool     // está marcado como somente leitura
	Web      bool     // veio da internet ou do e-mail: o Office abre protegido
	Temp     bool     // foi aberto de dentro do e-mail; quem chama é que sabe
	Gone     bool     // não está mais lá
	Silent   bool     // não deu para conferir: o servidor da pasta não respondeu, ou não deixou ver
}

const (
	limit    = 6 * time.Second
	maxFiles = 12
	maxMark  = 4 << 10
	maxName  = 54 // o que cabe na marca do Office
)

// Look confere cada arquivo, todos de uma vez: um servidor mudo não segura os outros.
func Look(ctx context.Context, paths []string) []File {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	paths = paths[:min(len(paths), maxFiles)]
	out := make([]File, len(paths))
	var mu sync.Mutex
	left := make(chan struct{}, len(paths))
	for i, p := range paths {
		out[i] = File{Path: p, Silent: true}
		go func() {
			f := look(p)
			mu.Lock()
			out[i] = f
			mu.Unlock()
			left <- struct{}{}
		}()
	}
wait:
	for range paths {
		select {
		case <-left:
		case <-ctx.Done():
			break wait
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return append([]File(nil), out...) // o que terminar depois não muda o que já foi lido
}

func look(path string) File {
	f := File{Path: path}
	fi, err := os.Stat(path) // #nosec G304 G703 -- só confere, com a conta da própria pessoa
	if err != nil || !fi.Mode().IsRegular() {
		f.Silent = err != nil && (!os.IsNotExist(err) || unreachable(path))
		f.Gone = !f.Silent
		return f
	}
	probe(&f)
	if f.Mark = markOf(path); f.Mark == nil {
		return f
	}
	f.Silent = false // a marca já diz quem está com ele
	if f.Mark.Mine && len(f.Programs) == 0 {
		f.Programs = openHere()
	}
	return f
}

// markOf procura a marca ao lado do arquivo.
func markOf(path string) *Mark {
	dir, name := filepath.Split(path)
	if b, at, ok := small(dir + ".~lock." + name + "#"); ok {
		if m, ok := parseLibre(b); ok {
			m.At = cmp.Or(m.At, at)
			m.Mine = isMe(m)
			return &m
		}
	}
	for _, n := range officeMarks(name) {
		b, at, ok := small(dir + n)
		if !ok {
			continue
		}
		m := Mark{Name: parseOffice(b), At: at}
		m.Account, m.Mine = ownerOf(dir + n)
		if m.Name != "" || m.Account != "" || m.Mine {
			return &m
		}
	}
	return nil
}

// officeMarks são os nomes que a marca do Office pode ter: "~$" na frente; no Word, no lugar da primeira ou das duas
// primeiras letras, conforme o tamanho do nome.
func officeMarks(name string) []string {
	r := []rune(name)
	out := []string{"~$" + name}
	for n := 2; n >= 1; n-- {
		if len(r) > n+1 {
			out = append(out, "~$"+string(r[n:]))
		}
	}
	return out
}

func small(path string) (b []byte, at time.Time, ok bool) {
	f, err := os.Open(path) // #nosec G304 G703 -- a marca ao lado do arquivo, com a conta da própria pessoa
	if err != nil {
		return nil, at, false
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxMark {
		return nil, at, false
	}
	b, err = io.ReadAll(io.LimitReader(f, maxMark))
	return b, fi.ModTime(), err == nil
}

// parseOffice lê o nome guardado no "~$": o tamanho e as letras, primeiro em ANSI e depois em UTF-16. A segunda cópia
// começa no byte 54 (Word) ou 55 (Excel e PowerPoint).
func parseOffice(b []byte) string {
	for _, at := range []int{maxName, maxName + 1} {
		if at+2 > len(b) {
			break
		}
		n := int(b[at]) | int(b[at+1])<<8
		if n == 0 || n > maxName || at+2+2*n > len(b) {
			continue
		}
		u := make([]uint16, n)
		for i := range u {
			u[i] = uint16(b[at+2+2*i]) | uint16(b[at+3+2*i])<<8
		}
		if s := person(string(utf16.Decode(u))); s != "" {
			return s
		}
	}
	if len(b) == 0 || int(b[0]) >= len(b) || b[0] > maxName {
		return ""
	}
	r := make([]rune, 0, b[0])
	for _, c := range b[1 : 1+int(b[0])] {
		r = append(r, rune(c)) // as letras acentuadas do português são as mesmas
	}
	return person(string(r))
}

// person limpa um nome; vazio: não é um nome.
func person(s string) string {
	s = strings.TrimSpace(s)
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }) {
		return ""
	}
	return texto.Clip(texto.Clean(s), 80)
}

// parseLibre lê o ".~lock.": o nome, a conta, o computador e a hora, entre vírgulas.
func parseLibre(b []byte) (m Mark, ok bool) {
	var f []string
	var cur strings.Builder
	escaped := false
	for _, r := range string(b) {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == ',' || r == ';':
			f = append(f, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
		if len(f) == 5 {
			break
		}
	}
	if len(f) < 4 {
		return m, false
	}
	m.Name, m.Account, m.Host = person(f[0]), person(strings.ReplaceAll(f[1], "/", `\`)), person(f[2])
	if at, err := time.ParseInLocation("02.01.2006 15:04", strings.TrimSpace(f[3]), time.Local); err == nil {
		m.At = at
	}
	return m, m.Name != "" || m.Account != ""
}

// isMe: a marca do LibreOffice é desta conta, neste computador.
func isMe(m Mark) bool {
	host, _ := os.Hostname()
	return sameUser(m.Account, account()) && (m.Host == "" || strings.EqualFold(m.Host, host))
}

// sameUser compara só o usuário: o domínio nem sempre vem.
func sameUser(a, b string) bool {
	last := func(s string) string { return s[strings.LastIndexAny(s, `\/`)+1:] }
	return last(a) != "" && strings.EqualFold(last(a), last(b))
}
