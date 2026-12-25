// Package msi escreve um pacote do Windows Installer (.msi) sem ferramenta de fora: um arquivo composto, com um banco de tabelas dentro
// ([MS-CFB] e "Windows Installer Database", na documentação da Microsoft).
//
// Só escreve, e só o que um pacote simples precisa: tabelas de textos e números, o resumo e os gabinetes.
package msi

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// Codepage dos textos: a do Windows em português.
const Codepage = 1252

// Type é o tipo de uma coluna, como o Windows Installer o guarda.
type Type uint16

const (
	typeValid     Type = 0x0100
	typeLocalized Type = 0x0200
	typeShort     Type = 0x0400
	typeString    Type = 0x0800
	typeNullable  Type = 0x1000
	typeKey       Type = 0x2000

	Short Type = 2 | typeValid | typeShort // um número de 2 bytes
	Long  Type = 4 | typeValid             // um número de 4 bytes
)

// Text é um texto de até size caracteres; 0 é sem limite.
func Text(size uint8) Type { return typeValid | typeShort | typeString | Type(size) }

// Shown é um texto que a pessoa lê.
func Shown(size uint8) Type { return Text(size) | typeLocalized }

// Key marca a chave da tabela.
func (t Type) Key() Type { return t | typeKey }

// Null deixa a coluna vazia.
func (t Type) Null() Type { return t | typeNullable }

func (t Type) isText() bool { return t&typeString != 0 }

func (t Type) isLong() bool { return !t.isText() && t&0xFF == 4 }

// Column é uma coluna. As chaves vêm primeiro.
type Column struct {
	Name string
	Type Type
}

// Table é uma tabela. O valor de uma linha é um texto, um número ou nil.
type Table struct {
	Name    string
	Columns []Column
	Rows    [][]any
}

// Summary é o resumo do pacote, que o Windows lê antes de abrir o banco.
type Summary struct {
	Title, Subject, Author, Comments string
	Template                         string // "x64;1046": o processador e o idioma
	Package                          string // o GUID deste arquivo: um por arquivo
	Schema                           int    // a versão do Windows Installer que ele pede: 200, ou 500 para o ARM64
	At                               time.Time
}

// Package é o pacote.
type Package struct {
	Summary  Summary
	Tables   []Table
	Cabinets map[string][]byte // o nome é o da tabela Media, sem o #
}

// Write escreve o pacote.
func (p Package) Write(w io.Writer) error {
	var pool texts
	var streams []*stream
	add := func(name []uint16, data []byte) { streams = append(streams, &stream{units: name, data: data}) }

	// As tabelas das tabelas e das colunas são tabelas como as outras.
	names := Table{Name: "_Tables", Columns: []Column{{"Name", Text(64).Key()}}}
	columns := Table{Name: "_Columns", Columns: []Column{{"Table", Text(64).Key()}, {"Number", Short.Key()}, {"Name", Text(64)}, {"Type", Short}}}
	for _, t := range p.Tables {
		names.Rows = append(names.Rows, []any{t.Name})
		for i, c := range t.Columns {
			columns.Rows = append(columns.Rows, []any{t.Name, i + 1, c.Name, int(int16(c.Type))}) // #nosec G115 -- os 16 bits do tipo, como estão
		}
	}
	for _, t := range append(slices.Clone(p.Tables), names, columns) {
		b, err := t.encode(&pool)
		if err != nil {
			return fmt.Errorf("tabela %s: %w", t.Name, err)
		}
		if len(b) > 0 {
			add(streamName(t.Name, true), b)
		}
	}
	index, text := pool.encode()
	add(streamName("_StringPool", true), index)
	add(streamName("_StringData", true), text)
	for _, name := range slices.Sorted(maps.Keys(p.Cabinets)) {
		add(streamName(name, false), p.Cabinets[name])
	}
	sum, err := p.Summary.encode()
	if err != nil {
		return err
	}
	add(utf16.Encode([]rune("\x05SummaryInformation")), sum)
	return writeCompound(w, streams)
}

