// Command gerar monta a tabela de fabricantes (internal/devclass/oui.tsv.gz) a partir do
// registro público do IEEE (MA-L, o oui.txt de https://standards-oui.ieee.org/oui/oui.txt):
//
//	go run ./internal/devclass/gerar -in oui.txt -out internal/devclass/oui.tsv.gz
//
// Fica só o prefixo (6 hexadecimais) e o nome do fabricante, encurtado (sem "Co., Ltd",
// "Inc." e afins). A tabela vai embutida no servidor: nada é consultado fora na hora.
package main

import (
	"bufio"
	"compress/gzip"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	line   = regexp.MustCompile(`^([0-9A-F]{6})\s+\(base 16\)\s+(.+)$`)
	suffix = regexp.MustCompile(`(?i)[\s,.]+(co\.?,?\s*ltd\.?|co\.?|ltd\.?|limited|inc\.?|incorporated|corp\.?|corporation|llc|l\.l\.c\.|gmbh|s\.?a\.?|s\.?p\.?a\.?|ag|b\.?v\.?|pte|pty|plc|oy|ab|as|a/s|kg|sas|srl|s\.r\.l\.|ltda\.?|e\.?k\.?)$`)
	spaces = regexp.MustCompile(`\s+`)
)

// clean encurta o nome: tira os sufixos de empresa (repetidos), aspas e espaços sobrando.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '\t' {
			return ' '
		}
		return r
	}, s)
	s = spaces.ReplaceAllString(strings.TrimSpace(s), " ")
	for i := 0; i < 4; i++ {
		t := strings.TrimRight(suffix.ReplaceAllString(s, ""), " ,.")
		if t == s || t == "" {
			break
		}
		s = t
	}
	if utf8.RuneCountInString(s) > 48 {
		s = string([]rune(s)[:48])
	}
	return strings.TrimSpace(s)
}

func main() {
	in := flag.String("in", "oui.txt", "o oui.txt do IEEE")
	out := flag.String("out", "internal/devclass/oui.tsv.gz", "a tabela gerada")
	flag.Parse()
	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	seen := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if m := line.FindStringSubmatch(strings.TrimRight(sc.Text(), "\r")); m != nil {
			if n := clean(m[2]); n != "" {
				seen[m[1]] = n
			}
		}
	}
	if err := sc.Err(); err != nil || len(seen) < 10000 {
		fmt.Fprintf(os.Stderr, "registro incompleto (%d prefixos): %v\n", len(seen), err)
		os.Exit(1)
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	zw, _ := gzip.NewWriterLevel(o, gzip.BestCompression)
	w := bufio.NewWriter(zw)
	for _, k := range keys {
		fmt.Fprintf(w, "%s\t%s\n", k, seen[k])
	}
	if err := w.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := zw.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := o.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%d fabricantes em %s\n", len(keys), *out)
}
