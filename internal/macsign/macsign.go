// Package macsign assina o agente do Mac com uma identidade que não muda de uma versão para a outra, sem conta de desenvolvedor na
// Apple e sem precisar de um Mac (docs/macos.md).
//
// O macOS guarda as permissões que só saem com a mão de alguém, como o Acesso Total ao Disco, pela assinatura do programa. O
// compilador do Go não assina os executáveis para Intel, e nos para Apple Silicon põe uma assinatura sem dono, que só vale para
// aqueles bytes: a cada atualização do agente, a permissão se perderia. Com esta, o que o macOS guarda é "o patchd-agent assinado
// por este certificado", e o certificado sai sempre igual da chave de release.
//
// O certificado não vem de uma autoridade, e só prova que é o mesmo de antes. Quem garante ao agente que uma versão é legítima
// continua sendo o manifesto assinado (internal/release).
//
// O formato é o do cs_blobs.h do xnu e o da linguagem de requisitos do Security.framework: um bloco no fim do executável com o
// diretório (o resumo de cada página), o requisito e uma assinatura CMS do diretório.
package macsign

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/sha1" // #nosec G505 -- a linguagem de requisitos da Apple só aponta um certificado pelo SHA-1
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"time"
)

// Identity é quem assina: uma chave e o certificado dela, feito por ela mesma.
type Identity struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

// New tira a identidade da chave de release. A mesma chave dá a mesma identidade, byte por byte: não há outro segredo para guardar
// nem para perder.
func New(release []byte) (*Identity, error) {
	raw, err := hkdf.Key(sha256.New, release, nil, "patchd: a identidade do agente no Mac, v1", 48)
	if err != nil {
		return nil, err
	}
	// Um número de 1 a N-1, com 128 bits de sobra para o resto da divisão não pender para lado nenhum (FIPS 186-5, A.2.1).
	one := big.NewInt(1)
	d := new(big.Int).SetBytes(raw)
	d.Add(d.Mod(d, new(big.Int).Sub(elliptic.P256().Params().N, one)), one)
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), d.FillBytes(make([]byte, 32)))
	if err != nil {
		return nil, err
	}
	// Tudo fixo: o que mudar aqui muda a identidade, e cada Mac pede as permissões de novo.
	t := &x509.Certificate{SerialNumber: one, Subject: pkix.Name{CommonName: "patchd-agent"},
		NotBefore: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2126, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(nil, t, t, key.Public(), key) // sem sorteio: a assinatura do certificado também sai igual
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &Identity{key: key, cert: cert}, nil
}

// Fingerprint é o SHA-1 do certificado, como o codesign o mostra.
func (i *Identity) Fingerprint() string { return fmt.Sprintf("%x", i.sum()) }

func (i *Identity) sum() [sha1.Size]byte { return sha1.Sum(i.cert.Raw) } // #nosec G401 -- idem

// Requirement é o que o macOS confere na versão nova, na linguagem do codesign -r.
func (i *Identity) Requirement(name string) string {
	return fmt.Sprintf("identifier %q and certificate leaf = H%q", name, i.Fingerprint())
}

