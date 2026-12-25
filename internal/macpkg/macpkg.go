// Package macpkg monta um instalador do macOS (.pkg) sem precisar de um Mac: um pacote só com scripts, como o "pkgbuild
// --nopayload" da Apple faria, dentro de um arquivo de distribuição (o do "productbuild"). É como o servidor entrega o agente aos
// Macs sem o Apple Business (docs/macos.md). O pacote não é assinado: assinar exigiria uma conta de desenvolvedor na Apple.
//
// Um .pkg é um arquivo xar: um índice em XML, comprimido, e os arquivos em seguida. Os scripts vão num cpio comprimido.
package macpkg

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/sha1" // #nosec G505 -- o formato da Apple; só detecta arquivo corrompido, não protege contra ninguém
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// File vai junto do script, na mesma pasta.
type File struct {
	Name string
	Exec bool // roda; os outros, só o root lê
	Size int64
	Data io.Reader
}

// Package é o instalador.
type Package struct {
	ID      string // "com.exemplo.agente"
	Version string // "1.2.3"
	Title   string // o nome na janela do Instalador
	Welcome string // o texto da primeira tela
	Done    string // o da última, quando deu certo; vazio: o do Instalador
	Script  string // roda como root, na pasta dos arquivos, depois de a pessoa autorizar
	Files   []File
	At      time.Time
}

const (
	minOS     = "13.0" // o mínimo do agente (o do Go que o compila)
	component = "instalador.pkg"
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9-]+)+$`)
	versionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}$`)
	namePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// Write escreve o .pkg.
func (p Package) Write(w io.Writer) error {
	switch {
	case !idPattern.MatchString(p.ID):
		return fmt.Errorf("identificador %q inválido", p.ID)
	case !versionPattern.MatchString(p.Version):
		return fmt.Errorf("versão %q inválida", p.Version)
	case !strings.HasPrefix(p.Script, "#!"):
		return errors.New("o script não diz com o que roda")
	}
	scripts, err := p.scripts()
	if err != nil {
		return err
	}
	texts := []node{{name: "inicio.txt", data: []byte(p.Welcome)}}
	if p.Done != "" {
		texts = append(texts, node{name: "fim.txt", data: []byte(p.Done)})
	}
	return writeXar(w, p.At, []node{
		{name: "Distribution", data: []byte(p.distribution())},
		{name: "Resources", kids: texts},
		{name: component, kids: []node{{name: "PackageInfo", data: []byte(p.info())}, {name: "Scripts", data: scripts}}},
	})
}

// info: o que o Instalador lê do pacote.
func (p Package) info() string {
	return `<?xml version="1.0" encoding="utf-8"?>
<pkg-info overwrite-permissions="true" relocatable="false" identifier="` + p.ID + `" postinstall-action="none" version="` + p.Version + `" format-version="2" auth="root">
    <payload numberOfFiles="0" installKBytes="0"/>
    <scripts>
        <postinstall file="./postinstall"/>
    </scripts>
</pkg-info>
`
}

