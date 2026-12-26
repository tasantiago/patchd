package coverage

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
)

// pc é um computador de mentira, com a verdade sobre ele.
type pc struct {
	nome, naTrend, sistema string
	ip, mac                string
	agente, funciona       bool // tem o agente; e ele fala
	ligado, casa           bool
	desde                  time.Duration // há quanto tempo está desligado, ou com o agente parado
}

// parqueSorteado monta um parque com o que confunde na vida real: o DHCP que dá o endereço de um desligado a outro, o DNS que guarda o nome antigo, as
// casas com o mesmo endereço, a base que passa de mão em mão, e o Mac que tem um nome aqui e outro na Trend.
func parqueSorteado(r *rand.Rand) (pcs []*pc, in Input) {
	acaso := func(pct int) bool { return r.IntN(100) < pct }
	livre := 10
	for i := range 150 {
		p := &pc{nome: fmt.Sprintf("PC-%03d", i), sistema: "Windows 11 Pro", mac: fmt.Sprintf("00:11:22:33:44:%02x", i), agente: acaso(75), ligado: acaso(80), casa: acaso(25)}
		switch {
		case acaso(8):
			p.nome, p.sistema = fmt.Sprintf("mac-%03d-de-pessoa", i), "macOS"
		case acaso(8):
			p.nome, p.sistema = fmt.Sprintf("linux-%03d", i), "Ubuntu 24.04"
		case acaso(10):
			p.nome = fmt.Sprintf("NOTE-%03d-DO-SETOR-NOVO", i)
		}
		if p.naTrend = p.nome; p.sistema == "macOS" && acaso(50) {
			p.naTrend = fmt.Sprintf("Mac %03d de Pessoa", i)
		}
		p.funciona = p.agente && p.ligado && acaso(85)
		if !p.funciona {
			p.desde = 2*dia + time.Duration(r.IntN(18*24))*time.Hour
		}
		if p.casa {
			p.ip = fmt.Sprintf("192.168.0.%d", 10+r.IntN(12))
		} else {
			livre++
			p.ip = fmt.Sprintf("192.0.2.%d", livre)
		}
		pcs = append(pcs, p)
	}
	// O endereço de quem está desligado foi para outro, e o nome do primeiro ficou no DNS. A base de um foi para a mesa de outro.
	donoAntigo := map[*pc]*pc{}
	for _, p := range pcs {
		o := pcs[r.IntN(len(pcs))]
		if !p.ligado && !p.casa && !o.casa && o.ligado && p.desde > 8*dia && donoAntigo[o] == nil && acaso(60) {
			o.ip, donoAntigo[o] = p.ip, p
		}
		if q := pcs[r.IntN(len(pcs))]; !p.ligado && p.agente && q.ligado && !q.agente && !q.casa && q.sistema == "Windows 11 Pro" && acaso(20) {
			q.mac = p.mac
		}
	}
	in.Now = agora
	varredura := ha(time.Duration(1+r.IntN(7*24)) * time.Hour)
	var ms []visionone.Machine
	for _, p := range pcs {
		if !p.agente {
			continue
		}
		visto := ha(time.Duration(r.IntN(3)) * time.Hour)
		if !p.funciona {
			visto = ha(p.desde)
		}
		in.Machines = append(in.Machines, Machine{ID: p.nome, Name: p.nome, System: p.sistema, IPs: []string{p.ip}, MACs: []string{strings.ToUpper(p.mac)}, LastSeen: visto})
		ms = append(ms, visionone.Machine{ID: p.nome, Hostname: p.nome, IPs: []string{p.ip}})
	}
	m := visionone.NewMatcher(ms)
	var nomes []string
	for _, p := range pcs {
		nomes = append(nomes, p.naTrend)
	}
	m.CountNames(nomes)
	for _, p := range pcs {
		visto := ha(time.Hour)
		if !p.ligado {
			visto = ha(p.desde - time.Hour) // a Trend fala um pouco depois do último contato do agente
		}
		id, via := m.Match(p.naTrend, []string{p.ip})
		in.Sightings = append(in.Sightings, Sighting{Source: SourceTrend, Name: p.naTrend, IP: p.ip, MachineID: id, Weak: via == visionone.ViaIP, System: p.sistema, At: visto})
		if !p.ligado || p.casa {
			continue
		}
		dns := ""
		switch antigo := donoAntigo[p]; {
		case antigo != nil && acaso(70):
			dns = strings.ToLower(antigo.nome) + ".exemplo.local"
		case acaso(70):
			dns = strings.ToLower(p.nome) + ".exemplo.local"
		case acaso(20): // o nome de alguém que passou por aquele endereço há tempos
			dns = strings.ToLower(pcs[r.IntN(len(pcs))].nome) + ".exemplo.local"
		}
		disse := ""
		if strings.HasPrefix(p.sistema, "Windows") && acaso(40) {
			disse = p.nome[:min(len(p.nome), 15)]
		}
		for range r.IntN(3) { // vários o veem, cada um na sua hora
			s := Sighting{Source: SourceNeighbor, IP: p.ip, MAC: p.mac, By: "PC-VIZINHO", At: ha(time.Duration(1+r.IntN(20)) * time.Hour)}
			s.Name, s.FromDNS = NeighborName(dns, disse)
			if strings.HasPrefix(p.sistema, "Windows") {
				s.System = "Computador Windows"
			}
			in.Sightings = append(in.Sightings, s)
		}
		if antigo := donoAntigo[p]; acaso(50) && (antigo == nil || antigo.desde-agora.Sub(varredura) > 8*dia) { // antes disso, o endereço ainda era do outro
			in.Sightings = append(in.Sightings, Sighting{Source: SourceScan, Name: dns, FromDNS: true, IP: p.ip, At: varredura})
		}
	}
	if acaso(50) { // a lista do AD, com o nome da conta cortado
		for _, p := range pcs {
			in.Items = append(in.Items, Item{Name: p.nome[:min(len(p.nome), netbiosLen)]})
		}
	}
	return pcs, in
}

