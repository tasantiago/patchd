package msi

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"unicode"
	"unicode/utf16"
)

// O arquivo composto ([MS-CFB], versão 3): um disco pequeno dentro de um arquivo. Setores de 512 bytes, uma tabela (a FAT) que diz qual setor
// vem depois de qual, e uma pasta com os nomes. O que tem menos de 4096 bytes mora em setores de 64, dentro de outro fluxo.
//
// A ordem aqui: o cabeçalho, os fluxos grandes, o dos pequenos, a tabela dos pequenos, a pasta, a DIFAT e a FAT.

const (
	sectorSize = 512
	miniSize   = 64
	miniCutoff = 4096
	entrySize  = 128 // uma linha da pasta
	perSector  = sectorSize / 4
	inHeader   = 109 // quantos setores da FAT cabem no cabeçalho; os outros vão na DIFAT

	freeSector = 0xFFFFFFFF
	endOfChain = 0xFFFFFFFE
	fatSector  = 0xFFFFFFFD
	difSector  = 0xFFFFFFFC
	noEntry    = 0xFFFFFFFF

	typeStream, typeRoot = 2, 5
	red, black           = 0, 1
)

// stream é um arquivo de dentro do arquivo.
type stream struct {
	units []uint16
	data  []byte

	start       uint32
	left, right uint32
	color       byte
}

// installerCLSID: a marca de um pacote do Windows Installer, {000C1084-0000-0000-C000-000000000046}.
var installerCLSID = [16]byte{0x84, 0x10, 0x0C, 0, 0, 0, 0, 0, 0xC0, 0, 0, 0, 0, 0, 0, 0x46}

var errTooBig = errors.New("o pacote passa de 1 GB")

func sectors(size, of int) int { return (size + of - 1) / of }

