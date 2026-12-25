package coverage

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var agora = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// resumo: os itens numa linha cada, para comparar.
func resumo(p Parsed) string {
	var b strings.Builder
	for _, i := range p.Items {
		fmt.Fprintf(&b, "%s|%s|%s|%s", i.Name, i.Serial, i.Tombo, i.System)
		if i.LastUsed != nil {
			b.WriteString("|" + i.LastUsed.Format("2006-01-02"))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// O que o AD, o Excel, o ITSM e o patrimônio exportam, e a lista escrita à mão.
func TestParse(t *testing.T) {
	for nome, c := range map[string]struct {
		texto            string
		quer             string
		fora, desab, rep int
	}{
		"um por linha": {"LAB-01\r\nlab-02.exemplo.local\n\nEXEMPLO\\LAB-03$\n  \"LAB-04\"  \nLAB-01\n--\nlocalhost\n", "LAB-01|||\nlab-02|||\nLAB-03|||\nLAB-04|||\n", 2, 0, 1},
		"o Export-Csv do AD": {"#TYPE Selected.Microsoft.ActiveDirectory.Management.ADComputer\r\n\"Name\",\"Enabled\",\"OperatingSystem\",\"LastLogonDate\"\r\n" +
			"\"EQ077001\",\"True\",\"Windows 11 Pro\",\"23/12/2026 08:14:55\"\r\n\"EQ077002\",\"False\",\"Windows 10 Pro\",\"01/02/2024 10:00:00\"\r\n\"EQ077003\",\"True\",\"\",\"\"\r\n",
			"EQ077001|||Windows 11 Pro|2026-12-23\nEQ077003|||\n", 0, 1, 0},
		"o AD num Windows em inglês":          {"Name,LastLogonDate\nPC-1,12/23/2026 8:14:55 AM\nPC-2,2/1/2026 1:00:00 PM\n", "PC-1||||2026-12-23\nPC-2||||2026-02-01\n", 0, 0, 0},
		"o carimbo cru do AD":                 {"cn;lastLogonTimestamp\nPC-1;134114400000000000\nPC-2;0\nPC-3;5\n", "PC-1||||2025-12-29\nPC-2|||\nPC-3|||\n", 0, 0, 0},
		"o Excel em português":                {"Nome;Computador;Último logon;Nº de Série\nAna Souza;NOTE-07;02/12/2026;PF-3X9 K2\nRui Lima;NOTE-08;;To be filled by O.E.M.\n", "NOTE-07|PF3X9K2|||2026-12-02\nNOTE-08|||\n", 0, 0, 0},
		"as células copiadas":                 {"Hostname\tSistema Operacional\nMAC-01\tmacOS 26\nMAC-02\tmacOS 26\n", "MAC-01|||macOS 26\nMAC-02|||macOS 26\n", 0, 0, 0},
		"sem cabeçalho, duas colunas":         {"PC-1\tWindows\nPC-2\tWindows\n", "PC-1|||\nPC-2|||\n", 0, 0, 0},
		"só o patrimônio":                     {"TOMBO;DEBEM\n077001;MICROCOMPUTADOR\n77001;MICROCOMPUTADOR\nabc;x\n", "||77001|\n", 1, 0, 1},
		"o PowerShell em UTF-16":              {"\xff\xfeN\x00a\x00m\x00e\x00\n\x00P\x00C\x001\x00\n\x00", "PC1|||\n", 0, 0, 0},
		"o Windows-1252":                      {"Nome da M\xe1quina;Usu\xe1rio\nPC-1;Jo\xe3o\n", "PC-1|||\n", 0, 0, 0},
		"o repetido fica com o uso mais novo": {"Name,LastLogonDate\nPC-1,2026-01-10\npc-1,2026-12-01\nPC-1,2025-01-01\n", "pc-1||||2026-12-01\n", 0, 0, 2},
	} {
		p, err := Parse(strings.NewReader(c.texto), agora)
		if err != nil {
			t.Errorf("%s: %v", nome, err)
			continue
		}
		if got := resumo(p); got != c.quer || p.Skipped != c.fora || p.Disabled != c.desab || p.Duplicates != c.rep {
			t.Errorf("%s: fora %d, desabilitados %d, repetidos %d\n%s", nome, p.Skipped, p.Disabled, p.Duplicates, got)
		}
	}
}

func TestParseRecusa(t *testing.T) {
	for nome, c := range map[string]struct{ texto, quer string }{
		"vazia":                 {" \r\n\t\n", "a lista está vazia"},
		"sem nome de coluna":    {"Pessoa;Setor\nAna Souza;Financeiro\nRui Lima;Compras\n", ErrNoColumn.Error()},
		"pessoas de um nome só": {"Pessoa;Setor\nAna;Compras\nRui;Compras\n", ErrNoColumn.Error()},
		"só o sistema":          {"Sistema;Setor\nWindows 11;Compras\n", ErrNoColumn.Error()},
		"nenhuma linha serve":   {"Computador\n--\n...\n", "nenhuma linha da lista"},
		"grande demais":         {strings.Repeat("x", MaxBytes+1), "a lista passa de 4 MB"},
		"computadores demais": {func() string {
			var b strings.Builder
			for i := range MaxItems + 1 {
				fmt.Fprintf(&b, "PC%d\n", i)
			}
			return b.String()
		}(), "a lista passa de 20000 computadores"},
	} {
		if _, err := Parse(strings.NewReader(c.texto), agora); err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	if _, err := Parse(quebrado{}, agora); err == nil {
		t.Error("a leitura que falha")
	}
	// As colunas usadas voltam para a tela, como estão no arquivo.
	p, err := Parse(strings.NewReader("Nome;Computador;Último logon\nAna;PC-1;01/12/2026\n"), agora)
	if err != nil || strings.Join(p.Columns, ",") != "Computador,Último logon" {
		t.Errorf("colunas: %q %v", p.Columns, err)
	}
}

type quebrado struct{}

func (quebrado) Read([]byte) (int, error) { return 0, errors.New("sem disco") }

func TestShortName(t *testing.T) {
	for in, quer := range map[string]string{"PC01": "PC01", " pc01.exemplo.local. ": "pc01", `EXEMPLO\PC01$`: "PC01", "LocalHost": "", "...": "", "$": "", "MacBook de Ana": "MacBook de Ana",
		"a\nb": "a b", strings.Repeat("ç", 80): strings.Repeat("ç", 32)} {
		if got := ShortName(in); got != quer {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// Para qualquer arquivo: nada de pânico, e cada item tem com que ser achado, numa linha, em UTF-8 válido e sem repetir.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"PC-1\nPC-2", "Name,LastLogonDate\nPC-1,12/23/2026 8:14:55 AM\n", "\xff\xfeN\x00", "Nome;Computador\nAna;\"PC\"\"1\"\n", "TOMBO\n077001\n", "#TYPE x\nName\nA\n", "\x00;\x00\t"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := Parse(strings.NewReader(string(data)), agora)
		if err != nil {
			return
		}
		vistos := map[string]bool{}
		for _, i := range p.Items {
			k := strings.ToLower(i.Name) + "|" + i.Serial + "|" + i.Tombo
			if k == "||" || vistos[k] {
				t.Fatalf("item vazio ou repetido: %+v", i)
			}
			vistos[k] = true
			for _, v := range []string{i.Name, i.Serial, i.Tombo, i.System} {
				if !utf8.ValidString(v) || strings.ContainsAny(v, "\r\n\t\x00") || len(v) > 100 {
					t.Fatalf("campo fora do formato: %q", v)
				}
			}
			if i.LastUsed != nil && (i.LastUsed.Year() < 2000 || i.LastUsed.After(agora.Add(48*time.Hour))) {
				t.Fatalf("data impossível: %v", i.LastUsed)
			}
			if i.Label() == "" {
				t.Fatal("sem nome para a tela")
			}
		}
	})
}
