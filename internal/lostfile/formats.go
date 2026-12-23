package lostfile

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"net/url"
	"strings"
	"time"
	"unicode/utf16"
)

// Os formatos que os sistemas usam. Tudo vem de arquivos da pasta da pessoa, que qualquer programa pode ter escrito:
// o que não faz sentido é ignorado.

// link é o que um atalho (.lnk) aponta.
type link struct {
	Target string // C:\pasta\arquivo.docx ou \\servidor\pasta\arquivo.docx
	Remote bool   // na rede
	Dir    bool
}

// parseLink lê o destino de um atalho do Windows ([MS-SHLLINK]): o bloco LinkInfo, que tem o caminho inteiro.
func parseLink(b []byte) (l link, ok bool) {
	const header = 0x4c
	if len(b) < header || binary.LittleEndian.Uint32(b) != header || !bytes.Equal(b[4:20], []byte{0x01, 0x14, 0x02, 0, 0, 0, 0, 0, 0xc0, 0, 0, 0, 0, 0, 0, 0x46}) {
		return l, false
	}
	flags := binary.LittleEndian.Uint32(b[0x14:])
	l.Dir = binary.LittleEndian.Uint32(b[0x18:])&0x10 != 0
	at := header
	if flags&1 != 0 { // a lista de itens do Explorador vem antes
		if len(b) < at+2 {
			return l, false
		}
		at += 2 + int(binary.LittleEndian.Uint16(b[at:]))
	}
	if flags&2 == 0 || len(b) < at+0x1c {
		return l, false
	}
	info := b[at:]
	size := binary.LittleEndian.Uint32(info)
	if size < 0x1c || uint64(size) > uint64(len(info)) {
		return l, false
	}
	info = info[:size]
	u32 := func(off int) int {
		if off+4 > len(info) {
			return 0
		}
		return int(binary.LittleEndian.Uint32(info[off:]))
	}
	wide := u32(4) >= 0x24 // há também os caminhos em Unicode
	text := func(ansi, uni int) string {
		if wide {
			if s := wideAt(info, u32(uni)); s != "" {
				return s
			}
		}
		return ansiAt(info, u32(ansi))
	}
	suffix := text(0x18, 0x20)
	switch kind := u32(8); {
	case kind&1 != 0: // disco deste computador
		l.Target = text(0x10, 0x1c)
		l.Remote = u32(u32(0x0c)+4) == 4 // DRIVE_REMOTE
	case kind&2 != 0: // rede
		net := u32(0x14)
		if net <= 0 || net+0x14 > len(info) {
			return l, false
		}
		name := ansiAt(info, net+u32(net+8))
		if u32(net+8) > 0x14 && u32(net) >= 0x18 {
			if s := wideAt(info, net+u32(net+0x14)); s != "" {
				name = s
			}
		}
		if name == "" {
			return l, false
		}
		l.Target, l.Remote = name+`\`, true
	}
	l.Target += suffix
	return l, len(l.Target) > 3 && !strings.ContainsAny(l.Target, "\x00\n\r\"")
}

// ansiAt lê um texto terminado em zero na página de código do Windows em português (1252).
func ansiAt(b []byte, off int) string {
	if off <= 0 || off >= len(b) {
		return ""
	}
	s, _, ok := bytes.Cut(b[off:], []byte{0})
	if !ok {
		return ""
	}
	r := make([]rune, 0, len(s))
	for _, c := range s {
		if c >= 0x80 && c < 0xa0 {
			r = append(r, []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")[c-0x80])
			continue
		}
		r = append(r, rune(c))
	}
	return string(r)
}

func wideAt(b []byte, off int) string {
	if off <= 0 || off+2 > len(b) {
		return ""
	}
	return wide(b[off:])
}

// wide lê um texto em UTF-16 até o zero.
func wide(b []byte) string {
	u := make([]uint16, 0, min(len(b)/2, 300))
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// parseRecycled lê o $I da Lixeira: de onde o arquivo saiu e quando.
func parseRecycled(b []byte) (path string, at time.Time, ok bool) {
	if len(b) < 28 {
		return "", at, false
	}
	switch binary.LittleEndian.Uint64(b) {
	case 1: // até o Windows 8.1: o caminho em 260 letras
		path = wide(b[24:])
	case 2:
		n := binary.LittleEndian.Uint32(b[24:])
		if n > 40_000 || len(b) < 28+2*int(n) {
			return "", at, false
		}
		path = wide(b[28 : 28+2*int(n)])
	default:
		return "", at, false
	}
	return path, filetime(binary.LittleEndian.Uint64(b[16:])), len(path) > 3
}

// filetime: as centenas de nanossegundos desde 1601.
func filetime(v uint64) time.Time {
	const epoch = 116444736000000000
	if v < epoch || v > 1<<62 {
		return time.Time{}
	}
	v -= epoch
	return time.Unix(int64(v/1e7), int64(v%1e7)*100).UTC() // #nosec G115 -- conferido acima
}

// parseRecent lê o recently-used.xbel do Linux: os arquivos abertos pelos programas GTK, pelo LibreOffice e outros.
func parseRecent(b []byte) (out []File) {
	var x struct {
		Marks []struct {
			Href     string    `xml:"href,attr"`
			Modified time.Time `xml:"modified,attr"`
			Visited  time.Time `xml:"visited,attr"`
		} `xml:"bookmark"`
	}
	if xml.Unmarshal(b, &x) != nil {
		return nil
	}
	for _, m := range x.Marks {
		u, err := url.Parse(m.Href)
		if err != nil || u.Scheme != "file" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.ContainsAny(u.Path, "\x00\n\r") {
			continue
		}
		at := m.Modified
		if m.Visited.After(at) {
			at = m.Visited
		}
		dir, name := split(u.Path)
		if name != "" {
			out = append(out, File{Kind: Opened, Name: name, Folder: dir, Path: u.Path, At: at.UTC()})
		}
	}
	return out
}

// parseTrashInfo lê o .trashinfo da Lixeira do Linux.
func parseTrashInfo(b []byte, loc *time.Location) (path string, at time.Time, ok bool) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		switch k, v, _ := strings.Cut(sc.Text(), "="); k {
		case "Path":
			p, err := url.PathUnescape(v)
			if err != nil || strings.ContainsAny(p, "\x00\n\r") {
				return "", at, false
			}
			path = p
		case "DeletionDate":
			at, _ = time.ParseInLocation("2006-01-02T15:04:05", v, loc)
		}
	}
	return path, at.UTC(), path != ""
}