// writeCompound escreve os fluxos num arquivo composto.
func writeCompound(w io.Writer, streams []*stream) error {
	total := 0
	for _, s := range streams {
		if len(s.units) == 0 || len(s.units) > 31 {
			return errors.New("nome de fluxo vazio ou grande demais")
		}
		total += len(s.data)
	}
	if total > 1<<30 {
		return errTooBig
	}
	// A pasta é uma árvore, na ordem do formato: o tamanho do nome, depois as letras em maiúsculas.
	slices.SortFunc(streams, func(a, b *stream) int {
		return cmp.Or(cmp.Compare(len(a.units), len(b.units)), slices.CompareFunc(a.units, b.units, func(x, y uint16) int { return cmp.Compare(upper(x), upper(y)) }))
	})
	child := balance(streams, 0, len(streams), 0, depth(len(streams)))

	var fat, miniFAT []uint32
	chain := func(table *[]uint32, n int) uint32 { // reserva n setores seguidos
		if n == 0 {
			return endOfChain
		}
		first := len(*table)
		for i := 1; i < n; i++ {
			*table = append(*table, uint32(first+i)) // #nosec G115 -- até 1 GB de dados: poucos milhões de setores
		}
		*table = append(*table, endOfChain)
		return uint32(first) // #nosec G115 -- idem
	}
	var big []*stream
	var mini []byte
	for _, s := range streams {
		if len(s.data) >= miniCutoff {
			s.start = chain(&fat, sectors(len(s.data), sectorSize))
			big = append(big, s)
			continue
		}
		s.start = chain(&miniFAT, sectors(len(s.data), miniSize))
		mini = pad(append(mini, s.data...), miniSize, 0)
	}
	miniStart := chain(&fat, sectors(len(mini), sectorSize))
	miniTable := table(miniFAT)
	miniFATStart := chain(&fat, len(miniTable)/sectorSize)

	dir := entry(utf16.Encode([]rune("Root Entry")), typeRoot, black, noEntry, noEntry, child, installerCLSID, miniStart, len(mini))
	for _, s := range streams {
		dir = append(dir, entry(s.units, typeStream, s.color, s.left, s.right, noEntry, [16]byte{}, s.start, len(s.data))...)
	}
	for len(dir)%sectorSize != 0 {
		dir = append(dir, entry(nil, 0, 0, noEntry, noEntry, noEntry, [16]byte{}, 0, 0)...)
	}
	dirStart := chain(&fat, len(dir)/sectorSize)

	// A FAT também conta os setores dela e os da DIFAT.
	fats, difs := 0, 0
	for {
		f := sectors(len(fat)+fats+difs, perSector)
		d := sectors(max(0, f-inHeader), perSector-1)
		if f == fats && d == difs {
			break
		}
		fats, difs = f, d
	}
	firstDIF, firstFAT := len(fat), len(fat)+difs
	fat = append(append(fat, slices.Repeat([]uint32{difSector}, difs)...), slices.Repeat([]uint32{fatSector}, fats)...)

	where := make([]uint32, fats) // onde está cada setor da FAT
	for i := range where {
		where[i] = uint32(firstFAT + i) // #nosec G115 -- idem
	}
	var dif []byte
	for i := range difs {
		part := where[min(fats, inHeader+i*(perSector-1)):min(fats, inHeader+(i+1)*(perSector-1))]
		b := table(part)[:sectorSize-4]
		next := uint32(endOfChain)
		if i < difs-1 {
			next = uint32(firstDIF + i + 1) // #nosec G115 -- idem
		}
		dif = append(dif, binary.LittleEndian.AppendUint32(b, next)...)
	}
	difStart := uint32(endOfChain)
	if difs > 0 {
		difStart = uint32(firstDIF) // #nosec G115 -- idem
	}

	var h bytes.Buffer
	h.Write([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
	h.Write(make([]byte, 16))
	for _, v := range []uint16{0x3E, 3, 0xFFFE, 9, 6, 0, 0, 0} { // a versão, a ordem dos bytes e os tamanhos dos setores, em potências de 2
		_ = binary.Write(&h, binary.LittleEndian, v)
	}
	for _, v := range []uint32{0, uint32(fats), dirStart, 0, miniCutoff, miniFATStart, uint32(len(miniTable) / sectorSize), difStart, uint32(difs)} { // #nosec G115 -- idem
		_ = binary.Write(&h, binary.LittleEndian, v)
	}
	head := h.Bytes()
	for i := range inHeader {
		v := uint32(freeSector)
		if i < fats {
			v = where[i]
		}
		head = binary.LittleEndian.AppendUint32(head, v)
	}

	parts := [][]byte{head}
	for _, s := range big {
		parts = append(parts, s.data, make([]byte, sectors(len(s.data), sectorSize)*sectorSize-len(s.data)))
	}
	parts = append(parts, pad(mini, sectorSize, 0), miniTable, dir, dif, table(fat))
	for _, p := range parts {
		if _, err := w.Write(p); err != nil {
			return err
		}
	}
	return nil
}

// table escreve uma tabela de setores, completada com "livre" até o fim do setor.
func table(t []uint32) []byte {
	b := make([]byte, 0, len(t)*4+sectorSize)
	for _, v := range t {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return pad(b, sectorSize, 0xFF)
}

func pad(b []byte, to int, with byte) []byte {
	for len(b)%to != 0 {
		b = append(b, with)
	}
	return b
}

func upper(c uint16) rune { return unicode.ToUpper(rune(c)) }

// depth: quantos andares cheios tem a árvore de n nós.
func depth(n int) int {
	d := 0
	for n > 0 {
		n, d = (n-1)/2, d+1
	}
	return d
}

// balance monta a árvore dos nomes, que é rubro-negra: todos os andares cheios são pretos, e o último, quando sobra lugar nele, é vermelho.
// Devolve o número do nó de cima; o da raiz da pasta é 0, e os fluxos começam em 1.
func balance(l []*stream, from, to, level, full int) uint32 {
	if from == to {
		return noEntry
	}
	mid := (from + to) / 2
	s := l[mid]
	s.color = black
	if level == full {
		s.color = red
	}
	s.left, s.right = balance(l, from, mid, level+1, full), balance(l, mid+1, to, level+1, full)
	return uint32(mid + 1) // #nosec G115 -- poucas dezenas de fluxos
}

func entry(units []uint16, kind, color byte, left, right, child uint32, class [16]byte, start uint32, size int) []byte {
	b := make([]byte, 0, entrySize)
	for _, c := range units {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	b = append(b, make([]byte, 64-len(b))...)
	n := 0
	if len(units) > 0 {
		n = 2*len(units) + 2
	}
	b = binary.LittleEndian.AppendUint16(b, uint16(n)) // #nosec G115 -- até 64
	b = append(b, kind, color)
	for _, v := range []uint32{left, right, child} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	b = append(b, class[:]...)
	b = append(b, make([]byte, 4+8+8)...) // sem as datas: o Windows não as usa num pacote
	b = binary.LittleEndian.AppendUint32(b, start)
	return binary.LittleEndian.AppendUint64(b, uint64(size)) // #nosec G115 -- até 1 GB
}
