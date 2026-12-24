package linuxapps

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// O Ubuntu tira as traduções dos arquivos .desktop e as guarda nos pacotes de idioma, no formato do gettext: o "Document Viewer" do evince
// é, na tela de quem usa em português, o "Visualizador de documentos".

// localeDirs: onde ficam as traduções, na ordem em que o Ubuntu procura.
var localeDirs = []string{"/usr/share/locale-langpack", "/usr/share/locale"}

const maxCatalog = 16 << 20

var gettextDomain = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,99}$`)

// translate traduz um texto pelo catálogo do domínio, para o português; vazio: não há tradução.
func translate(domain, msg string) string {
	if msg == "" || !gettextDomain.MatchString(domain) {
		return ""
	}
	for _, lang := range []string{"pt_BR", "pt"} {
		for _, dir := range localeDirs {
			f, err := os.Open(filepath.Join(dir, lang, "LC_MESSAGES", domain+".mo"))
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, maxCatalog))
			_ = f.Close()
			if err != nil {
				continue
			}
			if s := lookupMO(data, msg); s != "" {
				return s
			}
		}
	}
	return ""
}

// lookupMO procura um texto num catálogo compilado (.mo): duas tabelas de tamanho e posição, a dos originais e a das traduções.
func lookupMO(data []byte, msg string) string {
	if len(data) < 28 {
		return ""
	}
	var order binary.ByteOrder = binary.LittleEndian
	if order.Uint32(data) != 0x950412de {
		order = binary.BigEndian
		if order.Uint32(data) != 0x950412de {
			return ""
		}
	}
	size := uint64(len(data))
	text := func(table uint32, i uint64) (string, bool) {
		at := uint64(table) + 8*i
		if at+8 > size {
			return "", false
		}
		n, pos := uint64(order.Uint32(data[at:])), uint64(order.Uint32(data[at+4:]))
		if pos+n > size {
			return "", false
		}
		return string(data[pos : pos+n]), true
	}
	count, originals, translations := order.Uint32(data[8:]), order.Uint32(data[12:]), order.Uint32(data[16:])
	for i := range uint64(count) {
		id, ok := text(originals, i)
		if !ok {
			return ""
		}
		if id == msg {
			s, _ := text(translations, i)
			return s
		}
	}
	return ""
}
