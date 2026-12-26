package msi_test

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/msi"
	"github.com/tasantiago/patchd/internal/msi/msitest"
)

var quando = time.Date(2026, 12, 25, 14, 30, 10, 0, time.UTC)

func resumo() msi.Summary {
	return msi.Summary{Title: "Instalação", Subject: "Exemplo", Author: "Equipe", Template: "x64;1046", Package: "{0A1B2C3D-0000-4000-8000-000000000001}", Schema: 200, At: quando}
}

func abre(t *testing.T, p msi.Package) *msitest.Package {
	t.Helper()
	var b bytes.Buffer
	if err := p.Write(&b); err != nil {
		t.Fatal(err)
	}
	l, err := msitest.Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// O que se escreve se lê de volta: os textos, os números, os vazios, a ordem das chaves e o gabinete.
func TestPacote(t *testing.T) {
	tabela := msi.Table{Name: "Arquivo", Columns: []msi.Column{{Name: "Chave", Type: msi.Text(72).Key()}, {Name: "Parte", Type: msi.Short.Key()}, {Name: "Nome", Type: msi.Shown(255).Null()}, {Name: "Tamanho", Type: msi.Long}, {Name: "Ordem", Type: msi.Short.Null()}},
		Rows: [][]any{{"zeta", 2, "Ação e coração", 1 << 30, -3}, {"alfa", 1, nil, 0, nil}, {"zeta", 1, "", -5, 32767}}}
	p := abre(t, msi.Package{Summary: resumo(), Tables: []msi.Table{tabela, {Name: "Vazia", Columns: tabela.Columns}}, Cabinets: map[string][]byte{"dados.cab": []byte("gabinete")}})
	if string(p.Streams["dados.cab"]) != "gabinete" || !strings.Contains(string(p.Streams["\x05SummaryInformation"]), "x64;1046\x00") {
		t.Errorf("fluxos: %q", p.Streams)
	}
	if l := p.Tables["Arquivo"]; len(l) != 3 || len(p.Tables["Vazia"]) != 0 || !slices.Equal(p.Columns["Arquivo"], []string{"Chave", "Parte", "Nome", "Tamanho", "Ordem"}) {
		t.Errorf("%v %v", l, p.Columns)
	}
	for _, c := range []struct {
		chave string
		parte int
		quer  []any
	}{{"zeta", 2, []any{"Ação e coração", 1 << 30, -3}}, {"alfa", 1, []any{nil, 0, nil}}, {"zeta", 1, []any{nil, -5, 32767}}} {
		r := p.Row("Arquivo", c.chave, c.parte)
		if got := []any{r["Nome"], r["Tamanho"], r["Ordem"]}; !slices.Equal(got, c.quer) {
			t.Errorf("%s/%d: %v", c.chave, c.parte, got)
		}
	}
}

func TestPacoteRecusa(t *testing.T) {
	coluna := []msi.Column{{Name: "A", Type: msi.Text(3).Key()}, {Name: "B", Type: msi.Short}}
	for nome, x := range map[string]msi.Table{
		"linha curta":         {Name: "T", Columns: coluna, Rows: [][]any{{"a"}}},
		"chave repetida":      {Name: "T", Columns: coluna, Rows: [][]any{{"a", 1}, {"a", 2}}},
		"texto grande demais": {Name: "T", Columns: coluna, Rows: [][]any{{"abcd", 1}}},
		"obrigatória vazia":   {Name: "T", Columns: coluna, Rows: [][]any{{"a", nil}}},
		"número grande":       {Name: "T", Columns: coluna, Rows: [][]any{{"a", 40000}}},
		"tipo trocado":        {Name: "T", Columns: coluna, Rows: [][]any{{"a", "1"}}},
		"outro alfabeto":      {Name: "T", Columns: coluna, Rows: [][]any{{"日", 1}}},
		"sem chave":           {Name: "T", Columns: coluna[1:], Rows: [][]any{{1}}},
	} {
		if err := (msi.Package{Summary: resumo(), Tables: []msi.Table{x}}).Write(&bytes.Buffer{}); err == nil {
			t.Errorf("%s: passou", nome)
		}
	}
}

// Os tamanhos em que o formato muda: o fluxo pequeno, o grande, a borda do setor, e a FAT que não cabe no cabeçalho (de 7 MB em diante).
func TestTamanhos(t *testing.T) {
	for _, n := range []int{0, 1, 63, 64, 65, 511, 512, 513, 4095, 4096, 4097, 1 << 20, 6_900_000, 7_200_000, 20 << 20} {
		dado := bytes.Repeat([]byte("0123456789abcdef-"), n/17+1)[:n]
		cabs := map[string][]byte{"a.cab": dado}
		for i := range n % 7 {
			cabs[fmt.Sprintf("x%d.cab", i)] = dado[:n/2]
		}
		p := abre(t, msi.Package{Summary: resumo(), Cabinets: cabs})
		for nome, quer := range cabs {
			if !bytes.Equal(p.Streams[nome], quer) {
				t.Errorf("%d bytes: %s voltou com %d", n, nome, len(p.Streams[nome]))
			}
		}
	}
}

// A árvore dos nomes continua válida com qualquer quantidade deles.
func TestMuitosFluxos(t *testing.T) {
	for n := range 40 {
		cabs := map[string][]byte{}
		for i := range n {
			cabs[strings.Repeat("a", i%13+1)+fmt.Sprint(i)] = []byte{byte(i)}
		}
		if p := abre(t, msi.Package{Summary: resumo(), Cabinets: cabs}); len(p.Streams) != n+3 {
			t.Errorf("%d fluxos: voltaram %d", n, len(p.Streams))
		}
	}
}

func TestGabinete(t *testing.T) {
	acaso := make([]byte, 100_000) // não diminui
	_, _ = rand.Read(acaso)
	texto := bytes.Repeat([]byte("o agente da equipe de TI "), 10_000)
	b, err := msi.Cabinet(quando, msi.File{Name: "agente", Data: acaso}, msi.File{Name: "vazio"}, msi.File{Name: "dados", Data: texto})
	if err != nil {
		t.Fatal(err)
	}
	nomes, l, err := msitest.Cabinet(b)
	if err != nil || !slices.Equal(nomes, []string{"agente", "vazio", "dados"}) || !bytes.Equal(l["agente"], acaso) || !bytes.Equal(l["dados"], texto) || len(l["vazio"]) != 0 {
		t.Fatalf("%v %v", nomes, err)
	}
	if len(b) > len(acaso)+len(texto)/10 {
		t.Errorf("%d bytes para %d", len(b), len(acaso)+len(texto))
	}
	if _, err := msi.Cabinet(quando); err == nil {
		t.Error("gabinete sem arquivos")
	}
}

func FuzzPacote(f *testing.F) {
	f.Add("Nome", "valor", 3, []byte("dado"))
	f.Fuzz(func(t *testing.T, chave, valor string, numero int, dado []byte) {
		p := msi.Package{Summary: resumo(), Tables: []msi.Table{{Name: "T", Columns: []msi.Column{{Name: "A", Type: msi.Text(0).Key()}, {Name: "B", Type: msi.Text(0).Null()}, {Name: "C", Type: msi.Long}}, Rows: [][]any{{chave, valor, numero}}}}, Cabinets: map[string][]byte{"d.cab": dado}}
		var b bytes.Buffer
		if p.Write(&b) != nil {
			return
		}
		l, err := msitest.Open(b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		r := l.Row("T", chave)
		if r == nil || r["B"] != any(valor) && valor != "" || r["C"] != any(numero) || !bytes.Equal(l.Streams["d.cab"], dado) {
			t.Errorf("%v", r)
		}
	})
}
