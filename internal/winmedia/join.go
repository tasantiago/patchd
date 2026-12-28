package winmedia

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

// A entrada no domínio sem senha (docs/provisionamento.md): quem administra o Active Directory roda o djoin, da Microsoft, para aquele nome, e o arquivo que
// ele grava vai no pen drive. Nele está a senha inicial da conta do computador, e não a de uma pessoa: serve só para aquele computador, e perde o valor quando
// ele troca a própria senha, no fim da instalação.

// MaxJoinFile: o arquivo do djoin tem de 2 a 20 KB.
const MaxJoinFile = 64 << 10

var (
	domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	unitPath   = regexp.MustCompile(`(?i)^(OU|CN)=[^,="%&|<>^!]+(,(OU|CN|DC)=[^,="%&|<>^!]+)*$`)
)

// CheckDomain confere o domínio e a unidade organizacional. Vazio serve: o domínio fica por conta do técnico.
func CheckDomain(domain, unit string) error {
	switch {
	case domain == "" && unit != "":
		return errors.New("diga o domínio, e não só a unidade organizacional")
	case domain == "":
		return nil
	case len(domain) > 253 || !domainName.MatchString(domain):
		return errors.New("escreva o domínio por extenso, em minúsculas (exemplo.local)")
	case unit != "" && (len([]rune(unit)) > 300 || !unitPath.MatchString(unit)):
		return errors.New("a unidade organizacional se escreve como no Active Directory: OU=Computadores,DC=exemplo,DC=local")
	}
	return nil
}

// JoinFileName: o nome do arquivo de cada computador.
func JoinFileName(computer string) string { return computer + ".txt" }

// JoinCommand é o que se roda, uma vez, num computador do domínio, com a conta de quem pode criar computadores nele. O /reuse aproveita a conta que já existe:
// o computador formatado costuma ter uma.
func JoinCommand(domain, unit, computer string) string {
	s := "djoin /provision /domain " + domain + " /machine " + computer
	if unit != "" {
		s += ` /machineou "` + unit + `"`
	}
	return s + " /reuse /savefile " + JoinFileName(computer)
}

// CheckJoinFile confere o arquivo que o djoin gravou: o formato, e se é deste computador.
func CheckJoinFile(data []byte, computer, domain string) error {
	if len(data) > MaxJoinFile {
		return errors.New("o arquivo do domínio é grande demais: não é o que o djoin grava")
	}
	text := string(data)
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) {
		u := make([]uint16, len(data)/2-1)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(data[2+2*i:])
		}
		text = string(utf16.Decode(u))
	}
	raw, err := base64.StdEncoding.DecodeString(strings.Trim(text, "\x00\r\n\t "))
	if err != nil || len(raw) < 200 {
		return errors.New("o arquivo do domínio não é o que o djoin grava (/savefile)")
	}
	// Dentro dele, os nomes estão em UTF-16. Sem diferenciar maiúsculas: o djoin as muda.
	names := upperUTF16(raw)
	if !bytes.Contains(names, append(utf16le(strings.ToUpper(computer))[2:], 0, 0)) { // com o fim do texto: PC-1 não é o PC-12
		return fmt.Errorf("o arquivo do domínio é de outro computador: rode o djoin com /machine %s", computer)
	}
	if domain != "" && !bytes.Contains(names, utf16le(strings.ToUpper(domain))[2:]) {
		return fmt.Errorf("o arquivo do domínio é de outro domínio: rode o djoin com /domain %s", domain)
	}
	return nil
}

// upperUTF16 põe em maiúsculas as letras sem acento de um texto UTF-16 no meio de outros dados.
func upperUTF16(b []byte) []byte {
	out := bytes.Clone(b)
	for i := 0; i+1 < len(out); i++ {
		if out[i] >= 'a' && out[i] <= 'z' && out[i+1] == 0 {
			out[i] -= 'a' - 'A'
		}
	}
	return out
}
