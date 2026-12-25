// Package msitest lê um .msi para os testes: abre o arquivo composto, o banco e os gabinetes, conferindo o que o Windows confere.
package msitest

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

var le = binary.LittleEndian

// Package é um pacote aberto.
type Package struct {
	Streams map[string][]byte   // o nome já decifrado; o das tabelas começa com !
	Tables  map[string][][]any  // as linhas: textos, números (int) e nil
	Columns map[string][]string // os nomes das colunas
}

// Open abre o pacote.
func Open(b []byte) (*Package, error) {
	raw, err := compound(b)
	if err != nil {
		return nil, err
	}
	p := &Package{Streams: map[string][]byte{}, Tables: map[string][][]any{}, Columns: map[string][]string{}}
	for name, data := range raw {
		p.Streams[decodeName([]rune(name))] = data
	}
	pool, err := p.strings()
	if err != nil {
		return nil, err
	}
	columns, err := rows(p.Streams["!_Columns"], []uint16{0x2D40, 0x2502, 0x0D40, 0x0502}, pool)
	if err != nil {
		return nil, fmt.Errorf("_Columns: %w", err)
	}
	tables, err := rows(p.Streams["!_Tables"], []uint16{0x2D40}, pool)
	if err != nil {
		return nil, fmt.Errorf("_Tables: %w", err)
	}
	for _, t := range tables {
		name := t[0].(string)
		var types []uint16
		for _, c := range columns {
			if c[0] == name {
				if c[1] != len(types)+1 {
					return nil, fmt.Errorf("%s: coluna %v fora de ordem", name, c)
				}
				types = append(types, uint16(c[3].(int))) // #nosec G115 -- os 16 bits do tipo
				p.Columns[name] = append(p.Columns[name], c[2].(string))
			}
		}
		if len(types) == 0 {
			return nil, fmt.Errorf("%s: sem colunas", name)
		}
		if p.Tables[name], err = rows(p.Streams["!"+name], types, pool); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return p, nil
}

// Row é a linha da tabela com esta chave, por coluna.
func (p *Package) Row(table string, key ...any) map[string]any {
	for _, r := range p.Tables[table] {
		if slices.Equal(r[:len(key)], key) {
			m := map[string]any{}
			for i, c := range p.Columns[table] {
				m[c] = r[i]
			}
			return m
		}
	}
	return nil
}

func decodeName(name []rune) string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._"
	var out strings.Builder
	for i, c := range name {
		switch {
		case i == 0 && c == 0x4840:
			out.WriteByte('!')
		case c >= 0x3800 && c < 0x4800:
			c -= 0x3800
			out.WriteByte(alphabet[c&63])
			out.WriteByte(alphabet[c>>6])
		case c >= 0x4800 && c < 0x4840:
			out.WriteByte(alphabet[c-0x4800])
		default:
			out.WriteRune(c)
		}
	}
	return out.String()
}

func (p *Package) strings() ([]string, error) {
	index, text := p.Streams["!_StringPool"], p.Streams["!_StringData"]
	if len(index) < 4 || le.Uint32(index) != 1252 {
		return nil, errors.New("a página de códigos não é a 1252")
	}
	pool := []string{""}
	for i := 4; i < len(index); i += 4 {
		n := int(le.Uint16(index[i:]))
		if le.Uint16(index[i+2:]) == 0 || n > len(text) {
			return nil, fmt.Errorf("texto %d sem uso ou além do fim", len(pool))
		}
		var s []rune
		for _, c := range text[:n] {
			s = append(s, rune(c))
		}
		pool, text = append(pool, string(s)), text[n:]
	}
	if len(text) > 0 {
		return nil, errors.New("sobrou texto")
	}
	return pool, nil
}