// texts guarda os textos uma vez só: nas tabelas vai o número de cada um. O 0 é o vazio.
type texts struct {
	ids  map[string]int
	list [][]byte
	refs []int
}

const maxStrings = 0xFFFF // com mais, os números passam a 3 bytes

func (s *texts) id(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	if n, ok := s.ids[v]; ok {
		s.refs[n-1]++
		return n, nil
	}
	b, err := ansi(v)
	if err != nil {
		return 0, err
	}
	if len(b) > 0xFFFF || len(s.list) == maxStrings {
		return 0, errors.New("texto grande demais, ou textos demais")
	}
	if s.ids == nil {
		s.ids = map[string]int{}
	}
	s.list, s.refs = append(s.list, b), append(s.refs, 1)
	s.ids[v] = len(s.list)
	return len(s.list), nil
}

func (s *texts) encode() (index, text []byte) {
	index = binary.LittleEndian.AppendUint32(nil, Codepage)
	for i, b := range s.list {
		index = binary.LittleEndian.AppendUint16(index, uint16(len(b)))                 // #nosec G115 -- conferido em id
		index = binary.LittleEndian.AppendUint16(index, uint16(min(s.refs[i], 0x7FFF))) // #nosec G115 -- idem
		text = append(text, b...)
	}
	return index, text
}

// ansi: o texto na página de códigos do pacote. As letras do português são as mesmas do Latin-1.
func ansi(v string) ([]byte, error) {
	var b []byte
	for _, r := range v {
		if r == 0 || r >= 0x80 && r < 0xA0 || r > 0xFF {
			return nil, fmt.Errorf("caractere que o pacote não guarda: %q em %q", r, v)
		}
		b = append(b, byte(r)) // #nosec G115 -- até 0xFF, conferido acima
	}
	return b, nil
}

// encode escreve as linhas, uma coluna depois da outra, na ordem das chaves.
func (t Table) encode(pool *texts) ([]byte, error) {
	keys := 0
	for keys < len(t.Columns) && t.Columns[keys].Type&typeKey != 0 {
		keys++
	}
	if keys == 0 {
		return nil, errors.New("sem chave")
	}
	rows := make([][]uint32, 0, len(t.Rows))
	for _, r := range t.Rows {
		if len(r) != len(t.Columns) {
			return nil, fmt.Errorf("a linha %v tem %d valores, e a tabela, %d colunas", r, len(r), len(t.Columns))
		}
		row := make([]uint32, len(r))
		for i, v := range r {
			n, err := t.Columns[i].Type.value(v, pool)
			if err != nil {
				return nil, fmt.Errorf("a coluna %s da linha %v: %w", t.Columns[i].Name, r, err)
			}
			row[i] = n
		}
		rows = append(rows, row)
	}
	byKey := func(a, b []uint32) int { return slices.Compare(a[:keys], b[:keys]) }
	slices.SortFunc(rows, byKey)
	for i := 1; i < len(rows); i++ {
		if byKey(rows[i-1], rows[i]) == 0 {
			return nil, errors.New("duas linhas com a mesma chave")
		}
	}
	var out []byte
	for i, c := range t.Columns {
		for _, r := range rows {
			if c.Type.isLong() {
				out = binary.LittleEndian.AppendUint32(out, r[i])
			} else {
				out = binary.LittleEndian.AppendUint16(out, uint16(r[i])) // #nosec G115 -- conferido em value
			}
		}
	}
	return out, nil
}

// value: como o valor fica guardado. O número vai deslocado, para o 0 querer dizer vazio.
func (t Type) value(v any, pool *texts) (uint32, error) {
	empty := v == nil || v == ""
	if empty {
		if t&typeNullable == 0 {
			return 0, errors.New("não pode ser vazia")
		}
		return 0, nil
	}
	switch v := v.(type) {
	case string:
		if !t.isText() {
			return 0, errors.New("é um número")
		}
		if size := int(t & 0xFF); size > 0 && len([]rune(v)) > size {
			return 0, fmt.Errorf("passa de %d caracteres", size)
		}
		n, err := pool.id(v)
		return uint32(n), err // #nosec G115 -- até maxStrings
	case int:
		switch {
		case t.isText():
			return 0, errors.New("é um texto")
		case t.isLong() && v > -1<<31 && v < 1<<31:
			return uint32(v) ^ 0x80000000, nil // #nosec G115 -- os 32 bits
		case !t.isLong() && v > -1<<15 && v < 1<<15:
			return uint32(uint16(v) ^ 0x8000), nil // #nosec G115 -- os 16 bits
		}
		return 0, errors.New("não cabe na coluna")
	}
	return 0, fmt.Errorf("tipo %T", v)
}

const nameAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._"

// streamName: o nome do fluxo como o Windows Installer o guarda. No arquivo composto cabem 31 letras; ele junta de duas em duas.
func streamName(name string, table bool) []uint16 {
	var out []uint16
	if table {
		out = append(out, 0x4840)
	}
	at := func(i int) int {
		if i >= len(name) {
			return -1
		}
		return strings.IndexByte(nameAlphabet, name[i])
	}
	for i := 0; i < len(name); i++ {
		one, two := at(i), at(i+1)
		switch {
		case one < 0:
			out = append(out, uint16(name[i]))
		case two < 0:
			out = append(out, uint16(0x4800+one)) // #nosec G115 -- one e two: 0 a 63
		default:
			out = append(out, uint16(0x3800+one+two<<6)) // #nosec G115 -- idem
			i++
		}
	}
	return out
}

// encode escreve o resumo ([MS-OLEPS]).
func (s Summary) encode() ([]byte, error) {
	type property struct {
		id    uint32
		value []byte
	}
	var list []property
	number := func(id, kind uint32, v int) {
		b := binary.LittleEndian.AppendUint32(nil, kind)
		list = append(list, property{id, binary.LittleEndian.AppendUint32(b, uint32(v))}) // #nosec G115 -- números pequenos
	}
	var bad error
	text := func(id uint32, v string) {
		if v == "" {
			return
		}
		b, err := ansi(v)
		bad = cmp.Or(bad, err)
		b = append(b, 0)
		out := binary.LittleEndian.AppendUint32(nil, 30)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(b))) // #nosec G115 -- textos curtos
		list = append(list, property{id, pad(append(out, b...), 4, 0)})
	}
	moment := func(id uint32) {
		const since1601 = 116444736000000000 // de 1601 a 1970, em centenas de nanossegundos
		b := binary.LittleEndian.AppendUint32(nil, 64)
		list = append(list, property{id, binary.LittleEndian.AppendUint64(b, uint64(s.At.UnixNano()/100+since1601))}) // #nosec G115 -- a data de hoje
	}
	number(1, 2, Codepage)
	text(2, s.Title)
	text(3, s.Subject)
	text(4, s.Author)
	text(5, "Installer")
	text(6, s.Comments)
	text(7, s.Template)
	text(9, s.Package)
	moment(12)
	moment(13)
	number(14, 3, s.Schema)
	number(15, 3, 2) // os arquivos vêm comprimidos, dentro do pacote
	text(18, "patchd")
	number(19, 3, 2) // aberto por outro programa, só para leitura
	if bad != nil {
		return nil, bad
	}

	var index, values []byte
	first := 8 + 8*len(list)
	for _, p := range list {
		index = binary.LittleEndian.AppendUint32(index, p.id)
		index = append(index, le32(first+len(values))...)
		values = append(values, p.value...)
	}
	out := []byte{0xFE, 0xFF, 0, 0, 0x0A, 0, 2, 0} // a ordem dos bytes, a versão do formato e a do sistema
	out = append(out, make([]byte, 16)...)
	out = append(out, 1, 0, 0, 0)
	out = append(out, 0xE0, 0x85, 0x9F, 0xF2, 0xF9, 0x4F, 0x68, 0x10, 0xAB, 0x91, 0x08, 0x00, 0x2B, 0x27, 0xB3, 0xD9)
	out = append(out, le32(48)...)
	out = append(out, le32(first+len(values))...)
	out = append(out, le32(len(list))...)
	return append(append(out, index...), values...), nil
}
