package inuse

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// marcaDoOffice monta um "~$" como o Office grava: n é 53 no Word e 54 no Excel e no PowerPoint.
func marcaDoOffice(nome string, n int) []byte {
	r := []rune(nome)
	b := append([]byte{byte(len(r))}, []byte(strings.Repeat(" ", n))...)
	for i, c := range r {
		b[1+i] = byte(c)
	}
	u := utf16.Encode(r)
	larga := make([]uint16, n+1)
	larga[0] = uint16(len(u))
	for i := range n {
		larga[1+i] = ' '
		if i < len(u) {
			larga[1+i] = u[i]
		}
	}
	for _, c := range larga {
		b = append(b, byte(c), byte(c>>8))
	}
	return b
}

func TestMarcaDoOffice(t *testing.T) {
	word, excel := marcaDoOffice("Ana de Souza", 53), marcaDoOffice("João Conceição", 54)
	if len(word) != 162 || len(excel) != 165 {
		t.Fatalf("os tamanhos do Office: %d e %d", len(word), len(excel))
	}
	comprido := strings.Repeat("a", 53)
	for quer, b := range map[string][]byte{"Ana de Souza": word, "João Conceição": excel, comprido: marcaDoOffice(comprido, 53), "José": append([]byte{4}, "Jos\xe9        "...)} {
		if got := parseOffice(b); got != quer {
			t.Errorf("%q, era %q", got, quer)
		}
	}
	for nome, b := range map[string][]byte{"vazia": nil, "zeros": make([]byte, 162), "curta": {9, 'a'}, "lixo": []byte(strings.Repeat("\x01\x02", 81)), "só espaços": marcaDoOffice("   ", 53)} {
		if got := parseOffice(b); got != "" {
			t.Errorf("%s: %q", nome, got)
		}
	}
	for nome, quer := range map[string]string{"Relatório.docx": "~$Relatório.docx|~$latório.docx|~$elatório.docx", "a.xlsx": "~$a.xlsx|~$xlsx|~$.xlsx", "ab": "~$ab"} {
		if got := strings.Join(officeMarks(nome), "|"); got != quer {
			t.Errorf("%s: %s, era %s", nome, got, quer)
		}
	}
}

func TestMarcaDoLibreOffice(t *testing.T) {
	for v, quer := range map[string]Mark{
		`Ana Souza,EXEMPLO/ana.souza,PC-0142,23.12.2026 09:12,file:///C:/Users/ana/AppData/Roaming/LibreOffice/4;`: {Name: "Ana Souza", Account: `EXEMPLO\ana.souza`, Host: "PC-0142", At: time.Date(2026, 12, 23, 9, 12, 0, 0, time.Local)},
		`,ana,maquina,23.12.2026 09:12,file:///home/ana/.config/libreoffice/4;`:                                    {Account: "ana", Host: "maquina", At: time.Date(2026, 12, 23, 9, 12, 0, 0, time.Local)},
		`Souza\, Ana,ana,m,ontem,x;`: {Name: "Souza, Ana", Account: "ana", Host: "m"},
	} {
		if got, ok := parseLibre([]byte(v)); !ok || got != quer {
			t.Errorf("%s: %+v %v", v, got, ok)
		}
	}
	for _, v := range []string{"", ";", ",,,,;", "a,b", "\x00\x01,\x02,,,;"} {
		if got, ok := parseLibre([]byte(v)); ok {
			t.Errorf("%q: %+v", v, got)
		}
	}
	for v, quer := range map[string]Mark{"Ana Souza (EXEMPLO\\ana)": {Name: "Ana Souza", Account: `EXEMPLO\ana`}, "Ana": {Name: "Ana"}, "ana": {Account: "ana"}, "": {}} {
		if got := quer.Who(); got != v {
			t.Errorf("%q, era %q", got, v)
		}
	}
	if !sameUser(`EXEMPLO\Ana`, "ana") || sameUser("", "") || sameUser("ana", "bia") || sameUser(`EXEMPLO\`, "") {
		t.Error("a mesma pessoa")
	}
}

func FuzzMarcas(f *testing.F) {
	f.Add(marcaDoOffice("Ana", 53))
	f.Add([]byte(`Ana,EXEMPLO/ana,PC,23.12.2026 09:12,file:///x;`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > maxMark {
			return
		}
		m, _ := parseLibre(b)
		for _, s := range []string{parseOffice(b), m.Name, m.Account, m.Host} {
			if strings.ContainsAny(s, "\x00\n\r\t") || len([]rune(s)) > 82 {
				t.Errorf("%q", s)
			}
		}
	})
}

