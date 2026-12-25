package msi

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

// O gabinete (.cab, [MS-CAB] e [MS-MCI]): os arquivos emendados um no outro, cortados em blocos de 32 KB, cada bloco comprimido por si.

// File é um arquivo do gabinete. Name é a chave dele na tabela File, e não o nome que fica no computador.
type File struct {
	Name string
	Data []byte
}

const (
	cabBlock   = 32 << 10
	cabMSZIP   = 1
	maxZipped  = cabBlock + 12 // o que o formato deixa um bloco comprimido ocupar
	cabArchive = 0x20
)

// Cabinet monta o gabinete.
func Cabinet(at time.Time, files ...File) ([]byte, error) {
	if len(files) == 0 || len(files) > math.MaxUint16 {
		return nil, errors.New("gabinete sem arquivos")
	}
	var all []byte
	var list bytes.Buffer
	at = at.UTC()
	date := uint16((at.Year()-1980)<<9 | int(at.Month())<<5 | at.Day()) // #nosec G115 -- a data do MS-DOS, em 16 bits
	clock := uint16(at.Hour()<<11 | at.Minute()<<5 | at.Second()/2)     // #nosec G115 -- idem
	for _, f := range files {
		if id := f.Name; id == "" || len(id) > 255 { // o gabinete conta bytes: é o nome da tabela File, sem acentos
			return nil, fmt.Errorf("nome ruim para o gabinete: %q", id)
		}
		if len(all)+len(f.Data) > 1<<30 {
			return nil, errTooBig
		}
		list.Write(le32(len(f.Data)))
		list.Write(le32(len(all)))
		for _, v := range []uint16{0, date, clock, cabArchive} {
			_ = binary.Write(&list, binary.LittleEndian, v)
		}
		list.WriteString(f.Name)
		list.WriteByte(0)
		all = append(all, f.Data...)
	}

	var data bytes.Buffer
	blocks := 0
	for part := all; len(part) > 0; blocks++ {
		n := min(len(part), cabBlock)
		z, err := zipBlock(part[:n])
		if err != nil {
			return nil, err
		}
		sizes := binary.LittleEndian.AppendUint16(nil, uint16(len(z))) // #nosec G115 -- até maxZipped
		sizes = binary.LittleEndian.AppendUint16(sizes, uint16(n))     // #nosec G115 -- até cabBlock
		_ = binary.Write(&data, binary.LittleEndian, checksum(sizes, checksum(z, 0)))
		data.Write(sizes)
		data.Write(z)
		part = part[n:]
	}

	const header, folder = 36, 8
	firstFile := header + folder
	firstData := firstFile + list.Len()
	var out bytes.Buffer
	out.WriteString("MSCF")
	for _, v := range []int{0, firstData + data.Len(), 0, firstFile, 0} {
		out.Write(le32(v))
	}
	for _, v := range []uint16{0x0103, 1, uint16(len(files)), 0, 0, 0} { // #nosec G115 -- conferido acima. A versão 1.3, uma pasta, os arquivos
		_ = binary.Write(&out, binary.LittleEndian, v)
	}
	out.Write(le32(firstData))
	_ = binary.Write(&out, binary.LittleEndian, []uint16{uint16(blocks), cabMSZIP}) // #nosec G115 -- 1 GB em blocos de 32 KB: até 32768
	out.Write(list.Bytes())
	out.Write(data.Bytes())
	return out.Bytes(), nil
}

// zipBlock comprime um bloco (MSZIP): as letras CK e um deflate inteiro. O que não diminui vai como está.
func zipBlock(b []byte) ([]byte, error) {
	out := bytes.NewBufferString("CK")
	z, err := flate.NewWriter(out, flate.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := z.Write(b); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	if out.Len() <= maxZipped && out.Len() < len(b) {
		return out.Bytes(), nil
	}
	n := uint16(len(b)) // #nosec G115 -- até cabBlock
	raw := append([]byte("CK"), 1, byte(n), byte(n>>8), byte(^n), byte(^n>>8))
	return append(raw, b...), nil
}

// checksum: a soma de conferência do formato, de 4 em 4 bytes; os que sobram entram de trás para a frente.
func checksum(b []byte, sum uint32) uint32 {
	for ; len(b) >= 4; b = b[4:] {
		sum ^= binary.LittleEndian.Uint32(b)
	}
	var last uint32
	for _, c := range b {
		last = last<<8 | uint32(c)
	}
	return sum ^ last
}

func le32(n int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(n)) } // #nosec G115 -- tamanhos de até 1 GB
