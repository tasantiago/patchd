package linuxpkg

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/md5"  // #nosec G501 -- o formato do RPM pede; quem confere o conteúdo é o SHA-256, ao lado
	"crypto/sha1" // #nosec G505 -- idem
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"slices"
)

// O .rpm: uma abertura de 96 bytes, um cabeçalho com as conferências, outro com os dados do pacote, e os arquivos num cpio comprimido. Os dois
// cabeçalhos têm a mesma forma: uma lista de números com o tipo e o lugar de cada valor, e os valores.
// https://rpm-software-management.github.io/rpm/manual/format_v4.html

// Os tipos dos valores.
const (
	rpmInt16   = 3
	rpmInt32   = 4
	rpmString  = 6
	rpmBinary  = 7
	rpmStrings = 8
	rpmText    = 9 // um texto por idioma
)

type rpmTag struct {
	number, kind, count int
	data                []byte
}

type rpmTags []rpmTag

func (t *rpmTags) text(number int, s string) {
	*t = append(*t, rpmTag{number, rpmString, 1, append([]byte(s), 0)})
}

func (t *rpmTags) texts(number, kind int, l ...string) {
	var b []byte
	for _, s := range l {
		b = append(append(b, s...), 0)
	}
	*t = append(*t, rpmTag{number, kind, len(l), b})
}

func (t *rpmTags) numbers(number int, l ...uint32) {
	var b []byte
	for _, n := range l {
		b = binary.BigEndian.AppendUint32(b, n)
	}
	*t = append(*t, rpmTag{number, rpmInt32, len(l), b})
}

func (t *rpmTags) shorts(number int, l ...uint16) {
	var b []byte
	for _, n := range l {
		b = binary.BigEndian.AppendUint16(b, n)
	}
	*t = append(*t, rpmTag{number, rpmInt16, len(l), b})
}

// header escreve um cabeçalho. region é o número que abrange todos os outros: diz ao rpm que nada foi acrescentado depois.
func (t rpmTags) header(region int) []byte {
	slices.SortStableFunc(t, func(a, b rpmTag) int { return cmp.Compare(a.number, b.number) })
	entry := func(number, kind, offset, count int) []byte {
		var b []byte
		for _, n := range []int{number, kind, offset, count} {
			b = binary.BigEndian.AppendUint32(b, uint32(int32(n))) // #nosec G115 -- números do formato e tamanhos de um pacote montado aqui
		}
		return b
	}
	var index, store []byte
	for _, x := range t {
		align := map[int]int{rpmInt16: 2, rpmInt32: 4}[x.kind]
		for align > 0 && len(store)%align != 0 {
			store = append(store, 0)
		}
		index = append(index, entry(x.number, x.kind, len(store), x.count)...)
		store = append(store, x.data...)
	}
	index = append(entry(region, rpmBinary, len(store), 16), index...)
	store = append(store, entry(region, rpmBinary, -len(index), 16)...)
	out := []byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0}
	out = binary.BigEndian.AppendUint32(out, uint32(len(index)/16)) // #nosec G115 -- idem
	out = binary.BigEndian.AppendUint32(out, uint32(len(store)))    // #nosec G115 -- idem
	return append(append(out, index...), store...)
}

const (
	typeDir, typeFile = 0o040000, 0o100000
	missingOK         = 1 << 3 // o arquivo pode faltar, na conferência

	// O que a dependência quer dizer.
	senseEqual, senseUntil = 1 << 3, 1<<1 | 1<<3
	senseLib               = 1 << 24 // um recurso do próprio rpm
	senseInstall           = 1<<8 | 1<<10
	senseRemove            = 1<<8 | 1<<11
)

