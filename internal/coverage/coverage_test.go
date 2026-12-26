package coverage

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func ha(d time.Duration) time.Time { return agora.Add(-d) }

const dia = 24 * time.Hour

// linhas: os sem o agente e os parados, com as fontes, para comparar.
func linhas(r Report) string {
	var b strings.Builder
	fontes := func(l []Sighting) string {
		var out []string
		for _, s := range l {
			out = append(out, s.Source)
		}
		return strings.Join(out, "+")
	}
	for _, s := range r.Stalled {
		fmt.Fprintf(&b, "parado %s %s\n", s.Name, fontes(s.Signs))
	}
	for _, m := range r.Missing {
		fmt.Fprintf(&b, "sem %s %s %s", m.Name, m.IP, fontes(m.Signs))
		if m.Item != nil {
			b.WriteString(" (lista)")
		}
		if m.Unused {
			b.WriteString(" fora de uso")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Cada fonte diz um pouco: quem tem o agente e parou, quem não tem, e quem é o mesmo computador visto por várias.
func TestBuild(t *testing.T) {
	maquinas := []Machine{
		{ID: "a", Name: "PC-FALA", IPs: []string{"192.0.2.10"}, MACs: []string{"AA:00:00:00:00:01"}, LastSeen: ha(time.Hour)},
		{ID: "b", Name: "PC-PAROU", IPs: []string{"192.0.2.11"}, MACs: []string{"aa:00:00:00:00:02"}, LastSeen: ha(5 * dia)},
		{ID: "c", Name: "PC-DESLIGADO", LastSeen: ha(20 * dia)},
		{ID: "d", Name: "PC-FIM-DE-SEMANA", LastSeen: ha(2 * dia)},
		{ID: "e", Name: "GEMEO", LastSeen: ha(3 * dia)}, {ID: "f", Name: "gemeo.exemplo.local", LastSeen: ha(3 * dia)},
		{ID: "g", Name: "PC-POR-MAC", MACs: []string{"aa:00:00:00:00:07"}, LastSeen: ha(9 * dia)},
		{ID: "h", Name: "EQ077001", Serial: "PF-1A2B", LastSeen: ha(time.Hour)},
		{ID: "i", Name: "PC-TREND", LastSeen: ha(3 * dia)},
		{ID: "j", Name: "PC-DO-ENDERECO", IPs: []string{"192.0.2.77"}, LastSeen: ha(4 * dia)},
	}
	r := Build(Input{Now: agora, Machines: maquinas, Sightings: []Sighting{
		{Source: SourceTrend, Name: "PC-PAROU.exemplo.local", At: ha(time.Hour), System: "Windows 11"},
		{Source: SourceNeighbor, Name: "", IP: "192.0.2.11", MAC: "AA:00:00:00:00:02", By: "PC-FALA", At: ha(2 * time.Hour)},
		{Source: SourceTrend, Name: "PC-PAROU", At: ha(3 * dia)},                                               // o mais velho da mesma fonte não aparece
		{Source: SourceTrend, Name: "PC-DESLIGADO", At: ha(19*dia + 20*time.Hour)},                             // desligou no mesmo dia
		{Source: SourceScan, Name: "gemeo", IP: "192.0.2.30", At: ha(time.Hour)},                               // dois com o nome: não dá para dizer qual
		{Source: SourceNeighbor, IP: "192.0.2.99", MAC: "aa:00:00:00:00:07", By: "PC-FALA", At: ha(time.Hour)}, // trocou de endereço
		{Source: SourceTrend, MachineID: "i", Name: "outro-nome", At: ha(time.Hour)},                           // a Trend já o ligou
		{Source: SourceTrend, MachineID: "j", Weak: true, Name: "quem-pegou-o-endereco", At: ha(time.Hour)},    // a Trend o ligou só pelo endereço, dias depois
		{Source: SourceNeighbor, IP: "192.0.2.10", At: ha(time.Hour)},                                          // o PC-FALA, por outra placa
		// Sem o agente: o mesmo computador em três fontes, uma delas sem o nome.
		{Source: SourceNeighbor, IP: "192.0.2.50", MAC: "aa:00:00:00:00:50", By: "PC-FALA", At: ha(time.Hour), System: "Computador Windows"},
		{Source: SourceTrend, Name: "NOVO-01", IP: "192.0.2.50", System: "Windows 11 Pro", At: ha(3 * time.Hour)},
		{Source: SourceScan, Name: "novo-01.exemplo.local", IP: "192.0.2.51", At: ha(2 * dia)},
		{Source: SourceNeighbor, IP: "192.0.2.52", MAC: "aa:00:00:00:00:50", At: ha(30 * time.Hour)}, // a mesma placa, noutro endereço
		{Source: SourceEnroll, Name: "NOVO-02", IP: "192.0.2.60", By: "expirado", At: ha(5 * time.Minute)},
		{Source: SourceTrend, Name: "VELHO-01", At: ha(31 * dia)}, // ninguém vê há mais de um mês
		{Source: SourceScan, IP: "192.0.2.61", At: ha(dia)},
		{Source: SourceNeighbor, At: ha(dia)}, // nada que diga qual é
		{Source: SourceNeighbor, Name: "imp-01", IP: "192.0.2.62", Other: true, At: ha(dia)},
		{Source: SourceTrend, Name: "DO-FUTURO", At: agora.Add(3 * dia)},
		{Source: SourceScan, IP: "192.0.2.61", At: agora.Add(3 * dia)}, // o mesmo de antes, visto por quem está com o relógio adiantado
	}})
	quer := "parado PC-PAROU trend+vizinho\nparado PC-POR-MAC vizinho\nparado PC-TREND trend\n" +
		"sem NOVO-02 192.0.2.60 registro\nsem NOVO-01 192.0.2.50 vizinho+trend+varredura\nsem quem-pegou-o-endereco  trend\nsem  192.0.2.61 varredura\n"
	if got := linhas(r); got != quer {
		t.Errorf("quero\n%s\nveio\n%s", quer, got)
	}
	// Falam: FALA, FIM-DE-SEMANA, os gêmeos, EQ077001 e o do endereço. O desligado não conta contra ninguém.
	if r.Talking != 6 || len(r.Quiet) != 1 || r.Quiet[0].Name != "PC-DESLIGADO" || r.Listed != 0 || r.Extra != nil {
		t.Errorf("falam %d, quietos %+v, da lista %d, a mais %+v", r.Talking, r.Quiet, r.Listed, r.Extra)
	}
	if r.Absent() != 4 || r.Percent() != 46 {
		t.Errorf("faltam %d, cobertura %d%%", r.Absent(), r.Percent())
	}
	if m := r.Missing[1]; m.System != "Windows 11 Pro" {
		t.Errorf("o sistema: %q", m.System)
	}
}

// A lista do AD e a do patrimônio: quem tem o agente, por nome, serial ou tombo; quem falta, com o que as outras fontes viram; e quem sobra.
func TestBuildComALista(t *testing.T) {
	uso := func(d time.Duration) *time.Time { v := ha(d); return &v }
	maquinas := []Machine{
		{ID: "a", Name: "PC-A", LastSeen: ha(time.Hour)}, {ID: "a2", Name: "pc-a", LastSeen: ha(10 * dia)},
		{ID: "b", Name: "ESTACAO-DO-FINANCEIRO-01", LastSeen: ha(time.Hour)},
		{ID: "c", Name: "NOTE-DA-ANA", Serial: "pf 3x9-k2", LastSeen: ha(time.Hour)},
		{ID: "d", Name: "EQ077001", LastSeen: ha(time.Hour)},
		{ID: "e", Name: "SOBRA", LastSeen: ha(time.Hour)},
	}
	in := Input{Now: agora, Machines: maquinas, Items: []Item{
		{Name: "PC-A"}, {Name: "ESTACAO-DO-FINA"}, {Serial: "PF3X9K2"}, {Tombo: "77001"}, {Name: "EQ077001"},
		{Name: "FALTA-1", LastUsed: uso(3 * dia), System: "Windows 10"}, {Name: "FALTA-2", LastUsed: uso(200 * dia)}, {Name: "FALTA-3", LastUsed: uso(200 * dia)}, {Tombo: "88002"}, {Tombo: "99003"}, {Serial: "XYZ987"},
	}, Sightings: []Sighting{
		{Source: SourceTrend, Name: "falta-3", IP: "198.51.100.7", At: ha(time.Hour)}, // a lista está velha: ele está em uso
		{Source: SourceTrend, Name: "EQ088002", At: ha(2 * time.Hour)},                // o tombo 88002
		{Source: SourceTrend, Name: "FORA-DA-LISTA", At: ha(3 * time.Hour)},
	}}
	r := Build(in)
	quer := "sem falta-3 198.51.100.7 trend (lista)\nsem EQ088002  trend (lista)\nsem FORA-DA-LISTA  trend\nsem FALTA-1   (lista)\nsem serial XYZ987   (lista)\nsem tombo 99003   (lista)\nsem FALTA-2   (lista) fora de uso\n"
	if got := linhas(r); got != quer {
		t.Errorf("quero\n%s\nveio\n%s", quer, got)
	}
	var sobra []string
	for _, m := range r.Extra {
		sobra = append(sobra, m.ID)
	}
	if r.Listed != 4 || strings.Join(sobra, ",") != "a2,e" || r.Absent() != 6 {
		t.Errorf("na lista e com o agente %d, sobram %v, faltam %d", r.Listed, sobra, r.Absent())
	}
}

// Quem não precisa do agente sai da conta: pelo nome, ou pelo começo dele. O que tem o agente parado continua sendo assunto.
func TestDispensados(t *testing.T) {
	for in, quer := range map[string]string{"SRV-*": "srv-*", " EXEMPLO\\Srv-Banco$ ": "srv-banco", "*-dc*": "", "srv-01.exemplo.local": "srv-01", "": "", "*": "", "a*": "", "**ab**": "", "srv[1]": "", "a?c1": "", "ç-servidor": ""} {
		got, err := Pattern(in)
		if got != quer || (err == nil) != (quer != "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	r := Build(Input{Now: agora, Exempt: []string{"srv-*", "totem", "pc-parou"}, Machines: []Machine{{ID: "a", Name: "PC-PAROU", LastSeen: ha(3 * dia)}, {ID: "b", Name: "PC-FALA", LastSeen: ha(time.Hour)}}, Sightings: []Sighting{
		{Source: SourceTrend, Name: "SRV-BANCO", At: ha(time.Hour)}, {Source: SourceTrend, Name: "srv-web.exemplo.local", At: ha(time.Hour)}, {Source: SourceTrend, Name: "TOTEM", At: ha(time.Hour)},
		{Source: SourceTrend, Name: "TOTEM-2", At: ha(time.Hour)}, {Source: SourceScan, IP: "192.0.2.61", At: ha(time.Hour)}, {Source: SourceTrend, Name: "PC-PAROU", At: ha(time.Hour)}}})
	var por []string
	for _, m := range r.Missing {
		por = append(por, m.Name+"="+m.Exempt)
	}
	if got := strings.Join(por, " "); got != "= SRV-BANCO=srv-* srv-web=srv-* TOTEM=totem TOTEM-2=" || r.Absent() != 2 || len(r.Stalled) != 1 || r.Percent() != 25 {
		t.Errorf("%q, faltam %d, parados %d, cobertura %d%%", got, r.Absent(), len(r.Stalled), r.Percent())
	}
}

func TestBuildVazio(t *testing.T) {
	if r := Build(Input{Now: agora}); r.Percent() != -1 || r.Absent() != 0 || len(r.Missing) != 0 {
		t.Errorf("%+v", r)
	}
}

// O nome do DNS reverso pode ter ficado do dono anterior do endereço: ele não prova que o computador está ligado, nem esconde quem está no lugar dele.
func TestNomeQueFicouNoDNS(t *testing.T) {
	maquinas := []Machine{
		{ID: "a", Name: "PC-ANTIGO", IPs: []string{"192.0.2.40"}, MACs: []string{"aa:00:00:00:00:01"}, LastSeen: ha(3 * dia)},
		{ID: "b", Name: "PC-NO-LUGAR", IPs: []string{"192.0.2.41"}, LastSeen: ha(3 * dia)},
		{ID: "c", Name: "PC-FALA", IPs: []string{"192.0.2.42"}, MACs: []string{"aa:00:00:00:00:03"}, LastSeen: ha(time.Hour)},
	}
	for nome, c := range map[string]struct {
		s    Sighting
		quer string
	}{
		"outra placa":                 {Sighting{Source: SourceNeighbor, Name: "pc-antigo.exemplo.local", FromDNS: true, IP: "192.0.2.50", MAC: "aa:00:00:00:00:99", At: ha(time.Hour)}, ""},
		"outra placa, mesmo lugar":    {Sighting{Source: SourceNeighbor, Name: "pc-antigo", FromDNS: true, IP: "192.0.2.40", MAC: "aa:00:00:00:00:99", At: ha(time.Hour)}, ""},
		"outro endereço":              {Sighting{Source: SourceScan, Name: "pc-no-lugar", FromDNS: true, IP: "192.0.2.50", At: ha(time.Hour)}, ""},
		"o endereço dele":             {Sighting{Source: SourceScan, Name: "pc-no-lugar", FromDNS: true, IP: "192.0.2.41", At: ha(time.Hour)}, "parado PC-NO-LUGAR varredura\n"},
		"a placa dele, nome de outro": {Sighting{Source: SourceNeighbor, Name: "pc-fala", FromDNS: true, IP: "192.0.2.50", MAC: "AA:00:00:00:00:01", At: ha(time.Hour)}, "parado PC-ANTIGO vizinho\n"},
		"ele mesmo disse":             {Sighting{Source: SourceNeighbor, Name: "PC-ANTIGO", IP: "192.0.2.50", MAC: "aa:00:00:00:00:99", At: ha(time.Hour)}, "parado PC-ANTIGO vizinho\n"},
		"nome velho, quem fala":       {Sighting{Source: SourceScan, Name: "pc-aposentado", FromDNS: true, IP: "192.0.2.42", At: ha(time.Hour)}, ""},
	} {
		if got := linhas(Build(Input{Now: agora, Machines: maquinas, Sightings: []Sighting{c.s}})); got != c.quer {
			t.Errorf("%s: quero %q, veio %q", nome, c.quer, got)
		}
	}
	// Sem o agente: o nome do DNS se junta ao computador que já disse o próprio nome naquele endereço, e só vira outro com o endereço livre.
	r := Build(Input{Now: agora, Machines: maquinas, Sightings: []Sighting{
		{Source: SourceTrend, Name: "PC-NOVO", IP: "192.0.2.50", System: "Windows 11", At: ha(3 * time.Hour)},
		{Source: SourceNeighbor, Name: "pc-de-antes", FromDNS: true, IP: "192.0.2.50", MAC: "aa:00:00:00:00:99", At: ha(time.Hour)},
		{Source: SourceScan, Name: "pc-so-no-dns", FromDNS: true, IP: "192.0.2.51", At: ha(2 * time.Hour)},
		{Source: SourceTrend, Name: "PC-MUDOU", IP: "192.0.2.52", At: ha(20 * dia)}, // o endereço já é de outro
		{Source: SourceScan, Name: "pc-chegou", FromDNS: true, IP: "192.0.2.52", At: ha(5 * time.Hour)},
	}})
	if got, quer := linhas(r), "sem PC-NOVO 192.0.2.50 vizinho+trend\nsem pc-so-no-dns 192.0.2.51 varredura\nsem pc-chegou 192.0.2.52 varredura\nsem PC-MUDOU 192.0.2.52 trend\n"; got != quer {
		t.Errorf("quero\n%s\nveio\n%s", quer, got)
	}
}

func TestNomeDoVizinho(t *testing.T) {
	for _, c := range []struct {
		dns, disse, nome string
		doDNS            bool
	}{
		{"", "", "", false}, {"pc-01.exemplo.local", "", "pc-01.exemplo.local", true}, {"", "PC-01", "PC-01", false},
		{"pc-antigo.exemplo.local", "PC-NOVO", "PC-NOVO", false}, {"pc-01.exemplo.local", "PC-01", "pc-01.exemplo.local", false},
		{"notebook-compras-01.exemplo.local", "NOTEBOOK-COMPRA", "notebook-compras-01.exemplo.local", false}, {"pc-011", "PC-01", "PC-01", false},
	} {
		if nome, doDNS := NeighborName(c.dns, c.disse); nome != c.nome || doDNS != c.doDNS {
			t.Errorf("%+v: %q %v", c, nome, doDNS)
		}
	}
}

// Em casa, o endereço se repete: dois notebooks em 192.168.0.10 são dois computadores, e o que não tem o agente não pode sumir da lista por isso.
func TestMesmoEnderecoEmCasasDiferentes(t *testing.T) {
	maquinas := []Machine{
		{ID: "a", Name: "NOTE-COM", System: "Microsoft Windows 11 Pro", IPs: []string{"192.168.0.10"}, LastSeen: ha(time.Hour)},
		{ID: "m", Name: "Mac-da-Ana", System: "macOS 26.1", IPs: []string{"192.168.0.12"}, LastSeen: ha(time.Hour)},
		{ID: "n", Name: "mac-do-rui", System: "macOS 26.1", IPs: []string{"192.168.0.13"}, LastSeen: ha(time.Hour)},
	}
	r := Build(Input{Now: agora, Machines: maquinas, Sightings: []Sighting{
		{Source: SourceTrend, Name: "NOTE-COM", MachineID: "a", IP: "192.168.0.10", System: "Windows 11 Pro", At: ha(time.Hour)},
		{Source: SourceTrend, Name: "NOTE-SEM", MachineID: "a", Weak: true, IP: "192.168.0.10", System: "Windows 11 Pro", At: ha(2 * time.Hour)}, // a Trend o ligou pelo endereço
		{Source: SourceTrend, Name: "NOTE-SEM-2", IP: "192.168.0.10", System: "Windows 11 Pro", At: ha(3 * time.Hour)},
		{Source: SourceTrend, Name: "MacBook Pro de Ana", MachineID: "m", Weak: true, IP: "192.168.0.12", System: "macOS", At: ha(time.Hour)}, // o Mac tem dois nomes: é ele
		{Source: SourceTrend, Name: "mac-do-rui", MachineID: "n", IP: "192.168.0.99", System: "macOS", At: ha(time.Hour)},
		{Source: SourceTrend, Name: "iMac da recepção", MachineID: "n", Weak: true, IP: "192.168.0.13", System: "macOS", At: ha(4 * time.Hour)}, // o do Rui já está na Trend: este é outro
	}})
	if got, quer := linhas(r), "sem NOTE-SEM 192.168.0.10 trend\nsem NOTE-SEM-2 192.168.0.10 trend\nsem iMac da recepção 192.168.0.13 trend\n"; got != quer {
		t.Errorf("quero\n%s\nveio\n%s", quer, got)
	}
}

// A placa de um adaptador ou de uma base passa de mão em mão: quem disse o próprio nome é quem está com ela.
func TestAdaptadorQueMudouDeMaos(t *testing.T) {
	const base = "aa:00:00:00:00:77"
	maquinas := []Machine{
		{ID: "a", Name: "NOTE-A", System: "Windows 11", MACs: []string{"aa:00:00:00:00:0a", base}, LastSeen: ha(3 * dia)},
		{ID: "b", Name: "NOTE-B", System: "Windows 11", MACs: []string{"aa:00:00:00:00:0b", base}, LastSeen: ha(4 * dia)},
		{ID: "s", Name: "srv-arquivos", System: "Ubuntu 24.04", MACs: []string{"aa:00:00:00:00:05"}, LastSeen: ha(5 * dia)},
		{ID: "f", Name: "PC-FALA", System: "Windows 11", MACs: []string{"aa:00:00:00:00:06"}, LastSeen: ha(time.Hour)},
	}
	for nome, c := range map[string]struct {
		s    Sighting
		quer string
	}{
		"dos dois, um disse o nome":     {Sighting{Name: "NOTE-B", MAC: base, System: "Computador Windows"}, "parado NOTE-B vizinho\n"},
		"dos dois, e ninguém disse":     {Sighting{MAC: base}, ""},
		"um terceiro, sem o agente":     {Sighting{Name: "NOTE-C", IP: "192.0.2.9", MAC: base, System: "Computador Windows"}, "sem NOTE-C 192.0.2.9 vizinho\n"},
		"o Samba tem outro nome":        {Sighting{Name: "ARQUIVOS", IP: "192.0.2.5", MAC: "aa:00:00:00:00:05", System: "Servidor Linux"}, "parado srv-arquivos vizinho\n"},
		"mudou de nome, e está falando": {Sighting{Name: "PC-NOVO-NOME", IP: "192.0.2.6", MAC: "aa:00:00:00:00:06", System: "Computador Windows"}, ""},
	} {
		c.s.Source, c.s.At = SourceNeighbor, ha(time.Hour)
		if got := linhas(Build(Input{Now: agora, Machines: maquinas, Sightings: []Sighting{c.s}})); got != c.quer {
			t.Errorf("%s: quero %q, veio %q", nome, c.quer, got)
		}
	}
}

// O NetBIOS corta o nome em 15 letras: o cortado e o inteiro são o mesmo computador, com o agente ou sem.
func TestNomeCortadoEmQuinzeLetras(t *testing.T) {
	r := Build(Input{Now: agora, Machines: []Machine{{ID: "a", Name: "NOTEBOOK-COMPRAS-01", LastSeen: ha(3 * dia)}, {ID: "b", Name: "NOTEBOOK-VENDAS-01", LastSeen: ha(time.Hour)}, {ID: "c", Name: "NOTEBOOK-VENDAS-02", LastSeen: ha(time.Hour)}},
		Items: []Item{{Name: "ESTACAO-FINANCEIRO-01"}, {Name: "ESTACAO-JURIDIC"}, {Name: "ESTACAO-FINANCEIRO-02"}},
		Sightings: []Sighting{
			{Source: SourceNeighbor, Name: "NOTEBOOK-COMPRA", IP: "192.0.2.1", At: ha(time.Hour)},
			{Source: SourceNeighbor, Name: "NOTEBOOK-VENDAS", IP: "192.0.2.2", At: ha(time.Hour)}, // são dois: não dá para dizer qual
			{Source: SourceNeighbor, Name: "ESTACAO-FINANCE", IP: "192.0.2.3", At: ha(time.Hour)},
			{Source: SourceTrend, Name: "ESTACAO-JURIDICO-01", IP: "192.0.2.4", At: ha(2 * time.Hour)},
		}})
	if got, quer := linhas(r), "parado NOTEBOOK-COMPRAS-01 vizinho\nsem ESTACAO-FINANCEIRO-01 192.0.2.3 vizinho (lista)\nsem ESTACAO-JURIDICO-01 192.0.2.4 trend (lista)\nsem ESTACAO-FINANCEIRO-02   (lista)\n"; got != quer {
		t.Errorf("quero\n%s\nveio\n%s", quer, got)
	}
}
