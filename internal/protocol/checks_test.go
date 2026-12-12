package protocol

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestEnderecoDoRele(t *testing.T) {
	for _, ok := range []string{"203.0.113.10:8443", "rele.exemplo.local:443", "[2001:db8::1]:8443"} {
		if err := CheckRelayAddr(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, ruim := range []string{"", "203.0.113.10", "https://rele.exemplo.local:443", "rele.exemplo.local:0", "rele.exemplo.local:70000",
		":443", "user@rele:443", "rele/x:443", strings.Repeat("a", 254) + ":443", "rele\n.exemplo:443", "rele\t:443"} {
		if CheckRelayAddr(ruim) == nil {
			t.Errorf("%q passou", ruim)
		}
	}
}

func TestIntervaloDoCheckin(t *testing.T) {
	if ValidCheckinMinutes(MinCheckinMinutes-1) || !ValidCheckinMinutes(MinCheckinMinutes) || !ValidCheckinMinutes(MaxCheckinMinutes) || ValidCheckinMinutes(MaxCheckinMinutes+1) {
		t.Error("limites do intervalo")
	}
}

// A resposta de uma pergunta ao parque: no máximo MaxAnswerItems, cada campo cortado em
// caracteres (com "…"), sem controle, a chave e o nome que faltam um pelo outro, e o item vazio sai.
func TestCorteDaResposta(t *testing.T) {
	longo := strings.Repeat("é", maxAnswerName+10)
	in := []AnswerItem{
		{Key: " k1 ", Name: "Nome\x00 com\x1b controle\n", Version: "1.0"},
		{Name: longo},
		{Key: "só-chave"},
		{Note: "sem chave nem nome"},
		{Key: "\x07\x08"},
	}
	out, cut := ClipAnswerItems(in)
	if cut || len(out) != 3 {
		t.Fatalf("itens: %v %+v", cut, out)
	}
	if out[0].Key != "k1" || out[0].Name != "Nome com controle" {
		t.Errorf("controle: %+v", out[0])
	}
	if r := []rune(out[1].Name); len(r) != maxAnswerName || r[len(r)-1] != '…' || utf8.RuneCountInString(out[1].Key) != maxAnswerKey {
		t.Errorf("corte: %d %q", len(r), out[1].Key)
	}
	if out[2].Name != "só-chave" {
		t.Errorf("nome pela chave: %+v", out[2])
	}
	// Sem chave, com o nome mais longo que o limite da chave (o banco exige 1 a 100 na chave).
	if out, _ := ClipAnswerItems([]AnswerItem{{Name: strings.Repeat("n", maxAnswerName)}}); len(out) != 1 ||
		utf8.RuneCountInString(out[0].Key) != maxAnswerKey || utf8.RuneCountInString(out[0].Name) != maxAnswerName {
		t.Errorf("chave tirada do nome longo: %+v", out)
	}
	many := make([]AnswerItem, MaxAnswerItems+5)
	for i := range many {
		many[i] = AnswerItem{Key: "x"}
	}
	if out, cut := ClipAnswerItems(many); !cut || len(out) != MaxAnswerItems {
		t.Errorf("lista longa: %v %d", cut, len(out))
	}
}

func TestLimitesDeDesempenho(t *testing.T) {
	if err := DefaultMonitorPolicy.Check(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []MonitorPolicy{{CPUPct: 0, MemPct: 90, DiskFreePct: 10, Minutes: 10}, {CPUPct: 90, MemPct: 101, DiskFreePct: 10, Minutes: 10},
		{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: 1}, {CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: 121}} {
		if p.Check() == nil {
			t.Errorf("%+v passou", p)
		}
	}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	ok := []PerfSample{{At: now.Add(-2 * time.Minute), CPU: 10, Mem: 20, Disks: map[string]float64{"C:": 50}}, {At: now.Add(-time.Minute), CPU: 100, Mem: 0}}
	if err := CheckPerf(ok, now); err != nil {
		t.Fatal(err)
	}
	for nome, l := range map[string][]PerfSample{
		"fora de ordem": {ok[1], ok[0]},
		"repetida":      {ok[0], ok[0]},
		"sem hora":      {{CPU: 1}},
		"no futuro":     {{At: now.Add(25 * time.Hour)}},
		"cpu":           {{At: now, CPU: 100.1}},
		"disco":         {{At: now, Disks: map[string]float64{"C:": -1}}},
	} {
		if CheckPerf(l, now) == nil {
			t.Errorf("%s passou", nome)
		}
	}
	if CheckPerf(make([]PerfSample, MaxPerfSamples+1), now) == nil {
		t.Error("lote grande passou")
	}
}

func TestServicosEmExecucao(t *testing.T) {
	ok := RunningServices{Family: "windows", Names: []string{"Spooler", "WinRM"}}
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	for nome, s := range map[string]RunningServices{
		"família":   {Family: "beos", Names: []string{}},
		"sem lista": {Family: "linux"},
		"vazio":     {Family: "linux", Names: []string{""}},
		"espaço":    {Family: "linux", Names: []string{" sshd"}},
		"controle":  {Family: "linux", Names: []string{"ssh\nd"}},
		"longo":     {Family: "linux", Names: []string{strings.Repeat("a", MaxServiceName+1)}},
		"muitos":    {Family: "linux", Names: make([]string, MaxRunningServices+1)},
	} {
		if s.Check() == nil {
			t.Errorf("%s passou", nome)
		}
	}
}

func TestNomeDaCentral(t *testing.T) {
	for _, ok := range []string{"Central de software", "Loja da TI ✓", strings.Repeat("é", MaxAppName)} {
		if err := CheckAppName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, ruim := range []string{"", " Central", "Central ", strings.Repeat("é", MaxAppName+1), "Cen\ttral", "Cen\u200btral", "Cen\ufffdtral"} {
		if CheckAppName(ruim) == nil {
			t.Errorf("%q passou", ruim)
		}
	}
	for _, c := range StoreCategories {
		if !ValidStoreCategory(c.ID) || StoreCategoryLabel(c.ID) != c.Label {
			t.Errorf("categoria %q", c.ID)
		}
	}
	if ValidStoreCategory("jogos") || StoreCategoryLabel("jogos") != "" {
		t.Error("categoria desconhecida")
	}
}

func TestProximaHora(t *testing.T) {
	loc := time.FixedZone("UTC-4", -4*3600)
	now := time.Date(2026, 12, 11, 17, 30, 0, 0, loc)
	if at, err := NextClock("18:00", now); err != nil || !at.Equal(time.Date(2026, 12, 11, 18, 0, 0, 0, loc)) {
		t.Errorf("hoje: %v %v", at, err)
	}
	if at, _ := NextClock("17:30", now); !at.Equal(time.Date(2026, 12, 12, 17, 30, 0, 0, loc)) {
		t.Errorf("agora mesmo vira amanhã: %v", at)
	}
	if at, _ := NextClock("08:00", now); !at.Equal(time.Date(2026, 12, 12, 8, 0, 0, 0, loc)) {
		t.Errorf("amanhã: %v", at)
	}
	for _, ruim := range []string{"18h", "25:00", "6 da tarde", ""} {
		if _, err := NextClock(ruim, now); err == nil {
			t.Errorf("%q passou", ruim)
		}
	}
}
