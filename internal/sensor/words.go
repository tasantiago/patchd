package sensor

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
)

// As palavras que o vigia do que inicia sozinho procura (startup_watch.go) são as dos ataques, e um executável com essa lista escrita dentro é o que
// um antivírus procura. Por isso elas não vão por extenso no agente: vão pelo começo do SHA-256 de cada uma, e o comentário, que não é compilado, diz
// qual é. O teste confere um com o outro.

type wordSet map[uint64]bool

func (s wordSet) has(word string) bool { return s[wordID(word)] }

func wordID(word string) uint64 {
	sum := sha256.Sum256([]byte(strings.ToLower(word)))
	return binary.BigEndian.Uint64(sum[:8])
}

// interpreters: programas que rodam o que vier nos argumentos. Deles, os argumentos interessam.
var interpreters = wordSet{
	0x86f51b17077aee2d: true, // powershell
	0x278a1a850e5ceadd: true, // pwsh
	0x04dc5b2136328a0d: true, // cmd
	0xb79856260b3cc9b3: true, // wscript
	0xe108a27588fdf1bf: true, // cscript
	0xf35dcb15cdb76305: true, // mshta
	0x29fdefe98feb6ccf: true, // rundll32
	0x6f03696084599877: true, // regsvr32
	0x8af7ad417f68997c: true, // msiexec
	0x89ec5da35b044ecb: true, // bitsadmin
	0xd26ad15735e38d00: true, // certutil
	0x427e4b79b1f0fc90: true, // curl
	0x570e342d0e4708da: true, // wget
	0x11a4a60b518bf249: true, // python
	0xc1cc69e61c0f1c7a: true, // python3
	0x713cd06717c4ee5e: true, // pythonw
	0xf0c929a9e723bc62: true, // perl
	0xb9138194ffe9e7c8: true, // ruby
	0x545ea538461003ef: true, // node
	0x89c4ec9f6b3f1086: true, // sh
	0x37d2b12d5d9abc2a: true, // bash
	0xa26e37654285af42: true, // zsh
	0xaf9d2c92ddc38ca7: true, // dash
	0x01e988680852a920: true, // osascript
	0xb77349bf1fa9b26d: true, // env
	0x38a0963a6364b09a: true, // java
	0xc710cdcd65471897: true, // javaw
}

// fetchWords: o comando busca algo na internet para rodar.
var fetchWords = wordSet{
	0xbb68081f43ae625a: true, // downloadstring
	0x39420750ba5a9756: true, // downloadstringasync
	0x8d6f40e97020332e: true, // downloadfile
	0x6699952c92285ff6: true, // downloadfileasync
	0x64523f7fb90d30e3: true, // downloaddata
	0x0940b8bb79eb81bf: true, // downloaddataasync
	0x606600d43009a3d7: true, // invoke-webrequest
	0x4f7131e25fc0def3: true, // invoke-restmethod
	0xe0adf2f374a4d06d: true, // start-bitstransfer
	0x3c659319ffe32012: true, // iwr
	0x346633c0ca7a7e03: true, // irm
	0x7bdc79a32a635567: true, // iex
	0x9902663a76d7a84d: true, // invoke-expression
	0xb1fed51b122f5409: true, // scrobj
	0xe3a99cdc7eb3e7a8: true, // javascript:
	0x434323c8804c2909: true, // vbscript:
	0x774e89170a08dd65: true, // urlcache
	0xb75623c67ec463cb: true, // /transfer
}

// addressWords: seguidas de um endereço, buscam e rodam o que há nele.
var addressWords = wordSet{
	0xf35dcb15cdb76305: true, // mshta
	0x836b0e5e03bcff0f: true, // /i:
}

// unwrapWords: o comando se desembrulha sozinho.
var unwrapWords = wordSet{
	0xcb9050410d3b62cb: true, // frombase64string
}