// Em qualquer parque: quem está desligado não aparece como ligado, quem tem o agente não aparece sem ele, e quem não tem aparece, pelo nome.
func TestParqueSorteado(t *testing.T) {
	const rodadas = 120
	parados, sem := 0, 0
	for seed := range uint64(rodadas) {
		pcs, in := parqueSorteado(rand.New(rand.NewPCG(seed, 7)))
		rep := Build(in)
		porNome := map[string]*pc{}
		for _, p := range pcs {
			porNome[nameKey(p.nome)], porNome[nameKey(p.naTrend)] = p, p
		}
		parado := map[*pc]bool{}
		for _, s := range rep.Stalled {
			p := porNome[nameKey(s.Name)]
			parado[p] = true
			if !p.ligado {
				t.Errorf("parque %d: %s está desligado, e apareceu ligado por %+v", seed, p.nome, s.Signs)
			}
		}
		falta := map[*pc]bool{}
		for _, m := range rep.Missing {
			p := porNome[nameKey(m.Name)]
			if p == nil { // só o endereço
				if i := slices.IndexFunc(pcs, func(p *pc) bool { return p.ip == m.IP && p.ligado && p.funciona }); i >= 0 {
					t.Errorf("parque %d: %s fala, e o endereço dele (%s) apareceu sem o agente por %+v", seed, pcs[i].nome, m.IP, m.Signs)
				}
				continue
			}
			falta[p] = true
			if p.agente {
				t.Errorf("parque %d: %s tem o agente, e apareceu sem ele por %+v", seed, p.nome, m.Signs)
			}
		}
		for _, p := range pcs {
			if !p.agente {
				if sem++; !falta[p] {
					t.Errorf("parque %d: %s não tem o agente, e não apareceu (%+v)", seed, p.nome, *p)
				}
			} else if p.ligado && !p.funciona {
				if parados++; !parado[p] {
					t.Errorf("parque %d: %s tem o agente parado, e não apareceu (%+v)", seed, p.nome, *p)
				}
			}
		}
		if n := len(in.Machines); len(in.Items) > 0 && (rep.Listed != n || len(rep.Extra) > 0) {
			t.Errorf("parque %d: %d com o agente, e a lista achou %d; fora dela, %+v", seed, n, rep.Listed, rep.Extra)
		}
		if t.Failed() {
			return
		}
	}
	if parados < rodadas || sem < rodadas {
		t.Errorf("o sorteio não sorteou: %d parados, %d sem o agente", parados, sem)
	}
}
