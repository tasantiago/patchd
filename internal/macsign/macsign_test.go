package macsign

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"debug/macho"
	"encoding/asn1"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var chaveDeRelease = bytes.Repeat([]byte{7}, 32)

func quem(t *testing.T) *Identity {
	t.Helper()
	i, err := New(chaveDeRelease)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// executavel monta um executável de Mac com só o que o assinador lê: o __TEXT, com uma seção, e o __LINKEDIT, com resto bytes.
// assinado: com a assinatura sem dono que o compilador do Go põe.
func executavel(cpu uint32, resto int, assinado bool) []byte {
	const texto, conteudo = 0x2000, 0x1000
	var cmds []byte
	seg := func(nome string, off, tam uint64, secoes ...uint32) {
		cmds = le.AppendUint32(cmds, lcSegment)
		cmds = le.AppendUint32(cmds, uint32(segmentSize+sectionSize*len(secoes)))
		cmds = append(cmds, append([]byte(nome), make([]byte, 16-len(nome))...)...)
		for _, v := range []uint64{0x100000000 + off, tam, off, tam} {
			cmds = le.AppendUint64(cmds, v)
		}
		for _, v := range []uint32{5, 5, uint32(len(secoes)), 0} {
			cmds = le.AppendUint32(cmds, v)
		}
		for _, off := range secoes {
			s := make([]byte, sectionSize)
			copy(s, "__text")
			copy(s[16:], nome)
			le.PutUint32(s[48:], off)
			cmds = append(cmds, s...)
		}
	}
	velha := 0
	if assinado {
		velha = 0x90
	}
	seg("__TEXT", 0, texto, 0, conteudo)
	seg("__LINKEDIT", texto, uint64(resto+velha))
	n := uint32(3)
	for _, v := range []uint32{lcBuildVersion, 24, 1, 0xd0000, 0x1a0200, 0} {
		cmds = le.AppendUint32(cmds, v)
	}
	if assinado {
		n++
		for _, v := range []uint32{lcCodeSig, codeSigSize, uint32(texto + resto), uint32(velha)} {
			cmds = le.AppendUint32(cmds, v)
		}
	}
	var out []byte
	for _, v := range []uint32{machoMagic, cpu, 0, machoExec, n, uint32(len(cmds)), 0x200004, 0} {
		out = le.AppendUint32(out, v)
	}
	out = append(out, cmds...)
	out = append(out, make([]byte, conteudo-len(out))...)
	for i := len(out); i < texto+resto; i++ {
		out = append(out, byte(i*31))
	}
	return append(out, bytes.Repeat([]byte{0xee}, velha)...)
}

// ler devolve as partes da assinatura do executável, sem usar nada do assinador além dos números do formato.
func ler(t *testing.T, exe []byte) (inicio int, partes map[uint32][]byte) {
	t.Helper()
	f, err := macho.NewFile(bytes.NewReader(exe))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range f.Loads {
		if raw := l.Raw(); le.Uint32(raw) == lcCodeSig {
			if inicio != 0 {
				t.Fatal("duas assinaturas")
			}
			inicio = int(le.Uint32(raw[8:]))
			if tam := int(le.Uint32(raw[12:])); inicio+tam != len(exe) || inicio%16 != 0 {
				t.Fatalf("a assinatura vai de %d a %d, e o arquivo tem %d", inicio, inicio+tam, len(exe))
			}
		}
	}
	link := f.Segment("__LINKEDIT")
	if inicio == 0 || link.Offset+link.Filesz != uint64(len(exe)) || link.Memsz < link.Filesz || link.Memsz%0x4000 != 0 {
		t.Fatalf("assinatura em %d; __LINKEDIT %+v; arquivo %d", inicio, link.SegmentHeader, len(exe))
	}
	sig := exe[inicio:]
	if be.Uint32(sig) != magicSignature || int(be.Uint32(sig[4:])) > len(sig) {
		t.Fatalf("cabeçalho da assinatura: %x", sig[:12])
	}
	sig = sig[:be.Uint32(sig[4:])]
	partes = map[uint32][]byte{}
	for k := range int(be.Uint32(sig[8:])) {
		p := sig[be.Uint32(sig[16+8*k:]):]
		partes[be.Uint32(sig[12+8*k:])] = p[:be.Uint32(p[4:])]
	}
	return inicio, partes
}

func TestAssinar(t *testing.T) {
	i := quem(t)
	for nome, c := range map[string]struct {
		cpu      uint32
		resto    int
		assinado bool
	}{
		"Intel, sem assinatura": {0x01000007, 5003, false}, "Apple Silicon, com a do compilador": {cpuARM64, 5008, true}, "página cheia": {cpuARM64, 0x3000, true}, "uma página": {0x01000007, 16, false},
	} {
		t.Run(nome, func(t *testing.T) {
			antes := executavel(c.cpu, c.resto, c.assinado)
			copia := slices.Clone(antes)
			exe, err := i.Sign(antes, "patchd-agent")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(antes, copia) {
				t.Error("mexeu no original")
			}
			inicio, p := ler(t, exe)
			if quer := 0x2000 + (c.resto+15)/16*16; inicio != quer {
				t.Errorf("a assinatura começa em %#x, e não em %#x", inicio, quer)
			}
			// O conteúdo do programa é o mesmo.
			if !bytes.Equal(exe[0x1000:0x2000+c.resto], antes[0x1000:0x2000+c.resto]) {
				t.Error("o programa mudou")
			}

			d := p[slotDirectory]
			campo := func(n int) uint32 { return be.Uint32(d[4*n:]) }
			if campo(0) != magicDirectory || campo(2) != 0x20500 || campo(3) != 0x10000 || campo(8) != uint32(inicio) || !bytes.Equal(d[36:40], []byte{32, 2, 0, 12}) {
				t.Errorf("diretório: %x", d[:40])
			}
			if n := bytes.IndexByte(d[campo(5):], 0); string(d[campo(5):int(campo(5))+n]) != "patchd-agent" {
				t.Errorf("identificador: %q", d[campo(5):campo(5)+20])
			}
			if be.Uint64(d[64:]) != 0 || be.Uint64(d[72:]) != 0x2000 || be.Uint64(d[80:]) != 1 || be.Uint32(d[88:]) != 0x1a0200 {
				t.Errorf("o trecho executável: %x", d[64:96])
			}
			paginas, hashes := int(campo(7)), int(campo(4))
			if paginas != (inicio+4095)/4096 || len(d) != hashes+32*paginas || campo(6) != 2 {
				t.Fatalf("%d páginas, %d bytes", paginas, len(d))
			}
			for k := range paginas {
				if s := sha256.Sum256(exe[k*4096 : min((k+1)*4096, inicio)]); !bytes.Equal(s[:], d[hashes+32*k:hashes+32*k+32]) {
					t.Errorf("o resumo da página %d não confere", k)
				}
			}
			if s := sha256.Sum256(p[slotRequirements]); !bytes.Equal(s[:], d[hashes-64:hashes-32]) || !bytes.Equal(d[hashes-32:hashes], make([]byte, 32)) {
				t.Error("o resumo do requisito não confere, ou apareceu um Info.plist")
			}
			conferirCMS(t, i, p[slotCMS][8:], d)

			// A mesma entrada dá a mesma saída, e assinar o assinado não muda nada.
			outra, err := quem(t).Sign(antes, "patchd-agent")
			if err != nil || !bytes.Equal(exe, outra) {
				t.Errorf("a segunda vez saiu diferente: %v", err)
			}
			if deNovo, err := i.Sign(exe, "patchd-agent"); err != nil || !bytes.Equal(exe, deNovo) {
				t.Errorf("assinar de novo: %v", err)
			}
		})
	}
}

// conferirCMS confere a assinatura do diretório como quem a lê, e com o openssl, se houver.
func conferirCMS(t *testing.T, i *Identity, der, conteudo []byte) {
	t.Helper()
	var m message
	if resto, err := asn1.Unmarshal(der, &m); err != nil || len(resto) != 0 {
		t.Fatalf("CMS: %v, sobrou %d", err, len(resto))
	}
	s := m.Content.Signers[0]
	attrs := append([]byte{0x31}, s.Attributes.FullBytes[1:]...)
	if err := i.cert.CheckSignature(x509.ECDSAWithSHA256, attrs, s.Signature); err != nil {
		t.Errorf("a assinatura dos atributos: %v", err)
	}
	if sum := sha256.Sum256(conteudo); !bytes.Contains(attrs, sum[:]) {
		t.Error("os atributos não têm o resumo do diretório")
	}
	if !bytes.Contains(m.Content.Certificates.FullBytes, i.cert.Raw) {
		t.Error("o certificado não foi junto")
	}
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		t.Log("sem o openssl: a assinatura só foi conferida aqui")
		return
	}
	dir := t.TempDir()
	for nome, b := range map[string][]byte{"sig.der": der, "dir": conteudo} {
		if err := os.WriteFile(filepath.Join(dir, nome), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command(openssl, "cms", "-verify", "-binary", "-inform", "DER", "-in", filepath.Join(dir, "sig.der"), "-content", filepath.Join(dir, "dir"), "-noverify", "-out", os.DevNull).CombinedOutput()
	if err != nil {
		t.Errorf("openssl: %v: %s", err, out)
	}
}

// A identidade sai da chave de release, e não pode mudar com o Go nem com este código: cada Mac pediria as permissões de novo.
// Se este teste cair depois de atualizar o Go, conserte o certificado, e não o teste.
func TestAMesmaIdentidadeSempre(t *testing.T) {
	i := quem(t)
	const quer = "5e0ab93082e0a2b2b0a287a4982ef322282fb0ad"
	if got := i.Fingerprint(); got != quer {
		t.Errorf("a identidade mudou: %s", got)
	}
	if got := i.Requirement("patchd-agent"); got != `identifier "patchd-agent" and certificate leaf = H"`+quer+`"` {
		t.Errorf("requisito: %s", got)
	}
	outra, err := New(bytes.Repeat([]byte{8}, 32))
	if err != nil || outra.Fingerprint() == quer {
		t.Errorf("outra chave de release deu a mesma identidade: %v", err)
	}
	c := i.cert
	if err := c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature); err != nil || c.IsCA || !slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageCodeSigning) {
		t.Errorf("certificado: %v, CA %v, uso %v", err, c.IsCA, c.ExtKeyUsage)
	}
}

