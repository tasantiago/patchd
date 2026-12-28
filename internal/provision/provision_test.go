package provision

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestImagem(t *testing.T) {
	base := Image{Name: "Windows 11 Pro 25H2", OS: Windows, Kind: KindWindows, Active: true}
	base.Normalize()
	if base.Arch != "amd64" {
		t.Errorf("arquitetura: %q", base.Arch)
	}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string]struct {
		muda func(*Image)
		quer string
	}{
		"sem nome":        {func(i *Image) { i.Name = "" }, "preencha o nome"},
		"nome curto":      {func(i *Image) { i.Name = "W1" }, "no mínimo 3"},
		"nome longo":      {func(i *Image) { i.Name = strings.Repeat("é", 81) }, "no máximo 80"},
		"sistema":         {func(i *Image) { i.OS = "darwin" }, "Windows ou Linux"},
		"instalador":      {func(i *Image) { i.Kind = "x" }, "instalador da lista"},
		"outro sistema":   {func(i *Image) { i.Kind = KindUbuntu }, "não é do sistema"},
		"arquitetura":     {func(i *Image) { i.Arch = "mips" }, "arquitetura"},
		"impressão torta": {func(i *Image) { i.SHA256 = "abc" }, "SHA-256"},
	} {
		i := base
		c.muda(&i)
		if err := i.Validate(); err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	i := base
	i.Name, i.Kind, i.SHA256, i.Source = "  Imagem\tpadrão\n ", KindOther, strings.ToUpper(strings.Repeat("ab", 32))+"\n", `\\servidor.exemplo.local\imagens`
	i.Normalize()
	if err := i.Validate(); err != nil || i.Name != "Imagem padrão" || i.SHA256 != strings.Repeat("ab", 32) {
		t.Errorf("normalizada: %+v %v", i, err)
	}
}

func TestNomeDoComputador(t *testing.T) {
	for nome, quer := range map[string]bool{"PC-041200": true, "A": true, "": false, "-PC1": false, "PC1-": false, "PC 1": false, "PÇ1": false, "123456": false, "PC_1": false,
		"ABCDEFGHIJ12345": true, "ABCDEFGHIJ123456": false} {
		if err := CheckHostname(nome, Windows); (err == nil) != quer {
			t.Errorf("Windows %q: %v", nome, err)
		}
	}
	if err := CheckHostname(strings.Repeat("a", 63), Linux); err != nil {
		t.Error(err)
	}
	if CheckHostname(strings.Repeat("a", 64), Linux) == nil {
		t.Error("64 no Linux")
	}
}

func TestFicha(t *testing.T) {
	o := Order{Tombo: " 0041200 ", Serial: " ab  c123 ", Hostname: " PC-041200 ", Unit: "Protocolo\n", Reason: "disco\r\ntrocado"}
	o.Normalize()
	if o.Tombo != "41200" || o.Serial != "AB C123" || o.Hostname != "PC-041200" || o.Unit != "Protocolo" || o.Reason != "disco\ntrocado" {
		t.Errorf("normalizada: %+v", o)
	}
	if err := o.Validate(Windows); err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string]struct {
		muda func(*Order)
		quer string
	}{
		"nada":            {func(o *Order) { o.Tombo, o.Serial = "", "" }, "tombo ou o número de série"},
		"tombo com letra": {func(o *Order) { o.Tombo = "41A" }, "só tem números"},
		"série genérica":  {func(o *Order) { o.Serial = "To be filled by O.E.M." }, "texto de fábrica"},
		"sem o nome":      {func(o *Order) { o.Hostname = "" }, "preencha o nome"},
		"sem reconhecer":  {func(o *Order) { o.Serial, o.Hostname = "", "RECEPCAO" }, "precisa ter o tombo"},
		"sala longa":      {func(o *Order) { o.Room = strings.Repeat("a", 201) }, "a sala"},
	} {
		x := o
		c.muda(&x)
		x.Normalize()
		if err := x.Validate(Windows); err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	x := o
	x.Serial = ""
	if err := x.Validate(Windows); err != nil {
		t.Errorf("só o tombo, com ele no nome: %v", err)
	}
	x.Tombo, x.Serial, x.Hostname = "", "ABC123", "RECEPCAO"
	if err := x.Validate(Windows); err != nil {
		t.Errorf("só a série: %v", err)
	}
	for _, c := range []struct{ o, quer string }{{(Order{Hostname: "PC-1", Tombo: "1"}).Label(), "PC-1"}, {(Order{Tombo: "1"}).Label(), "tombo 1"}, {(Order{Serial: "X"}).Label(), "série X"}} {
		if c.o != c.quer {
			t.Errorf("%q, esperado %q", c.o, c.quer)
		}
	}
}

func TestEstados(t *testing.T) {
	for _, s := range States {
		if StateLabel(s) == "" || s == Prepared && StateLabel(s) == s {
			t.Errorf("%s sem nome para a tela", s)
		}
		if Open(s) == (s == Delivered || s == Canceled) {
			t.Errorf("%s: aberta %t", s, Open(s))
		}
	}
}