// distribution: as telas. Sem dizer os processadores, um Mac com Apple Silicon pediria o Rosetta.
func (p Package) distribution() string {
	done := ""
	if p.Done != "" {
		done = `
    <conclusion file="fim.txt" mime-type="text/plain"/>`
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
    <title>` + escape(p.Title) + `</title>
    <welcome file="inicio.txt" mime-type="text/plain"/>` + done + `
    <options customize="never" require-scripts="false" rootVolumeOnly="true" hostArchitectures="arm64,x86_64"/>
    <domains enable_anywhere="false" enable_currentUserHome="false" enable_localSystem="true"/>
    <volume-check>
        <allowed-os-versions>
            <os-version min="` + minOS + `"/>
        </allowed-os-versions>
    </volume-check>
    <choices-outline>
        <line choice="default">
            <line choice="` + p.ID + `"/>
        </line>
    </choices-outline>
    <choice id="default"/>
    <choice id="` + p.ID + `" visible="false">
        <pkg-ref id="` + p.ID + `"/>
    </choice>
    <pkg-ref id="` + p.ID + `" version="` + p.Version + `" onConclusion="none" installKBytes="0">#` + component + `</pkg-ref>
</installer-gui-script>
`
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // o Builder não falha
	return b.String()
}

// scripts: o postinstall e os arquivos, num cpio (o formato "odc", todo em texto) comprimido.
func (p Package) scripts() ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	c := cpio{w: z, at: p.At}
	c.add(".", 0o040755, 0, nil)
	c.add("./postinstall", 0o100755, int64(len(p.Script)), strings.NewReader(p.Script))
	seen := map[string]bool{"postinstall": true}
	for _, f := range p.Files {
		if !namePattern.MatchString(f.Name) || seen[f.Name] {
			return nil, fmt.Errorf("arquivo %q com nome inválido ou repetido", f.Name)
		}
		seen[f.Name] = true
		mode := 0o100600
		if f.Exec {
			mode = 0o100755
		}
		c.add("./"+f.Name, mode, f.Size, f.Data)
	}
	c.add("TRAILER!!!", 0, 0, nil)
	err := errors.Join(c.err, z.Close())
	return b.Bytes(), err
}

type cpio struct {
	w   io.Writer
	at  time.Time
	n   int
	err error
}

// maxCpioFile: o que cabe nos 11 algarismos em octal do formato.
const maxCpioFile = 1<<33 - 1

func (c *cpio) add(name string, mode int, size int64, data io.Reader) {
	if c.err != nil {
		return
	}
	if size < 0 || size > maxCpioFile {
		c.err = fmt.Errorf("%s: tamanho %d fora do formato", name, size)
		return
	}
	c.n++
	// dispositivo, inode, modo, dono, grupo, ligações, dispositivo especial, data, tamanho do nome, tamanho do arquivo
	if _, c.err = fmt.Fprintf(c.w, "070707%06o%06o%06o%06o%06o%06o%06o%011o%06o%011o%s\x00", 0, c.n, mode, 0, 0, 1, 0, max(c.at.Unix(), 0), len(name)+1, size, name); c.err != nil || size == 0 {
		return
	}
	n, err := io.Copy(c.w, io.LimitReader(data, size+1))
	if err == nil && n != size {
		err = fmt.Errorf("tem %d bytes, e o combinado eram %d", n, size)
	}
	if err != nil {
		c.err = fmt.Errorf("%s: %w", name, err)
	}
}

// node é um arquivo do xar, ou uma pasta (kids).
type node struct {
	name string
	data []byte
	kids []node
}

const (
	xarMagic  = 0x78617221 // "xar!"
	xarHeader = 28
	xarSHA1   = 1
)

func writeXar(w io.Writer, at time.Time, nodes []node) error {
	var toc strings.Builder
	var heap [][]byte
	id, offset := 0, sha1.Size // a conferência do índice vem primeiro
	fmt.Fprintf(&toc, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<xar>\n<toc>\n<creation-time>%s</creation-time>\n<checksum style=\"sha1\"><offset>0</offset><size>%d</size></checksum>\n", at.UTC().Format("2006-01-02T15:04:05"), sha1.Size)
	var walk func([]node)
	walk = func(list []node) {
		for _, n := range list {
			id++
			fmt.Fprintf(&toc, "<file id=\"%d\"><name>%s</name>", id, escape(n.name))
			if n.kids != nil {
				toc.WriteString("<type>directory</type><mode>0755</mode><uid>0</uid><gid>0</gid>\n")
				walk(n.kids)
			} else {
				sum := sha1.Sum(n.data) // #nosec G401 -- idem
				h := hex.EncodeToString(sum[:])
				fmt.Fprintf(&toc, "<type>file</type><mode>0644</mode><uid>0</uid><gid>0</gid><data><length>%d</length><offset>%d</offset><size>%d</size><encoding style=\"application/octet-stream\"/><extracted-checksum style=\"sha1\">%s</extracted-checksum><archived-checksum style=\"sha1\">%s</archived-checksum></data>", len(n.data), offset, len(n.data), h, h)
				heap = append(heap, n.data)
				offset += len(n.data)
			}
			toc.WriteString("</file>\n")
		}
	}
	walk(nodes)
	toc.WriteString("</toc>\n</xar>\n")

	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	_, err := io.WriteString(z, toc.String())
	if err := errors.Join(err, z.Close()); err != nil {
		return err
	}
	sum := sha1.Sum(packed.Bytes()) // #nosec G401 -- idem
	head := binary.BigEndian.AppendUint32(nil, xarMagic)
	head = binary.BigEndian.AppendUint16(head, xarHeader)
	head = binary.BigEndian.AppendUint16(head, 1)
	head = binary.BigEndian.AppendUint64(head, uint64(packed.Len())) // #nosec G115 -- um tamanho não é negativo
	head = binary.BigEndian.AppendUint64(head, uint64(toc.Len()))    // #nosec G115 -- idem
	head = binary.BigEndian.AppendUint32(head, xarSHA1)
	for _, b := range append([][]byte{head, packed.Bytes(), sum[:]}, heap...) {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return nil
}