// WriteRPM escreve o .rpm.
func (p Package) WriteRPM(w io.Writer) error {
	if err := p.check(); err != nil {
		return err
	}
	payload, plain, err := p.cpio()
	if err != nil {
		return err
	}
	at := uint32(p.At.Unix()) // #nosec G115 -- a data de hoje
	files := append([]File{{Mode: typeDir | 0o755}}, p.Files...)
	n := len(files)
	names, sums, links, langs, roots := []string{path.Base(p.Dir)}, []string{""}, make([]string, n), make([]string, n), slices.Repeat([]string{"root"}, n)
	sizes, times, flags, inodes, dirs, verify := make([]uint32, n), slices.Repeat([]uint32{at}, n), make([]uint32, n), make([]uint32, n), make([]uint32, n), slices.Repeat([]uint32{0xffffffff}, n)
	modes, total := []uint16{typeDir | 0o755}, 0
	inodes[0] = 1
	for i, f := range p.Files {
		sum := sha256.Sum256(f.Data)
		names, sums, modes = append(names, f.Name), append(sums, hex.EncodeToString(sum[:])), append(modes, uint16(typeFile|f.Mode)) // #nosec G115 -- a permissão, em 9 bits
		sizes[i+1], inodes[i+1], dirs[i+1] = uint32(len(f.Data)), uint32(i+2), 1                                                     // #nosec G115 -- um arquivo de poucos megabytes
		if f.Goes {
			flags[i+1] = missingOK
		}
		total += len(f.Data)
	}
	whole := p.Version + "-" + p.Build
	var t rpmTags
	t.texts(100, rpmStrings, "C") // os idiomas dos textos
	t.text(1000, p.Name)
	t.text(1001, p.Version)
	t.text(1002, p.Build)
	t.texts(1004, rpmText, p.Title)
	t.texts(1005, rpmText, p.About)
	t.numbers(1006, at)
	t.text(1007, "localhost")
	t.numbers(1009, uint32(total)) // #nosec G115 -- idem
	t.text(1014, "Proprietary")
	t.texts(1016, rpmText, "System Environment/Daemons")
	t.text(1021, "linux")
	t.text(1022, rpmArch[p.Arch])
	t.text(1024, p.Install)
	t.text(1025, p.Remove)
	t.numbers(1028, sizes...)
	t.shorts(1030, modes...)
	t.shorts(1033, make([]uint16, n)...)
	t.numbers(1034, times...)
	t.texts(1035, rpmStrings, sums...)
	t.texts(1036, rpmStrings, links...)
	t.numbers(1037, flags...)
	t.texts(1039, rpmStrings, roots...)
	t.texts(1040, rpmStrings, roots...)
	t.text(1044, p.Name+"-"+whole+".src.rpm") // sem isto, o rpm o toma por um pacote de código-fonte
	t.numbers(1045, verify...)
	t.texts(1047, rpmStrings, p.Name)
	t.numbers(1048, senseInstall, senseRemove, senseLib|senseUntil, senseLib|senseUntil, senseLib|senseUntil, 0)
	t.texts(1049, rpmStrings, "/bin/sh", "/bin/sh", "rpmlib(CompressedFileNames)", "rpmlib(FileDigests)", "rpmlib(PayloadFilesHavePrefix)", "systemd")
	t.texts(1050, rpmStrings, "", "", "3.0.4-1", "4.6.0-1", "4.0-1", "")
	t.text(1064, "4.18.0")
	t.text(1086, "/bin/sh")
	t.text(1087, "/bin/sh")
	t.numbers(1095, slices.Repeat([]uint32{1}, n)...)
	t.numbers(1096, inodes...)
	t.texts(1097, rpmStrings, langs...)
	t.numbers(1112, senseEqual)
	t.texts(1113, rpmStrings, whole)
	t.numbers(1116, dirs...)
	t.texts(1117, rpmStrings, names...)
	t.texts(1118, rpmStrings, path.Dir(p.Dir)+"/", p.Dir+"/")
	t.text(1124, "cpio")
	t.text(1125, "gzip")
	t.text(1126, "9")
	t.numbers(5011, 8) // SHA-256
	t.text(5062, "utf-8")
	sum := sha256.Sum256(payload)
	t.texts(5092, rpmStrings, hex.EncodeToString(sum[:]))
	t.numbers(5093, 8)
	head := t.header(63)

	whole1, whole256 := sha1.Sum(head), sha256.Sum256(head) // #nosec G401 -- o formato pede
	both := md5.New()                                       // #nosec G401 -- idem
	both.Write(head)
	both.Write(payload)
	var s rpmTags
	s.text(269, hex.EncodeToString(whole1[:]))
	s.text(273, hex.EncodeToString(whole256[:]))
	s.numbers(1000, uint32(len(head)+len(payload))) // #nosec G115 -- idem
	s = append(s, rpmTag{1004, rpmBinary, 16, both.Sum(nil)})
	s.numbers(1007, uint32(plain)) // #nosec G115 -- idem
	sig := s.header(62)
	for len(sig)%8 != 0 {
		sig = append(sig, 0)
	}
	lead := append([]byte{0xed, 0xab, 0xee, 0xdb, 3, 0, 0, 0, 0, 1}, make([]byte, 86)...)
	copy(lead[10:75], p.Name+"-"+whole)
	lead[77], lead[79] = 1, 5 // Linux, e o cabeçalho das conferências em seguida
	for _, b := range [][]byte{lead, sig, head, payload} {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return nil
}

// cpio: a pasta e os arquivos, comprimidos. plain: o tamanho antes de comprimir.
func (p Package) cpio() (packed []byte, plain int, err error) {
	var b bytes.Buffer
	add := func(inode int, name string, mode int64, data []byte) {
		fmt.Fprintf(&b, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%s\x00", inode, mode, 0, 0, 1, p.At.Unix(), len(data), 0, 1, 0, 0, len(name)+1, 0, name)
		b.Write(make([]byte, (4-b.Len()%4)%4))
		b.Write(data)
		b.Write(make([]byte, (4-b.Len()%4)%4))
	}
	add(1, "."+p.Dir, typeDir|0o755, nil)
	for i, f := range p.Files {
		add(i+2, "."+p.Dir+"/"+f.Name, typeFile|f.Mode, f.Data)
	}
	add(0, "TRAILER!!!", 0, nil)
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(b.Bytes()); err != nil {
		return nil, 0, err
	}
	if err := z.Close(); err != nil {
		return nil, 0, err
	}
	return out.Bytes(), b.Len(), nil
}