func grava(t *testing.T, dir, nome string, b []byte) string {
	t.Helper()
	p := filepath.Join(dir, nome)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestQuemEstaComOArquivo(t *testing.T) {
	dir := t.TempDir()
	eu, _, _ := strings.Cut(account(), "@")
	host, _ := os.Hostname()
	livre := grava(t, dir, "livre.docx", []byte("x"))
	planilha := grava(t, dir, "Plantão.xlsx", []byte("x"))
	grava(t, dir, "~$Plantão.xlsx", marcaDoOffice("Ana de Souza", 54))
	texto := grava(t, dir, "Relatório.docx", []byte("x"))
	grava(t, dir, "~$latório.docx", marcaDoOffice("Bia", 53))
	libre := grava(t, dir, "Ata.odt", []byte("x"))
	grava(t, dir, ".~lock.Ata.odt#", []byte("Caio Lima,EXEMPLO/caio.lima,PC-9,23.12.2026 09:12,file:///x;"))
	meu := grava(t, dir, "Meu.ods", []byte("x"))
	grava(t, dir, ".~lock.Meu.ods#", []byte(","+strings.ReplaceAll(eu, `\`, "/")+","+host+",23.12.2026 09:12,file:///x;"))
	l := Look(t.Context(), []string{livre, planilha, texto, libre, meu, filepath.Join(dir, "sumiu.docx"), dir})
	var got []string
	for _, f := range l {
		s := filepath.Base(f.Path)
		if f.Mark != nil {
			s += "=" + f.Mark.Name + "/" + map[bool]string{true: "eu"}[f.Mark.Mine]
			if f.Mark.At.IsZero() {
				t.Errorf("%s: sem a hora", s)
			}
		}
		if f.Gone {
			s += "!"
		}
		if f.Silent || f.Denied || f.Locked || f.Web || f.ReadOnly {
			t.Errorf("%+v", f)
		}
		got = append(got, s)
	}
	quer := []string{"livre.docx", "Plantão.xlsx=Ana de Souza/", "Relatório.docx=Bia/", "Ata.odt=Caio Lima/", "Meu.ods=/eu", "sumiu.docx!", filepath.Base(dir) + "!"}
	if runtime.GOOS == "windows" { // a marca é desta conta; mas o que um administrador cria pode ser "dos administradores"
		got[1], got[2] = strings.TrimSuffix(got[1], "eu"), strings.TrimSuffix(got[2], "eu")
	}
	if !slices.Equal(got, quer) {
		t.Errorf("%q\nera %q", got, quer)
	}
	// O que não deu para conferir não vira "livre", nem "sumiu".
	mudo := filepath.Join(dir, strings.Repeat("n", 300)+".docx")
	if runtime.GOOS == "windows" {
		mudo = `\\patchd-nao-existe.invalid\setor\a.docx`
	}
	if f := Look(t.Context(), []string{mudo})[0]; !f.Silent || f.Gone {
		t.Errorf("sem resposta: %+v", f)
	}
	if len(Look(t.Context(), slices.Repeat([]string{livre}, 40))) != maxFiles || len(Look(t.Context(), nil)) != 0 {
		t.Error("o limite")
	}
	morto, cancela := context.WithCancel(t.Context())
	cancela()
	for _, f := range Look(morto, []string{livre}) {
		if f.Path != livre {
			t.Errorf("sem tempo: %+v", f)
		}
	}
}