const (
	machoMagic  = 0xfeedfacf // 64 bits, little endian
	machoExec   = 2
	cpuARM64    = 0x0100000c
	headerSize  = 32
	segmentSize = 72
	sectionSize = 80
	codeSigSize = 16

	lcSegment      = 0x19
	lcCodeSig      = 0x1d
	lcBuildVersion = 0x32

	magicDirectory    = 0xfade0c02
	magicRequirement  = 0xfade0c00
	magicRequirements = 0xfade0c01
	magicSignature    = 0xfade0cc0
	magicWrapper      = 0xfade0b01

	slotDirectory    = 0
	slotRequirements = 2
	slotCMS          = 0x10000

	directoryVersion = 0x20500 // a que tem o runtime protegido
	directorySize    = 96
	// flagRuntime é o "hardened runtime". Sem ele, qualquer programa da pessoa abriria o agente com uma biblioteca sua dentro
	// (DYLD_INSERT_LIBRARIES) e herdaria as permissões que o agente recebeu. Com a proteção de integridade do macOS desligada, como
	// nos Macs do CI, ele não segura nada, nem nos programas da Apple.
	flagRuntime = 0x10000
	execMain    = 1 // o trecho executável é o do programa principal

	pageBits = 12
	pageSize = 1 << pageBits

	// cmsRoom é o espaço da assinatura CMS: o tamanho dela muda um pouco, e o cabeçalho do executável, que ela cobre, já o diz.
	cmsRoom = 2048
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,99}$`)

var (
	le = binary.LittleEndian
	be = binary.BigEndian
)

// segment é um trecho do executável: onde o comando dele está, e onde o conteúdo dele está no arquivo.
type segment struct{ at, off, size uint64 }

// layout é o que interessa de um executável de 64 bits.
type layout struct {
	cmds, end uint64 // quantos comandos, e onde eles acabam
	free      uint64 // onde começa o conteúdo: até aqui cabem mais comandos
	text      segment
	linkedit  segment
	signature uint64 // onde está o comando da assinatura; 0: não tem
	limit     uint64 // onde acaba o que se assina
	sdk       uint32
	arm       bool
}

// parse confere o executável e acha as partes. O fim do arquivo tem de ser do __LINKEDIT, onde a assinatura mora.
func parse(exe []byte) (m layout, err error) {
	size := uint64(len(exe))
	if size < headerSize || le.Uint32(exe) != machoMagic || le.Uint32(exe[12:]) != machoExec {
		return m, errors.New("não é um executável de Mac de 64 bits")
	}
	m.arm = le.Uint32(exe[4:]) == cpuARM64
	m.cmds, m.end, m.free, m.limit = uint64(le.Uint32(exe[16:])), headerSize, size, size
	stop := headerSize + uint64(le.Uint32(exe[20:]))
	if stop > size {
		return m, errors.New("executável cortado")
	}
	for range m.cmds {
		if m.end+8 > stop {
			return m, errors.New("comandos do executável cortados")
		}
		cmd := exe[m.end:stop]
		n := uint64(le.Uint32(cmd[4:]))
		if n < 8 || n > uint64(len(cmd)) {
			return m, errors.New("comando do executável com tamanho inválido")
		}
		cmd = cmd[:n]
		switch kind := le.Uint32(cmd); {
		case kind == lcSegment && n >= segmentSize:
			s := segment{at: m.end, off: le.Uint64(cmd[40:]), size: le.Uint64(cmd[48:])}
			switch string(bytes.TrimRight(cmd[8:24], "\x00")) {
			case "__TEXT":
				m.text = s
			case "__LINKEDIT":
				m.linkedit = s
			}
			for sec := cmd[segmentSize:]; len(sec) >= sectionSize; sec = sec[sectionSize:] {
				if off := uint64(le.Uint32(sec[48:])); off > 0 {
					m.free = min(m.free, off)
				}
			}
		case kind == lcCodeSig && n == codeSigSize:
			m.signature, m.limit = m.end, uint64(le.Uint32(cmd[8:]))
			if m.limit+uint64(le.Uint32(cmd[12:])) != size {
				return m, errors.New("a assinatura que já existe não está no fim do executável")
			}
		case kind == lcBuildVersion && n >= 24:
			m.sdk = le.Uint32(cmd[16:])
		}
		m.end += n
	}
	switch l := m.linkedit; {
	case m.text.at == 0 || l.at == 0 || m.end != stop:
		return m, errors.New("executável sem as partes de sempre")
	case l.off > m.limit || l.off+l.size != size:
		return m, errors.New("o executável tem algo depois do fim")
	}
	return m, nil
}

// Sign devolve o executável assinado. A mesma entrada dá a mesma saída. O que já houver de assinatura sai.
func (i *Identity) Sign(exe []byte, name string) ([]byte, error) {
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("nome %q inválido", name)
	}
	m, err := parse(exe)
	if err != nil {
		return nil, err
	}
	if m.signature == 0 {
		if m.end+codeSigSize > m.free || len(bytes.Trim(exe[m.end:m.end+codeSigSize], "\x00")) > 0 {
			return nil, errors.New("não há espaço no cabeçalho do executável para a assinatura")
		}
	}
	out := slices.Clone(exe[:m.limit])
	out = append(out, make([]byte, up(m.limit, 16)-m.limit)...)
	limit := uint64(len(out))
	if m.signature == 0 {
		m.signature = m.end
		le.PutUint32(out[m.end:], lcCodeSig)
		le.PutUint32(out[m.end+4:], codeSigSize)
		le.PutUint32(out[16:], le.Uint32(out[16:])+1)
		le.PutUint32(out[20:], le.Uint32(out[20:])+codeSigSize)
	}

	// Os tamanhos primeiro: o cabeçalho os diz, e a assinatura cobre o cabeçalho.
	req := i.requirements(name)
	pages := (limit + pageSize - 1) / pageSize
	hashes := directorySize + uint64(len(name)) + 1 + slotRequirements*sha256.Size
	dirSize := hashes + pages*sha256.Size
	const index = 12 + 3*8 // o cabeçalho do bloco e as três entradas
	size := up(index+dirSize+uint64(len(req))+cmsRoom, 16)
	if limit+size > 1<<31 {
		return nil, errors.New("executável grande demais")
	}
	le.PutUint32(out[m.signature+8:], u32(limit))
	le.PutUint32(out[m.signature+12:], u32(size))
	link := limit + size - m.linkedit.off
	le.PutUint64(out[m.linkedit.at+48:], link)
	le.PutUint64(out[m.linkedit.at+32:], up(link, 1<<14)) // na memória, em páginas de 16 KB, a maior das duas arquiteturas

	dir := make([]byte, 0, dirSize)
	for _, v := range []uint64{magicDirectory, dirSize, directoryVersion, flagRuntime, hashes, directorySize, slotRequirements, pages, limit} {
		dir = be.AppendUint32(dir, u32(v))
	}
	dir = append(dir, sha256.Size, 2, 0, pageBits) // 2: SHA-256
	dir = append(dir, make([]byte, 4+4+4+4+8)...)  // reservado, pedaços, equipe, reservado, limite de 64 bits
	dir = be.AppendUint64(dir, m.text.off)
	dir = be.AppendUint64(dir, m.text.size)
	dir = be.AppendUint64(dir, execMain)
	dir = be.AppendUint32(dir, m.sdk)
	dir = be.AppendUint32(dir, 0)
	dir = append(append(dir, name...), 0)
	sum := sha256.Sum256(req)
	dir = append(dir, sum[:]...)                    // o requisito
	dir = append(dir, make([]byte, sha256.Size)...) // o Info.plist, que um executável solto não tem
	for p := range slices.Chunk(out, pageSize) {
		sum = sha256.Sum256(p)
		dir = append(dir, sum[:]...)
	}

	cms, err := i.cms(dir)
	if err != nil {
		return nil, err
	}
	if len(cms)+8 > cmsRoom {
		return nil, errors.New("a assinatura não coube no espaço dela")
	}
	parts := []struct {
		slot uint32
		data []byte
	}{{slotDirectory, dir}, {slotRequirements, req}, {slotCMS, blob(magicWrapper, cms)}}
	var toc, body []byte
	toc = be.AppendUint32(toc, u32(len(parts)))
	for _, p := range parts {
		toc = be.AppendUint32(toc, p.slot)
		toc = be.AppendUint32(toc, u32(index+len(body)))
		body = append(body, p.data...)
	}
	out = append(out, blob(magicSignature, append(toc, body...))...)
	return append(out, make([]byte, limit+size-uint64(len(out)))...), nil
}

// u32 é um tamanho ou uma posição dentro do executável assinado. Cabe: o Sign recusa o que passa de 2 GB.
func u32[T int | uint64](n T) uint32 { return uint32(n) } // #nosec G115 -- idem

// up arredonda para cima, até um múltiplo de to.
func up(n, to uint64) uint64 { return (n + to - 1) / to * to }

// blob: o formato de todo pedaço da assinatura: o tipo, o tamanho e o conteúdo.
func blob(magic uint32, data []byte) []byte {
	out := be.AppendUint32(nil, magic)
	out = be.AppendUint32(out, u32(8+len(data)))
	return append(out, data...)
}

// requirements é o Requirement compilado, como o requisito que identifica o programa ("designated").
func (i *Identity) requirements(name string) []byte {
	const (
		kindExpr       = 1
		opIdent        = 2
		opAnchorHash   = 4
		opAnd          = 6
		leaf           = 0
		kindDesignated = 3
	)
	text := func(b, s []byte) []byte {
		b = be.AppendUint32(b, u32(len(s)))
		b = append(b, s...)
		return append(b, make([]byte, up(uint64(len(s)), 4)-uint64(len(s)))...)
	}
	sum := i.sum()
	expr := be.AppendUint32(nil, kindExpr)
	expr = be.AppendUint32(expr, opAnd)
	expr = text(be.AppendUint32(expr, opIdent), []byte(name))
	expr = be.AppendUint32(expr, opAnchorHash)
	expr = text(be.AppendUint32(expr, leaf), sum[:])

	set := be.AppendUint32(nil, 1) // um requisito só
	set = be.AppendUint32(set, kindDesignated)
	set = be.AppendUint32(set, 8+4+8)
	return blob(magicRequirements, append(set, blob(magicRequirement, expr)...))
}

// A assinatura CMS (RFC 5652), sem o conteúdo dentro: só o que o macOS lê.
type (
	attribute struct {
		Type   asn1.ObjectIdentifier
		Values []any `asn1:"set"`
	}
	signer struct {
		Version int
		Issuer  struct {
			Name   asn1.RawValue
			Serial *big.Int
		}
		Digest     pkix.AlgorithmIdentifier
		Attributes asn1.RawValue
		Algorithm  pkix.AlgorithmIdentifier
		Signature  []byte
	}
	signedData struct {
		Version      int
		Digests      []pkix.AlgorithmIdentifier `asn1:"set"`
		Content      struct{ Type asn1.ObjectIdentifier }
		Certificates asn1.RawValue
		Signers      []signer `asn1:"set"`
	}
	message struct {
		Type    asn1.ObjectIdentifier
		Content signedData `asn1:"explicit,tag:0"`
	}
)

var (
	oidData          = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	oidSignedData    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	oidContentType   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 3}
	oidMessageDigest = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 4}
	oidSHA256        = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	oidECDSASHA256   = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}
)

func (i *Identity) cms(content []byte) ([]byte, error) {
	sum := sha256.Sum256(content)
	attrs, err := asn1.MarshalWithParams([]attribute{{oidContentType, []any{oidData}}, {oidMessageDigest, []any{sum[:]}}}, "set")
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(attrs)
	sig, err := i.key.Sign(nil, digest[:], crypto.SHA256) // sem sorteio (RFC 6979)
	if err != nil {
		return nil, err
	}
	context := func(der []byte) asn1.RawValue { // a mesma lista, com a etiqueta [0]
		return asn1.RawValue{FullBytes: append([]byte{0xa0}, der[1:]...)}
	}
	certs, err := asn1.MarshalWithParams([]asn1.RawValue{{FullBytes: i.cert.Raw}}, "set")
	if err != nil {
		return nil, err
	}
	sha := pkix.AlgorithmIdentifier{Algorithm: oidSHA256}
	s := signer{Version: 1, Digest: sha, Attributes: context(attrs), Algorithm: pkix.AlgorithmIdentifier{Algorithm: oidECDSASHA256}, Signature: sig}
	s.Issuer.Name, s.Issuer.Serial = asn1.RawValue{FullBytes: i.cert.RawIssuer}, i.cert.SerialNumber
	m := message{Type: oidSignedData, Content: signedData{Version: 1, Digests: []pkix.AlgorithmIdentifier{sha}, Certificates: context(certs), Signers: []signer{s}}}
	m.Content.Content.Type = oidData
	return asn1.Marshal(m)
}
