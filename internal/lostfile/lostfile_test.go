package lostfile

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

var agora = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func u16(s string) []byte {
	var b []byte
	for _, c := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

// atalho monta um .lnk como o Windows: a lista de itens (que não interessa) e o LinkInfo.
func atalho(atributos uint32, info []byte) []byte {
	b := make([]byte, 0x4c)
	binary.LittleEndian.PutUint32(b, 0x4c)
	copy(b[4:], []byte{0x01, 0x14, 0x02, 0, 0, 0, 0, 0, 0xc0, 0, 0, 0, 0, 0, 0, 0x46})
	binary.LittleEndian.PutUint32(b[0x14:], 1|2|0x80)
	binary.LittleEndian.PutUint32(b[0x18:], atributos)
	b = append(b, 6, 0, 4, 0, 'x', 'y', 0, 0)
	return append(append(b, info...), "resto"...)
}

func bloco(kind uint32, unicode bool, partes map[int][]byte) []byte {
	header := 0x1c
	if unicode {
		header = 0x24
	}
	b := make([]byte, header)
	binary.LittleEndian.PutUint32(b[4:], uint32(header))
	binary.LittleEndian.PutUint32(b[8:], kind)
	for _, off := range []int{0x0c, 0x10, 0x14, 0x18, 0x1c, 0x20} {
		if p, ok := partes[off]; ok {
			binary.LittleEndian.PutUint32(b[off:], uint32(len(b)))
			b = append(b, p...)
		}
	}
	binary.LittleEndian.PutUint32(b, uint32(len(b)))
	return b
}

func TestAtalhosDoWindows(t *testing.T) {
	volume := func(tipo uint32) []byte {
		b := binary.LittleEndian.AppendUint32(nil, 0x11)
		return append(binary.LittleEndian.AppendUint32(b, tipo), 0, 0, 0, 0, 0x10, 0, 0, 0, 0)
	}
	rede := func(nome string, uni string) []byte {
		h := 0x14
		if uni != "" {
			h = 0x1c
		}
		b := make([]byte, h)
		binary.LittleEndian.PutUint32(b[8:], uint32(h))
		b = append(append(b, nome...), 0)
		if uni != "" {
			binary.LittleEndian.PutUint32(b[0x14:], uint32(len(b)))
			b = append(b, u16(uni)...)
		}
		binary.LittleEndian.PutUint32(b, uint32(len(b)))
		return b
	}
	for _, c := range []struct {
		nome, quer string
		b          []byte
		rede, dir  bool
	}{
		{"local", `C:\Users\ana\Documents\Relatório.docx`, atalho(0x20, bloco(1, false, map[int][]byte{0x0c: volume(3), 0x10: append([]byte("C:\\Users\\ana\\Documents\\Relat\xf3rio.docx"), 0), 0x18: {0}})), false, false},
		{"em unicode", `C:\Dados\漢字.txt`, atalho(0x20, bloco(1, true, map[int][]byte{0x0c: volume(3), 0x10: []byte("C:\\Dados\\??.txt\x00"), 0x18: {0}, 0x1c: u16(`C:\Dados\漢字.txt`), 0x20: u16("")})), false, false},
		{"numa letra da rede", `P:\Setor\ata.pdf`, atalho(0x20, bloco(1, false, map[int][]byte{0x0c: volume(4), 0x10: []byte("P:\\Setor\\ata.pdf\x00"), 0x18: {0}})), true, false},
		{"no servidor", `\\servidor\setor\2026\ata.pdf`, atalho(0x20, bloco(2, false, map[int][]byte{0x14: rede(`\\servidor\setor`, ""), 0x18: []byte("2026\\ata.pdf\x00")})), true, false},
		{"no servidor, em unicode", `\\servidor\atas ação\x.pdf`, atalho(0x20, bloco(2, true, map[int][]byte{0x14: rede(`\\servidor\atas a??o`, `\\servidor\atas ação`), 0x18: []byte("x.pdf\x00"), 0x20: u16("x.pdf")})), true, false},
		{"pasta", `C:\Dados`, atalho(0x10, bloco(1, false, map[int][]byte{0x0c: volume(3), 0x10: []byte("C:\\Dados\x00"), 0x18: {0}})), false, true},
	} {
		if l, ok := parseLink(c.b); !ok || l.Target != c.quer || l.Remote != c.rede || l.Dir != c.dir {
			t.Errorf("%s: %+v %v", c.nome, l, ok)
		}
		for i := range c.b { // cortado em qualquer ponto, não quebra
			_, _ = parseLink(c.b[:i])
		}
	}
	for _, b := range [][]byte{nil, []byte("MZ"), bytes.Repeat([]byte{0xff}, 300), atalho(0, bloco(1, false, map[int][]byte{0x10: []byte("C:\\a\"b.exe\x00")}))} {
		if l, ok := parseLink(b); ok {
			t.Errorf("aceitou %+v", l)
		}
	}
}

func excluido(versao uint64, caminho string, quando time.Time) []byte {
	b := binary.LittleEndian.AppendUint64(nil, versao)
	b = binary.LittleEndian.AppendUint64(b, 1234)
	b = binary.LittleEndian.AppendUint64(b, uint64(quando.UnixNano()/100+116444736000000000))
	if versao == 1 {
		return append(append(b, u16(caminho)...), make([]byte, 100)...)
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(len([]rune(caminho))+1))
	return append(b, u16(caminho)...)
}

func TestLixeiras(t *testing.T) {
	for _, v := range []uint64{1, 2} {
		b := excluido(v, `C:\Users\ana\Desktop\Orçamento.xlsx`, agora)
		if p, at, ok := parseRecycled(b); !ok || p != `C:\Users\ana\Desktop\Orçamento.xlsx` || !at.Equal(agora) {
			t.Errorf("v%d: %q %v %v", v, p, at, ok)
		}
		for i := range b {
			_, _, _ = parseRecycled(b[:i])
		}
	}
	if _, _, ok := parseRecycled(excluido(9, `C:\x.txt`, agora)); ok {
		t.Error("versão desconhecida")
	}
	brasilia := time.FixedZone("", -3*3600)
	p, at, ok := parseTrashInfo([]byte("[Trash Info]\nPath=/home/ana/Documentos/Relat%C3%B3rio%20final.odt\nDeletionDate=2026-12-23T09:00:00\n"), brasilia)
	if !ok || p != "/home/ana/Documentos/Relatório final.odt" || !at.Equal(agora) {
		t.Errorf("%q %v %v", p, at, ok)
	}
	for _, ruim := range []string{"", "Path=%zz", "Path=a%00b", "DeletionDate=2026"} {
		if _, _, ok := parseTrashInfo([]byte(ruim), time.UTC); ok {
			t.Errorf("aceitou %q", ruim)
		}
	}
}

func TestAbertosNoLinux(t *testing.T) {
	x := `<?xml version="1.0" encoding="UTF-8"?><xbel version="1.0" xmlns:bookmark="http://www.freedesktop.org/standards/desktop-bookmarks">
<bookmark href="file:///home/ana/Documentos/Relat%C3%B3rio.odt" added="2026-12-20T10:00:00Z" modified="2026-12-22T10:00:00Z" visited="2026-12-23T12:00:00Z"><info/></bookmark>
<bookmark href="https://exemplo.org/a.pdf" modified="2026-12-22T10:00:00Z" visited="2026-12-22T10:00:00Z"/>
<bookmark href="file://servidor/x" modified="2026-12-22T10:00:00Z"/><bookmark href="file:///home/a%0Ab" modified="2026-12-22T10:00:00Z"/></xbel>`
	l := parseRecent([]byte(x))
	if len(l) != 1 || l[0].Name != "Relatório.odt" || l[0].Folder != "/home/ana/Documentos" || !l[0].At.Equal(agora) {
		t.Errorf("%+v", l)
	}
	if l := parseRecent([]byte("<x")); l != nil {
		t.Errorf("%+v", l)
	}
}

// computador de mentira, com as pastas numa pasta temporária.
func casa(t *testing.T) (place, func(partes string, idade time.Duration) string) {
	t.Helper()
	base := t.TempDir()
	cria := func(partes string, idade time.Duration) string {
		t.Helper()
		p := filepath.Join(base, filepath.FromSlash(partes))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, agora.Add(-idade), agora.Add(-idade)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := place{remote: func(p string) bool { return strings.HasPrefix(p, `\\`) }, away: func(p string, _ error) bool { return strings.Contains(p, "PEN") }, same: strings.EqualFold, temp: []string{strings.ToLower(filepath.FromSlash("/content.outlook/"))},
		folders: []folder{{"Documentos", filepath.Join(base, "docs")}, {"Downloads", filepath.Join(base, "baixados")}, {"OneDrive", filepath.Join(base, "docs", "nuvem")}},
		drafts:  []string{filepath.Join(base, "rascunhos", "*.asd")}}
	return p, cria
}

func tela(r Result) string {
	var out []string
	for _, f := range r.Files {
		s := fmt.Sprintf("%s %s | %s", f.Kind, f.Name, f.Folder)
		if f.Gone {
			s += " | sumiu"
		}
		if f.Away {
			s += " | fora"
		}
		if f.Temp {
			s += " | temporário"
		}
		if (f.Path == "") != (f.Gone || f.Away || f.Kind == Trash) {
			s += " | caminho " + f.Path
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func TestProcuraOArquivo(t *testing.T) {
	p, cria := casa(t)
	dir := func(s string) string { d, _ := split(s); return d }
	rel := cria("docs/2026/Relatório Final.docx", 48*time.Hour)
	email := cria("cache/Content.Outlook/AB12/relatorio do email.docx", time.Hour)
	cria("docs/nuvem/relatório da nuvem.docx", 90*24*time.Hour)
	cria("docs/.oculta/relatorio secreto.docx", time.Hour)
	cria("docs/~$latório Final.docx", time.Hour)
	cria("baixados/foto.png", time.Hour)
	cria("rascunhos/Relatorio sem salvar.asd", 3*time.Hour)
	cria("rascunhos/antigo.asd", 60*24*time.Hour)
	pasta := filepath.Dir(rel)
	sumido := filepath.Join(pasta, "sumiu.xlsx")
	p.trash = func(context.Context) ([]File, error) {
		return []File{{Kind: Trash, Name: "RELATÓRIO velho.docx", Folder: pasta, At: agora.AddDate(0, 0, -60)}, {Kind: Trash, Name: "planilha.xlsx", Folder: pasta, At: agora.Add(-time.Hour)}}, nil
	}
	p.opened = func(context.Context) ([]File, error) {
		f := func(path string, h int) File {
			d, n := split(path)
			return File{Kind: Opened, Name: n, Folder: d, Path: path, At: agora.Add(-time.Duration(h) * time.Hour)}
		}
		return []File{f(rel, 5), f(rel, 2), f(email, 1), f(sumido, 3), f(pasta, 4), f(filepath.Join(pasta, "PEN", "foto.png"), 7), f(`\\servidor\setor\ata do relatorio.pdf`, 6)}, nil
	}
	quer := strings.Join([]string{"lixeira planilha.xlsx | Documentos › 2026", "rascunho Relatorio sem salvar.asd | " + filepath.Join(dir(dir(pasta)), "rascunhos"),
		"aberto relatorio do email.docx | " + dir(email) + " | temporário", "aberto Relatório Final.docx | Documentos › 2026", "aberto sumiu.xlsx | Documentos › 2026 | sumiu", `aberto ata do relatorio.pdf | \\servidor\setor`, "aberto foto.png | Documentos › 2026 › PEN | fora"}, "\n")
	r := p.look(t.Context(), "", agora)
	if g := tela(r); g != quer || !r.TrashOK || !r.OpenedOK || r.Stopped {
		t.Errorf("recentes:\n%s\n\nquero:\n%s", g, quer)
	}
	quer = strings.Join([]string{"lixeira RELATÓRIO velho.docx | Documentos › 2026", "rascunho Relatorio sem salvar.asd | " + filepath.Join(dir(dir(pasta)), "rascunhos"),
		"aberto relatorio do email.docx | " + dir(email) + " | temporário", "aberto Relatório Final.docx | Documentos › 2026", `aberto ata do relatorio.pdf | \\servidor\setor`, "achado relatório da nuvem.docx | OneDrive"}, "\n")
	if g := tela(p.look(t.Context(), " relatório ", agora)); g != quer {
		t.Errorf("pelo nome:\n%s\n\nquero:\n%s", g, quer)
	}
	if g := tela(p.look(t.Context(), "final RELAT", agora)); g != "aberto Relatório Final.docx | Documentos › 2026" {
		t.Errorf("duas palavras: %s", g)
	}
	if r := p.look(t.Context(), "não existe", agora); len(r.Files) != 0 || r.Stopped {
		t.Errorf("%+v", r)
	}
	// O prazo acabou: diz que não chegou ao fim, em vez de dizer que não há.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.trash = func(ctx context.Context) ([]File, error) { return nil, errors.New("sem acesso") }
	if r := p.look(ctx, "nuvem", agora); !r.Stopped || r.TrashOK || len(r.Files) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestQuantosMostra(t *testing.T) {
	p, cria := casa(t)
	for i := range 30 {
		cria(fmt.Sprintf("docs/ata %02d.txt", i), time.Duration(i)*time.Hour)
	}
	r := p.look(t.Context(), "ata", agora)
	if len(r.Files) != maxEach || r.Files[0].Name != "ata 00.txt" {
		t.Errorf("%d %+v", len(r.Files), r.Files)
	}
	if d, n := split(`C:\`); d != "" || n != "C:" {
		t.Errorf("%q %q", d, n)
	}
	if d, n := split("/arquivo"); d != "/" || n != "arquivo" {
		t.Errorf("%q %q", d, n)
	}
}

// Neste computador: lê de verdade, sem quebrar.
func TestProcuraDeVerdade(t *testing.T) {
	r := Look(t.Context(), "", time.Now())
	t.Logf("%d achados, lixeira %v, abertos %v", len(r.Files), r.TrashOK, r.OpenedOK)
	if runtime.GOOS != "windows" { // aqui a pasta pessoal pode ser a de quem programa, com o cache inteiro do Go
		t.Setenv("HOME", t.TempDir())
	}
	if r = Look(t.Context(), "nome que não existe em lugar nenhum", time.Now()); len(r.Files) != 0 {
		t.Errorf("%+v", r.Files)
	}
}

func FuzzFormatos(f *testing.F) {
	f.Add(atalho(0x20, bloco(1, true, map[int][]byte{0x0c: make([]byte, 0x11), 0x10: []byte("C:\\a.txt\x00"), 0x18: {0}, 0x1c: u16(`C:\a.txt`), 0x20: u16("")})))
	f.Add(atalho(0x20, bloco(2, false, map[int][]byte{0x14: append(make([]byte, 0x14), "\\\\s\\p\x00"...), 0x18: []byte("x\x00")})))
	f.Add(excluido(2, `C:\a.txt`, agora))
	f.Add([]byte(`<xbel><bookmark href="file:///a/b" modified="2026-12-22T10:00:00Z"/></xbel>`))
	f.Add([]byte("Path=/a%20b\nDeletionDate=2026-12-23T09:00:00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if l, ok := parseLink(b); ok && strings.ContainsAny(l.Target, "\x00\n\r\"") {
			t.Fatalf("%q", l.Target)
		}
		_, _, _ = parseRecycled(b)
		for _, x := range parseRecent(b) {
			if x.Name == "" || strings.ContainsAny(x.Path, "\x00\n") {
				t.Fatalf("%+v", x)
			}
		}
		_, _, _ = parseTrashInfo(b, time.UTC)
	})
}