func TestSugereONome(t *testing.T) {
	bens := map[string]bool{"41200": true, "41201": true, "99": true, "123456": true, "7": true}
	tem := func(t string) bool { return bens[t] }
	for _, c := range []struct {
		parque []string
		tombo  string
		quer   string
	}{
		{[]string{"PC-041200", "pc-041201.exemplo.local", "NB-99"}, "555", "PC-000555"},
		{[]string{"PC-123456", "PC-000099"}, "41300", "PC-041300"},     // a largura vem de quem mostra os zeros
		{[]string{"PC41200", "PC41201"}, "7", "PC7"},                   // sem zeros à esquerda, não se inventa
		{[]string{"41200-SP", "41201-SP"}, "300", "300-SP"},            // o que vem depois também
		{[]string{"RECEPCAO", "PC-888888"}, "300", ""},                 // nenhum nome tem tombo conhecido
		{[]string{"PC-041200"}, "", ""},                                // sem tombo
		{[]string{"PC-041200"}, "12345678", "PC-12345678"},             // tombo maior que o costume
		{[]string{"AND7-041200", "AND7-041201"}, "555", "AND7-000555"}, // o andar no nome não é o tombo... mas 7 é um bem
	} {
		if got := SuggestName(c.tombo, c.parque, tem); got != c.quer {
			t.Errorf("%v, tombo %s: %q, esperado %q", c.parque, c.tombo, got, c.quer)
		}
	}
}

func TestReconheceAVolta(t *testing.T) {
	o := Order{Tombo: "41200", Serial: "ABC123", Hostname: "PC-041200"}
	semSerie := Order{Tombo: "41200", Hostname: "PC-041200"}
	soNome := Order{Serial: "ABC123", Hostname: "RECEPCAO"}
	for _, c := range []struct {
		nome        string
		o           Order
		serie, host string
		quer        bool
	}{
		{"pela série, com o nome provisório", o, "abc123", "WIN-7H2K9QX1P3L", true},
		{"outra série, mesmo nome", o, "XYZ999", "PC-041200", false},
		{"série genérica, pelo tombo no nome", o, "Default string", "PC-041200.exemplo.local", true},
		{"série genérica, nome provisório", o, "", "DESKTOP-041200A", false},
		{"ficha sem série", semSerie, "ABC123", "pc-041200", true},
		{"ficha sem série, outro tombo", semSerie, "ABC123", "PC-041201", false},
		{"só o nome", soNome, "To be filled by O.E.M.", "recepcao", true},
		{"nada", soNome, "", "", false},
	} {
		if got := c.o.Recognizes(c.serie, c.host); got != c.quer {
			t.Errorf("%s: %t", c.nome, got)
		}
	}
}

func TestRoteiro(t *testing.T) {
	l, err := ParseSteps(" - Avisar \r\n\n* Avisar\n• Windows : pôr no domínio\nLinux: realm\nVer: o crachá\nwindows:")
	if err != nil || !slices.Equal(l, []string{"Avisar", "Windows : pôr no domínio", "Linux: realm", "Ver: o crachá", "windows:"}) {
		t.Fatalf("%q %v", l, err)
	}
	if g := StepsFor(l, Windows); !slices.Equal(g, []string{"Avisar", "pôr no domínio", "Ver: o crachá"}) {
		t.Errorf("Windows: %q", g)
	}
	if g := StepsFor(l, Linux); !slices.Equal(g, []string{"Avisar", "realm", "Ver: o crachá"}) {
		t.Errorf("Linux: %q", g)
	}
	o := Order{Steps: []Tick{{Step: "Avisar"}}}
	if g := o.Missing(StepsFor(l, Linux)); !slices.Equal(g, []string{"realm", "Ver: o crachá"}) {
		t.Errorf("faltam: %q", g)
	}
	// O que a pessoa escreveu num campo não vira outro campo.
	if g := FillTerms("{pessoa} {tombo} {serie}", map[string]string{"pessoa": "{tombo}", "tombo": "41200"}); g != "{tombo} 41200 ________________" {
		t.Errorf("termo: %q", g)
	}
}

func TestTempos(t *testing.T) {
	z := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	em := func(h int) *time.Time { x := z.Add(time.Duration(h) * time.Hour); return &x }
	l := []Order{
		{State: Delivered, CreatedAt: z, AuthorizedAt: em(1), InstalledAt: em(3), ClosedAt: em(10)},
		{State: Delivered, CreatedAt: z, AuthorizedAt: em(3), InstalledAt: em(7), ClosedAt: em(8)},
		{State: Delivered, CreatedAt: z, InstalledAt: em(1), ClosedAt: em(400)},                  // sem autorização
		{State: Delivered, CreatedAt: z.Add(-900 * time.Hour), ClosedAt: em(-1)},                 // de antes do período
		{State: Canceled, CreatedAt: z, ClosedAt: em(1)}, {State: Installed, InstalledAt: em(1)}, // não chegaram ao fim
	}
	if g := PaceOf(l, z); g != (Pace{Delivered: 3, Approve: 2 * time.Hour, Install: 3 * time.Hour, Deliver: 7 * time.Hour, Total: 10 * time.Hour}) {
		t.Errorf("tempos: %+v", g)
	}
	if g := PaceOf(nil, z); g != (Pace{}) {
		t.Errorf("nenhum: %+v", g)
	}
}
