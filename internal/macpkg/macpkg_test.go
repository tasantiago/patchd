package macpkg

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/sha1" // #nosec G505 -- o formato
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"
)

type arquivoXar struct {
	Name string `xml:"name"`
	Type string `xml:"type"`
	Data struct {
		Length    int64  `xml:"length"`
		Offset    int64  `xml:"offset"`
		Size      int64  `xml:"size"`
		Extracted string `xml:"extracted-checksum"`
		Archived  string `xml:"archived-checksum"`
	} `xml:"data"`
	Kids []arquivoXar `xml:"file"`
}

// abre lê o .pkg como o macOS: o cabeçalho, o índice e os arquivos, com as conferências.
func abre(t *testing.T, pkg []byte) map[string][]byte {
	t.Helper()
	if len(pkg) < xarHeader || string(pkg[:4]) != "xar!" || binary.BigEndian.Uint16(pkg[4:]) != xarHeader || binary.BigEndian.Uint16(pkg[6:]) != 1 || binary.BigEndian.Uint32(pkg[24:]) != 1 {
		t.Fatalf("cabeçalho: %x", pkg[:min(len(pkg), xarHeader)])
	}
	n := int(binary.BigEndian.Uint64(pkg[8:]))
	packed, heap := pkg[xarHeader:xarHeader+n], pkg[xarHeader+n:]
	z, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil || len(raw) != int(binary.BigEndian.Uint64(pkg[16:])) {
		t.Fatalf("índice: %v, %d bytes", err, len(raw))
	}
	if sum := sha1.Sum(packed); !bytes.Equal(sum[:], heap[:20]) { // #nosec G401 -- o formato
		t.Error("a conferência do índice não bate")
	}
	var toc struct {
		TOC struct {
			Quando string       `xml:"creation-time"`
			Files  []arquivoXar `xml:"file"`
		} `xml:"toc"`
	}
	if err := xml.Unmarshal(raw, &toc); err != nil || toc.TOC.Quando != "2026-12-23T14:00:00" {
		t.Fatalf("%v, feito em %q", err, toc.TOC.Quando)
	}
	out, fim := map[string][]byte{}, int64(20)
	var anda func(string, []arquivoXar)
	anda = func(pasta string, l []arquivoXar) {
		for _, f := range l {
			if f.Type == "directory" {
				anda(pasta+f.Name+"/", f.Kids)
				continue
			}
			if f.Data.Offset != fim || f.Data.Length != f.Data.Size {
				t.Errorf("%s: no lugar errado: %+v", f.Name, f.Data)
			}
			fim += f.Data.Length
			b := heap[f.Data.Offset:fim]
			sum := sha1.Sum(b) // #nosec G401 -- o formato
			if h := hex.EncodeToString(sum[:]); h != f.Data.Extracted || h != f.Data.Archived {
				t.Errorf("%s: a conferência não bate", f.Name)
			}
			out[pasta+f.Name] = b
		}
	}
	anda("", toc.TOC.Files)
	if fim != int64(len(heap)) {
		t.Errorf("sobraram %d bytes", int64(len(heap))-fim)
	}
	return out
}

type noCpio struct{ modo, dono, conteudo string }