func rows(b []byte, types []uint16, pool []string) ([][]any, error) {
	width := 0
	size := func(t uint16) int {
		if t&0x0800 == 0 && t&0xFF == 4 {
			return 4
		}
		return 2
	}
	for _, t := range types {
		width += size(t)
	}
	if len(b)%width != 0 {
		return nil, fmt.Errorf("%d bytes em linhas de %d", len(b), width)
	}
	n := len(b) / width
	out := make([][]any, n)
	keys := make([][]uint32, n)
	at := 0
	for _, t := range types {
		for i := range n {
			var v uint32
			if size(t) == 4 {
				v = le.Uint32(b[at:])
			} else {
				v = uint32(le.Uint16(b[at:]))
			}
			at += size(t)
			if t&0x2000 != 0 {
				keys[i] = append(keys[i], v)
			}
			var x any
			switch {
			case v == 0:
				if t&0x1000 == 0 {
					return nil, errors.New("coluna obrigatória vazia")
				}
			case t&0x0800 != 0:
				if int(v) >= len(pool) {
					return nil, fmt.Errorf("texto %d não existe", v)
				}
				x = pool[v]
			case size(t) == 4:
				x = int(int32(v ^ 0x80000000)) // #nosec G115 -- o número de volta
			default:
				x = int(int16(v ^ 0x8000)) // #nosec G115 -- idem
			}
			out[i] = append(out[i], x)
		}
	}
	for i := 1; i < n; i++ { // o Windows procura pela chave supondo a ordem
		if slices.Compare(keys[i-1], keys[i]) >= 0 {
			return nil, errors.New("linhas fora da ordem das chaves")
		}
	}
	return out, nil
}

// compound abre o arquivo composto. O nome de cada fluxo vem como está.
func compound(b []byte) (map[string][]byte, error) {
	const free, end, fatSect, difSect = 0xFFFFFFFF, 0xFFFFFFFE, 0xFFFFFFFD, 0xFFFFFFFC
	if len(b) < 512 || len(b)%512 != 0 || !bytes.HasPrefix(b, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) || le.Uint16(b[0x1A:]) != 3 {
		return nil, errors.New("não é um arquivo composto da versão 3")
	}
	sector := func(n uint32) ([]byte, error) {
		at := (int(n) + 1) * 512
		if at+512 > len(b) {
			return nil, fmt.Errorf("setor %d além do fim", n)
		}
		return b[at : at+512], nil
	}
	var where []uint32
	for i := range 109 {
		if n := le.Uint32(b[0x4C+4*i:]); n != free {
			where = append(where, n)
		}
	}
	difs := 0
	var difAt []uint32
	for n := le.Uint32(b[0x44:]); n != end; difs++ {
		s, err := sector(n)
		if err != nil {
			return nil, err
		}
		difAt = append(difAt, n)
		for i := range 127 {
			if v := le.Uint32(s[4*i:]); v != free {
				where = append(where, v)
			}
		}
		n = le.Uint32(s[508:])
	}
	if len(where) != int(le.Uint32(b[0x2C:])) || difs != int(le.Uint32(b[0x48:])) {
		return nil, errors.New("o cabeçalho e a FAT não concordam")
	}
	var fat []uint32
	for _, n := range where {
		s, err := sector(n)
		if err != nil {
			return nil, err
		}
		for i := range 128 {
			fat = append(fat, le.Uint32(s[4*i:]))
		}
	}
	for _, n := range where {
		if fat[n] != fatSect {
			return nil, errors.New("um setor da FAT não está marcado")
		}
	}
	for _, n := range difAt {
		if fat[n] != difSect {
			return nil, errors.New("um setor da DIFAT não está marcado")
		}
	}
	used := map[uint32]bool{}
	chain := func(n uint32) ([]byte, error) {
		var out []byte
		for n != end {
			if int(n) >= len(fat) || used[n] {
				return nil, fmt.Errorf("setor %d repetido ou além da FAT", n)
			}
			used[n] = true
			s, err := sector(n)
			if err != nil {
				return nil, err
			}
			out, n = append(out, s...), fat[n]
		}
		return out, nil
	}
	dir, err := chain(le.Uint32(b[0x30:]))
	if err != nil {
		return nil, err
	}
	miniFAT, err := chain(le.Uint32(b[0x3C:]))
	if err != nil {
		return nil, err
	}
	root := dir[:128]
	mini, err := chain(le.Uint32(root[0x74:]))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	names := func(e []byte) []uint16 {
		n := int(le.Uint16(e[0x40:]))/2 - 1
		var u []uint16
		for i := range max(n, 0) {
			u = append(u, le.Uint16(e[2*i:]))
		}
		return u
	}
	less := func(a, b []uint16) bool {
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return slices.CompareFunc(a, b, func(x, y uint16) int { return int(unicode.ToUpper(rune(x))) - int(unicode.ToUpper(rune(y))) }) < 0
	}
	// A pasta é uma árvore rubro-negra em ordem: todo caminho até o fim passa pelo mesmo número de nós pretos.
	var last []uint16
	var walk func(n uint32, redAbove bool) (int, error)
	walk = func(n uint32, redAbove bool) (int, error) {
		if n == free {
			return 1, nil
		}
		if int(n+1)*128 > len(dir) {
			return 0, errors.New("entrada além da pasta")
		}
		e := dir[n*128 : (n+1)*128]
		red := e[0x43] == 0
		if e[0x42] != 2 || red && redAbove {
			return 0, errors.New("a árvore da pasta não é rubro-negra")
		}
		left, err := walk(le.Uint32(e[0x44:]), red)
		if err != nil {
			return 0, err
		}
		name := names(e)
		if last != nil && !less(last, name) {
			return 0, errors.New("a pasta está fora de ordem")
		}
		last = name
		size := int(le.Uint64(e[0x78:])) // #nosec G115 -- um arquivo de teste
		start := le.Uint32(e[0x74:])
		var data []byte
		if size >= 4096 {
			if data, err = chain(start); err != nil {
				return 0, err
			}
		} else {
			for m := start; m != end; m = le.Uint32(miniFAT[4*m:]) {
				if int(m+1)*64 > len(mini) {
					return 0, errors.New("setor pequeno além do fim")
				}
				data = append(data, mini[m*64:(m+1)*64]...)
			}
		}
		if size > len(data) || len(data)-size >= 512 {
			return 0, fmt.Errorf("o fluxo tem %d bytes, e a corrente, %d", size, len(data))
		}
		out[string(utf16.Decode(name))] = data[:size]
		right, err := walk(le.Uint32(e[0x48:]), red)
		if err != nil {
			return 0, err
		}
		if left != right {
			return 0, errors.New("a árvore da pasta não está equilibrada")
		}
		if !red {
			left++
		}
		return left, nil
	}
	_, err = walk(le.Uint32(root[0x4C:]), false)
	return out, err
}

