package provision

import (
	"net/netip"
	"strings"
	"testing"
)

func TestSequencia(t *testing.T) {
	img := Image{ID: 4, Kind: KindWindows, Arch: "amd64", Answer: Answer{Own: true}}
	boa := func() Sequence { return Sequence{Name: " Windows  11 ", ImageID: 4, File: "win11/padrao.wim"} }
	s := boa()
	if s.Normalize(); s.Name != "Windows 11" || s.File != `win11\padrao.wim` || s.Validate(img) != nil {
		t.Errorf("a boa: %+v %v", s, s.Validate(img))
	}
	for nome, muda := range map[string]func(*Sequence, *Image){
		"sem nome":            func(s *Sequence, _ *Image) { s.Name = "" },
		"outra imagem":        func(_ *Sequence, i *Image) { i.ID = 5 },
		"sem imagem":          func(s *Sequence, i *Image) { s.ImageID, i.ID = 0, 0 },
		"imagem da Microsoft": func(_ *Sequence, i *Image) { i.Answer.Own = false },
		"Linux":               func(_ *Sequence, i *Image) { i.Kind = KindUbuntu },
		"ARM":                 func(_ *Sequence, i *Image) { i.Arch = "arm64" },
		"sobe de pasta":       func(s *Sequence, _ *Image) { s.File = `a\..\b.wim` },
		"unidade":             func(s *Sequence, _ *Image) { s.File = `C:\b.wim` },
		"aspas":               func(s *Sequence, _ *Image) { s.File = `a"b.wim` },
		"variável":            func(s *Sequence, _ *Image) { s.File = `%TEMP%.wim` },
		"comando":             func(s *Sequence, _ *Image) { s.File = `a&b.wim` },
		"não é .wim":          func(s *Sequence, _ *Image) { s.File = `a.esd` },
	} {
		s, i := boa(), img
		s.Normalize()
		if muda(&s, &i); s.Validate(i) == nil {
			t.Errorf("%s: passou", nome)
		}
	}
}

func TestPastaDeImagens(t *testing.T) {
	for caminho, ok := range map[string]bool{`\\servidor.exemplo.local\imagens`: true, `\\192.0.2.10\imagens$\win`: true, `\\s\i\`: true, `C:\imagens`: false, `\\servidor`: false, `\\s\i\..\c`: false, `\\s\i & calc`: false, `\\s\"i"`: false, `\\s\%x%`: false} {
		s := Share{Name: "Sede", Path: caminho, User: `EXEMPLO\leitura`}
		if s.Normalize(); (s.Validate() == nil) != ok {
			t.Errorf("%s: %v", caminho, s.Validate())
		}
	}
	for conta, ok := range map[string]bool{`EXEMPLO\leitura.imagens`: true, "leitura@exemplo.local": true, "leitura": false, `EXEMPLO\a b`: false, `EXEMPLO\a" /x`: false, "": false} {
		if err := (Share{Name: "Sede", Path: `\\s\i`, User: conta}).Validate(); (err == nil) != ok {
			t.Errorf("%s: %v", conta, err)
		}
	}
	for senha, ok := range map[string]bool{`a "b" %c% $d ç`: true, "": false, "a\nb": false, strings.Repeat("a", 257): false} {
		if (CheckSharePassword(senha) == nil) != ok {
			t.Errorf("senha %q", senha)
		}
	}
}

// A pasta do prédio em que o computador está: a rede mais justa vence.
func TestPastaPelaRede(t *testing.T) {
	r, err := ParseNetworks("192.0.2.7/24, 192.0.2.0/24\n198.51.100.0/25")
	if err != nil || len(r) != 2 || r[0] != "192.0.2.0/24" {
		t.Fatalf("redes: %v %v", r, err)
	}
	if _, err := ParseNetworks("192.0.2.1"); err == nil {
		t.Error("um endereço passou por rede")
	}
	l := []Share{{ID: 1, Networks: []string{"192.0.0.0/8"}}, {ID: 2, Networks: r}, {ID: 3}}
	for ip, id := range map[string]int64{"192.0.2.9": 2, "192.1.1.1": 1, "203.0.113.1": 0, "::ffff:192.0.2.9": 2} {
		if g := ShareFor(l, netip.MustParseAddr(ip)); g != id {
			t.Errorf("%s: %d, quero %d", ip, g, id)
		}
	}
	if g := ShareFor(l[2:], netip.MustParseAddr("203.0.113.1")); g != 3 {
		t.Errorf("com uma pasta só: %d", g)
	}
	if g := ShareFor(nil, netip.Addr{}); g != 0 {
		t.Errorf("sem pasta: %d", g)
	}
}