func abreCpio(t *testing.T, b []byte) map[string]noCpio {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]noCpio{}
	octal := func(s string) int64 {
		n, err := strconv.ParseInt(s, 8, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for len(raw) > 0 {
		if len(raw) < 76 || string(raw[:6]) != "070707" {
			t.Fatalf("entrada fora do formato: %q", raw[:min(len(raw), 80)])
		}
		h := string(raw[:76])
		nome, tam := octal(h[59:65]), octal(h[65:76])
		n := string(raw[76 : 76+nome-1])
		if n == "TRAILER!!!" {
			return out
		}
		out[n] = noCpio{h[18:24], h[24:36], string(raw[76+nome : 76+nome+tam])}
		raw = raw[76+nome+tam:]
	}
	t.Fatal("sem o fim")
	return nil
}

func exemplo(muda func(*Package)) Package {
	p := Package{ID: "com.exemplo.agente", Version: "0.90.0", Title: "Agente <da TI> & cia", Welcome: "Olá, Ana.\n", Script: "#!/bin/sh\necho oi\n", At: time.Date(2026, 12, 23, 11, 0, 0, 0, time.FixedZone("Brasília", -3*3600)),
		Files: []File{{Name: "agente-arm64", Exec: true, Size: 5, Data: strings.NewReader("corpo")}, {Name: "segredo", Size: 3, Data: strings.NewReader("tok")}, {Name: "vazio", Data: strings.NewReader("")}}}
	if muda != nil {
		muda(&p)
	}
	return p
}

func TestPacote(t *testing.T) {
	var a, b bytes.Buffer
	if err := exemplo(nil).Write(&a); err != nil {
		t.Fatal(err)
	}
	if err := exemplo(nil).Write(&b); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Errorf("o mesmo pacote saiu diferente: %v", err)
	}
	f := abre(t, a.Bytes())
	if len(f) != 4 || string(f["Resources/inicio.txt"]) != "Olá, Ana.\n" || strings.Contains(string(f["Distribution"]), "<conclusion") {
		t.Errorf("arquivos: %d %q", len(f), f["Resources/inicio.txt"])
	}
	b.Reset()
	if err := exemplo(func(p *Package) { p.Done = "Pronto.\n" }).Write(&b); err != nil {
		t.Fatal(err)
	}
	if f := abre(t, b.Bytes()); len(f) != 5 || string(f["Resources/fim.txt"]) != "Pronto.\n" || !strings.Contains(string(f["Distribution"]), `<conclusion file="fim.txt" mime-type="text/plain"/>`) || xml.Unmarshal(f["Distribution"], new(struct{})) != nil {
		t.Errorf("a última tela: %d %s", len(f), f["Distribution"])
	}
	for nome, quer := range map[string][]string{
		"Distribution":               {"<title>Agente &lt;da TI&gt; &amp; cia</title>", `hostArchitectures="arm64,x86_64"`, `version="0.90.0" onConclusion="none" installKBytes="0">#instalador.pkg</pkg-ref>`, `<os-version min="13.0"/>`},
		"instalador.pkg/PackageInfo": {`identifier="com.exemplo.agente"`, `version="0.90.0"`, `auth="root"`, `<postinstall file="./postinstall"/>`},
	} {
		var x struct{}
		if err := xml.Unmarshal(f[nome], &x); err != nil {
			t.Errorf("%s: %v", nome, err)
		}
		for _, q := range quer {
			if !strings.Contains(string(f[nome]), q) {
				t.Errorf("%s: faltou %q", nome, q)
			}
		}
	}
	c := abreCpio(t, f["instalador.pkg/Scripts"])
	root := strings.Repeat("0", 12)
	for nome, quer := range map[string]noCpio{".": {"040755", root, ""}, "./postinstall": {"100755", root, "#!/bin/sh\necho oi\n"}, "./agente-arm64": {"100755", root, "corpo"}, "./segredo": {"100600", root, "tok"}, "./vazio": {"100600", root, ""}} {
		if c[nome] != quer {
			t.Errorf("%s: %+v", nome, c[nome])
		}
	}
	if len(c) != 5 {
		t.Errorf("%d entradas", len(c))
	}
}

func TestPacoteRecusado(t *testing.T) {
	for nome, tam := range map[string]int64{"tamanho negativo": -1, "não cabe": maxCpioFile + 1} {
		if err := exemplo(func(p *Package) { p.Files[0].Size = tam }).Write(io.Discard); err == nil || !strings.Contains(err.Error(), "fora do formato") {
			t.Errorf("%s: %v", nome, err)
		}
	}
	for nome, muda := range map[string]func(*Package){
		"identificador":      func(p *Package) { p.ID = `x"y` },
		"versão":             func(p *Package) { p.Version = "v0.90.0" },
		"script":             func(p *Package) { p.Script = "echo oi" },
		"nome com pasta":     func(p *Package) { p.Files[0].Name = "../x" },
		"nome repetido":      func(p *Package) { p.Files[1].Name = p.Files[0].Name },
		"nome do script":     func(p *Package) { p.Files[1].Name = "postinstall" },
		"menor que o dito":   func(p *Package) { p.Files[0].Size = 6 },
		"maior que o dito":   func(p *Package) { p.Files[0].Size = 4 },
		"a leitura falhou":   func(p *Package) { p.Files[0].Data = io.MultiReader(strings.NewReader("cor"), quebrado{}) },
		"não há onde gravar": nil,
	} {
		w := io.Writer(io.Discard)
		if muda == nil {
			w = quebrado{}
		}
		if err := exemplo(muda).Write(w); err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
}

type quebrado struct{}

func (quebrado) Read([]byte) (int, error)  { return 0, fmt.Errorf("disco com defeito") }
func (quebrado) Write([]byte) (int, error) { return 0, fmt.Errorf("disco cheio") }
