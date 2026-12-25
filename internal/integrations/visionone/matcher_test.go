package visionone

import "testing"

// O vínculo pelo IP só vale para endereço que identifica um computador. O link-local
// (169.254.x.x, que o Windows põe nas placas desconectadas, e fe80::) e os gateways padrão das
// redes virtuais (Docker 172.17.0.1, libvirt 192.168.122.1, VirtualBox 192.168.56.1) se
// repetem em computadores diferentes: um servidor do Vision One fora do patchd, com Docker,
// era ligado ao único computador do patchd com Docker, e as vulnerabilidades do servidor
// apareciam na página dele.
func TestVinculoPeloIPSoComEnderecoQueIdentifica(t *testing.T) {
	m := NewMatcher([]Machine{
		{ID: "maq-a", Hostname: "pc-a.exemplo.local", IPs: []string{"192.0.2.10", "172.17.0.1", "169.254.7.8", "fe80::1"}},
		{ID: "maq-b", Hostname: "pc-b", IPs: []string{"192.0.2.11", "192.168.56.1", "192.168.122.1"}},
	})
	for _, c := range []struct {
		name string
		ips  []string
		want string
	}{
		{"SRV-DOCKER", []string{"172.17.0.1"}, ""},
		{"SRV-X", []string{"169.254.7.8"}, ""},
		{"SRV-Y", []string{"fe80::1"}, ""},
		{"SRV-VBOX", []string{"192.168.56.1", "192.168.122.1"}, ""},
		{"nome-antigo", []string{"172.17.0.1", "192.0.2.10"}, "maq-a"}, // o IP que identifica ainda liga
		{"PC-B", []string{"203.0.113.9"}, "maq-b"},                     // pelo nome, como antes
	} {
		if got, _ := m.Match(c.name, c.ips); got != c.want {
			t.Errorf("%s %v: ligado a %q, queria %q", c.name, c.ips, got, c.want)
		}
	}
}

// O nome também tem de identificar dos dois lados: um nome repetido no Vision One ("MacBook-Pro"
// em vários Macs fora do patchd) ligava todos ao único Mac do patchd com esse nome; e
// "localhost" nunca identifica um computador. Repetido no Vision One, o nome não liga e vale o IP.
func TestVinculoPeloNomeSoComNomeUnicoDosDoisLados(t *testing.T) {
	m := NewMatcher([]Machine{
		{ID: "mac-1", Hostname: "MacBook-Pro", IPs: []string{"192.0.2.20"}},
		{ID: "srv-1", Hostname: "localhost.localdomain", IPs: []string{"192.0.2.30"}},
		{ID: "pc-1", Hostname: "pc-01", IPs: []string{"192.0.2.40"}},
	})
	m.CountNames([]string{"MacBook-Pro", "macbook-pro.exemplo.local", "localhost", "PC-01"})
	for _, c := range []struct {
		name string
		ips  []string
		want string
	}{
		{"MacBook-Pro", []string{"203.0.113.1"}, ""},                   // repetido no Vision One
		{"macbook-pro.exemplo.local", []string{"192.0.2.20"}, "mac-1"}, // repetido, mas o IP identifica
		{"localhost", []string{"203.0.113.2"}, ""},
		{"PC-01", []string{"203.0.113.3"}, "pc-1"}, // único dos dois lados
	} {
		if got, _ := m.Match(c.name, c.ips); got != c.want {
			t.Errorf("%s %v: ligado a %q, queria %q", c.name, c.ips, got, c.want)
		}
	}
}

// Em casa, o endereço se repete: o notebook que não tem o agente do patchd, no mesmo 192.168.0.10 de outro que tem, aparecia na página do outro, com as
// vulnerabilidades dele. Quem já tem o seu endpoint pelo nome não recebe outro pelo endereço.
func TestVinculoPeloIPNaoDaDoisComputadoresAMesmaMaquina(t *testing.T) {
	m := NewMatcher([]Machine{
		{ID: "note-1", Hostname: "NOTE-COM", IPs: []string{"192.168.0.10"}},
		{ID: "mac-1", Hostname: "Mac-da-Ana", IPs: []string{"192.0.2.20"}},
	})
	m.CountNames([]string{"NOTE-COM", "NOTE-SEM", "MacBook Pro de Ana"})
	for _, c := range []struct {
		name, ip, want, via string
	}{
		{"note-com.exemplo.local", "192.168.0.10", "note-1", ViaName},
		{"NOTE-SEM", "192.168.0.10", "", ""},
		{"MacBook Pro de Ana", "192.0.2.20", "mac-1", ViaIP}, // o Mac tem dois nomes, e nenhum outro endpoint
	} {
		if got, via := m.Match(c.name, []string{c.ip}); got != c.want || via != c.via {
			t.Errorf("%s %s: ligado a %q pelo %q, queria %q pelo %q", c.name, c.ip, got, via, c.want, c.via)
		}
	}
}