// Cabinet abre um gabinete: os arquivos, na ordem.
func Cabinet(b []byte) (names []string, files map[string][]byte, err error) {
	if len(b) < 44 || string(b[:4]) != "MSCF" || int(le.Uint32(b[8:])) != len(b) || le.Uint16(b[26:]) != 1 {
		return nil, nil, errors.New("não é um gabinete de uma pasta só")
	}
	type file struct {
		name     string
		size, at int
	}
	var list []file
	at := int(le.Uint32(b[16:]))
	for range le.Uint16(b[28:]) {
		end := bytes.IndexByte(b[at+16:], 0)
		if end < 0 {
			return nil, nil, errors.New("nome sem fim")
		}
		list = append(list, file{string(b[at+16 : at+16+end]), int(le.Uint32(b[at:])), int(le.Uint32(b[at+4:]))})
		at += 16 + end + 1
	}
	if at != int(le.Uint32(b[36:])) {
		return nil, nil, errors.New("os dados não começam onde a pasta diz")
	}
	var all []byte
	for range le.Uint16(b[40:]) {
		n, plain := int(le.Uint16(b[at+4:])), int(le.Uint16(b[at+6:]))
		block := b[at+8 : at+8+n]
		sum := uint32(0)
		for _, part := range [][]byte{block, b[at+4 : at+8]} {
			for len(part) >= 4 {
				sum, part = sum^le.Uint32(part), part[4:]
			}
			var rest uint32
			for _, c := range part {
				rest = rest<<8 | uint32(c)
			}
			sum ^= rest
		}
		if sum != le.Uint32(b[at:]) || !bytes.HasPrefix(block, []byte("CK")) || n > 32<<10+12 {
			return nil, nil, errors.New("bloco estragado")
		}
		out, err := io.ReadAll(flate.NewReader(bytes.NewReader(block[2:])))
		if err != nil || len(out) != plain {
			return nil, nil, fmt.Errorf("bloco de %d bytes abriu com %d: %w", plain, len(out), err)
		}
		all = append(all, out...)
		at += 8 + n
	}
	files = map[string][]byte{}
	for _, f := range list {
		if f.at+f.size > len(all) {
			return nil, nil, errors.New("arquivo além do fim")
		}
		names, files[f.name] = append(names, f.name), all[f.at:f.at+f.size]
	}
	return names, files, nil
}