// O requisito compilado, como o macOS o lê: o codesign de um Mac de verdade mostrou estes bytes como o texto do Requirement.
func TestRequisito(t *testing.T) {
	quer := "fade0c01" + "00000058" + "00000001" + "00000003" + "00000014" + // um requisito, o que identifica o programa
		"fade0c00" + "00000044" + "00000001" + "00000006" + // uma expressão: E
		"00000002" + "0000000c" + hex.EncodeToString([]byte("patchd-agent")) + // o identificador
		"00000004" + "00000000" + "00000014" + "5e0ab93082e0a2b2b0a287a4982ef322282fb0ad" // o certificado de quem assinou
	if got := hex.EncodeToString(quem(t).requirements("patchd-agent")); got != quer {
		t.Errorf("%s\n%s", got, quer)
	}
}

func TestNaoAssina(t *testing.T) {
	i := quem(t)
	bom := executavel(cpuARM64, 5000, true)
	muda := func(f func(b []byte) []byte) []byte { return f(slices.Clone(bom)) }
	cheio := executavel(cpuARM64, 5000, false)
	copy(cheio[headerSize+le.Uint32(cheio[20:]):], "algo aqui")
	// O programa começa logo depois dos comandos, e com zeros: parece espaço livre, e não é.
	colado := executavel(cpuARM64, 5000, false)
	le.PutUint32(colado[headerSize+segmentSize+sectionSize+48:], headerSize+le.Uint32(colado[20:]))
	for nome, c := range map[string]struct {
		exe  []byte
		quer string
	}{
		"nada":                   {nil, "não é um executável de Mac"},
		"do Linux":               {append([]byte("\x7fELF"), make([]byte, 100)...), "não é um executável de Mac"},
		"biblioteca":             {muda(func(b []byte) []byte { b[12] = 6; return b }), "não é um executável de Mac"},
		"cortado":                {bom[:len(bom)-1], "no fim do executável"},
		"cortado no começo":      {bom[:100], "cortado"},
		"com algo no fim":        {append(slices.Clone(bom), 0), "no fim do executável"},
		"sem assinatura e sobra": {append(executavel(cpuARM64, 5000, false), 0), "depois do fim"},
		"sem espaço":             {cheio, "não há espaço"},
		"o programa vem colado":  {colado, "não há espaço"},
		"comando sem tamanho":    {muda(func(b []byte) []byte { le.PutUint32(b[36:], 0); return b }), "tamanho inválido"},
		"comando que passa":      {muda(func(b []byte) []byte { le.PutUint32(b[36:], 1<<30); return b }), "tamanho inválido"},
		"sem o __TEXT":           {muda(func(b []byte) []byte { b[42] = 'X'; return b }), "sem as partes"},
		"comandos a menos":       {muda(func(b []byte) []byte { b[16]--; return b }), "sem as partes"},
		"comandos a mais":        {muda(func(b []byte) []byte { b[16]++; return b }), "cortados"},
	} {
		if out, err := i.Sign(c.exe, "patchd-agent"); err == nil || out != nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	for _, nome := range []string{"", ".x", "a b", `a" or anchor apple`, "a\x00b", strings.Repeat("a", 101)} {
		if _, err := i.Sign(bom, nome); err == nil {
			t.Errorf("aceitou o nome %q", nome)
		}
	}
}

// Um executável estragado é recusado ou assinado, e nunca derruba a ferramenta.
func FuzzAssinar(f *testing.F) {
	i, err := New(chaveDeRelease)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(executavel(cpuARM64, 100, true))
	f.Add(executavel(0x01000007, 100, false))
	f.Fuzz(func(t *testing.T, exe []byte) {
		out, err := i.Sign(exe, "patchd-agent")
		if err == nil && len(out) <= len(exe)/2 {
			t.Errorf("saiu com %d de %d bytes", len(out), len(exe))
		}
	})
}
