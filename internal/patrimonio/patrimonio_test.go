package patrimonio

import (
	"slices"
	"strings"
	"testing"
)

// Os dados são fictícios; o formato é o do sistema de patrimônio.
const exemplo = "DEPREDIO,DESALA,UO,TOMBO,DEBEM,DESUBGRUPOBEM\n" +
	"FORUM EXEMPLO,SALA 101 - CARTORIO,UOX,106259,WORKSTATION EXEMPLO 64GB,COMPUTADOR\n" +
	"FORUM EXEMPLO,\"SALA 102, ANEXO\",UOX,077001,DESKTOP EXEMPLO,COMPUTADOR\n" +
	"FORUM EXEMPLO,SALA 103,UOX,,MONITOR SEM TOMBO,MONITOR\n" +
	"FORUM EXEMPLO,SALA 104,UOX,10A2,TOMBO ERRADO,COMPUTADOR\n" +
	"\n" +
	"ANEXO EXEMPLO,  SALA   201  ,UOY,106259,WORKSTATION EXEMPLO 64GB,COMPUTADOR\n"

func TestParse(t *testing.T) {
	r, err := Parse(strings.NewReader(exemplo))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Items) != 2 || r.Skipped != 2 || r.Duplicates != 1 || r.Separator != ',' || r.Converted {
		t.Fatalf("resultado: %+v", r)
	}
	if !slices.Equal(r.SkippedAt, []int{4, 5}) {
		t.Errorf("linhas puladas: %v", r.SkippedAt)
	}
	// Repetido: vale a última linha; espaços repetidos viram um.
	if r.Items[0] != (Item{Tombo: "106259", Building: "ANEXO EXEMPLO", Room: "SALA 201", Unit: "UOY",
		Description: "WORKSTATION EXEMPLO 64GB", Subgroup: "COMPUTADOR"}) {
		t.Errorf("repetido: %+v", r.Items[0])
	}
	// Zeros à esquerda saem; a vírgula entre aspas fica no campo.
	if r.Items[1].Tombo != "77001" || r.Items[1].Room != "SALA 102, ANEXO" {
		t.Errorf("zeros e aspas: %+v", r.Items[1])
	}
}

func TestParseFormatosDoExcel(t *testing.T) {
	// Ponto e vírgula, colunas em outra ordem, cabeçalho em minúsculas, BOM e Windows-1252.
	cp := "tombo;depredio;desala\r\n123;F\xd3RUM;ADMINISTRA\xc7\xc3O\r\n"
	r, err := Parse(strings.NewReader(cp))
	if err != nil {
		t.Fatal(err)
	}
	if r.Separator != ';' || !r.Converted || len(r.Items) != 1 || r.Items[0] != (Item{Tombo: "123", Building: "FÓRUM", Room: "ADMINISTRAÇÃO"}) {
		t.Fatalf("Excel: %+v", r)
	}
	u, err := Parse(strings.NewReader("\xef\xbb\xbfTOMBO,DESALA\n7,SALÃO\n"))
	if err != nil || u.Converted || len(u.Items) != 1 || u.Items[0].Room != "SALÃO" {
		t.Fatalf("UTF-8 com BOM: %+v %v", u, err)
	}
}

func TestParseRecusa(t *testing.T) {
	for nome, in := range map[string]string{
		"sem tombo no cabeçalho": "DEPREDIO,DESALA\nA,B\n",
		"vazio":                  "",
	} {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	if _, err := Parse(strings.NewReader("TOMBO\n" + strings.Repeat("x", MaxBytes))); err == nil || !strings.Contains(err.Error(), "MB") {
		t.Errorf("grande demais: %v", err)
	}
}

func TestTombosEMatch(t *testing.T) {
	casos := map[string][]string{
		"EQ077001":    {"77001"},
		"EQ101002":    {"101002"},
		"101002-NB":   {"101002"},
		"NB-101002-2": {"101002", "2"},
		"SRV0000":     nil,
		"desktop-abc": nil,
		"PC112345":    {"112345"},
	}
	for host, want := range casos {
		if got := Tombos(host); !slices.Equal(got, want) {
			t.Errorf("Tombos(%q) = %v, esperava %v", host, got, want)
		}
	}
	bens := map[string]string{"77001": "sala A", "1234": "sala B", "2": "sala C"}
	if v, ok := Match("EQ077001", bens); !ok || v != "sala A" {
		t.Errorf("EQ077001: %q %t", v, ok)
	}
	// O tombo é a sequência inteira: 1234 não liga PC112345.
	if v, ok := Match("PC112345", bens); ok {
		t.Errorf("PC112345 casou com %q", v)
	}
	// A primeira sequência que for um tombo.
	if v, ok := Match("NB-999999-2", bens); !ok || v != "sala C" {
		t.Errorf("NB-999999-2: %q %t", v, ok)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{" 00123 ": "123", "0": "", "12a": "", "": "", strings.Repeat("9", 21): ""} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, esperava %q", in, got, want)
		}
	}
}

// Os nomes automáticos do Windows (DESKTOP- e LAPTOP- com 7 ou 8 caracteres aleatórios, WIN-
// com 11) têm dígitos soltos ao acaso: "DESKTOP-4F7G2H1" ligava ao tombo 4 e levava a máquina
// para o prédio daquele bem (campanhas por prédio, ranking do Shield). Esses nomes não ligam.
func TestNomeAutomaticoDoWindowsNaoLiga(t *testing.T) {
	bens := map[string]string{"4": "sala do bem 4", "7": "sala do bem 7", "1234567": "sala grande", "77001": "sala A"}
	for _, host := range []string{"DESKTOP-4F7G2H1", "desktop-1234567", "LAPTOP-7K2M9Q1A", "WIN-4AB7CD2EF1G"} {
		if v, ok := Match(host, bens); ok {
			t.Errorf("%s ligado a %q", host, v)
		}
	}
	for host, want := range map[string]string{"EQ077001": "sala A", "DESKTOP77001": "sala A", "PC-DESKTOP-77001": "sala A"} {
		if v, ok := Match(host, bens); !ok || v != want {
			t.Errorf("%s: %q %v, queria %q", host, v, ok, want)
		}
	}
}

// O macOS chama o computador de "<Nome>-MacBook-Pro" e, com o nome repetido na rede, põe "-2",
// "-3" (Bonjour): "Anas-MacBook-Pro-2" ligava ao tombo 2. O sufixo curto do modelo não liga; o
// nome da instituição com o tombo depois do modelo continua ligando.
func TestNomeAutomaticoDoMacNaoLiga(t *testing.T) {
	bens := map[string]string{"2": "sala do bem 2", "12": "sala do bem 12", "77001": "sala A"}
	for _, host := range []string{"Anas-MacBook-Pro-2", "MacBook-Air-12", "iMac-2", "Mac-mini-2.local", "Mac-Studio-12"} {
		if v, ok := Match(host, bens); ok {
			t.Errorf("%s ligado a %q", host, v)
		}
	}
	for _, host := range []string{"MACBOOK-PRO-77001", "NB77001-MacBook-Pro", "EQ77001-MacBook-Pro-2"} {
		if v, ok := Match(host, bens); !ok || v != "sala A" {
			t.Errorf("%s: %q %v", host, v, ok)
		}
	}
}
