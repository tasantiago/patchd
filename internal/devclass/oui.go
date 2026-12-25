// Package devclass dá um palpite do que é um endereço da rede (Windows, Linux, Mac,
// impressora, access point, switch, câmera...) a partir do que se sabe dele: o fabricante pelo
// MAC, as portas que atendem e, com o agente novo, o cumprimento dos serviços (SSH, telnet,
// título da página web), o que anuncia no mDNS e o nome NetBIOS (docs/vizinhos.md). É palpite:
// cada resultado leva os motivos.
package devclass

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

// A tabela de fabricantes (MA-L do IEEE), gerada por ./gerar a partir do registro público.
//
//go:embed oui.tsv.gz
var ouiGz []byte

var (
	ouiOnce sync.Once
	ouiMap  map[string]string
)

func ouiTable() map[string]string {
	ouiOnce.Do(func() {
		ouiMap = make(map[string]string, 36000)
		zr, err := gzip.NewReader(bytes.NewReader(ouiGz))
		if err != nil {
			return
		}
		sc := bufio.NewScanner(zr)
		for sc.Scan() {
			if k, v, ok := strings.Cut(sc.Text(), "\t"); ok {
				ouiMap[k] = v
			}
		}
	})
	return ouiMap
}

// macSeparators sai do MAC. Um só para todas as chamadas: montá-lo custa mais que usá-lo, e as telas da rede passam por milhares de vizinhos.
var macSeparators = strings.NewReplacer(":", "", "-", "", ".", "")

// Prefix: os 6 hexadecimais do fabricante (maiúsculas), ou "" se o MAC não for válido.
func Prefix(mac string) string {
	h := strings.ToUpper(macSeparators.Replace(strings.TrimSpace(mac)))
	if len(h) != 12 {
		return ""
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'A' || c > 'F') {
			return ""
		}
	}
	return h[:6]
}

// Vendor: o fabricante do MAC pelo registro do IEEE ("" desconhecido ou MAC aleatório).
func Vendor(mac string) string {
	p := Prefix(mac)
	if p == "" {
		return ""
	}
	return ouiTable()[p]
}

// Randomized: o MAC é "administrado localmente" (o bit 0x02 do primeiro byte): não é de
// fábrica. Celulares, tablets e notebooks com a privacidade do Wi-Fi ligada usam um assim;
// máquinas virtuais e contêineres também.
func Randomized(mac string) bool {
	p := Prefix(mac)
	if p == "" {
		return false
	}
	b := hexVal(p[0])<<4 | hexVal(p[1])
	return b&0x02 != 0 && b&0x01 == 0
}

func hexVal(c byte) byte {
	if c >= 'A' {
		return c - 'A' + 10
	}
	return c - '0'
}
