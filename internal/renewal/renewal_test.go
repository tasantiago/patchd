package renewal

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProcessadores(t *testing.T) {
	for nome, c := range map[string]struct {
		ano   int
		win11 string // sim, não, ? (não dá para dizer)
	}{
		"Intel(R) Core(TM) i5-8500 CPU @ 3.00GHz":         {2018, "sim"},
		"Intel(R) Core(TM) i5-7500 CPU @ 3.40GHz":         {2017, "não"},
		"Intel(R) Core(TM) i7-7820HQ CPU @ 2.90GHz":       {2017, "?"},
		"Intel(R) Core(TM) i7-10700 CPU @ 2.90GHz":        {2020, "sim"},
		"11th Gen Intel(R) Core(TM) i5-1135G7 @ 2.40GHz":  {2021, "sim"},
		"13th Gen Intel(R) Core(TM) i5-13500T":            {2023, "sim"},
		"12th Gen Intel(R) Core(TM) i5-1235U":             {2022, "sim"},
		"Intel(R) Core(TM) i7-1065G7 CPU @ 1.30GHz":       {2020, "sim"},
		"Intel(R) Core(TM) i3-3220 CPU @ 3.30GHz":         {2012, "não"},
		"Intel(R) Core(TM) i5 CPU         650  @ 3.20GHz": {0, "?"}, // sem o traço: melhor não adivinhar
		"Intel(R) Core(TM) i5-650":                        {2010, "não"},
		"Intel(R) Core(TM) Ultra 5 125U":                  {2024, "sim"},
		"Intel(R) Core(TM) 5 120U":                        {2024, "sim"},
		"Intel(R) Core(TM)2 Duo CPU     E8400  @ 3.00GHz": {2008, "não"},
		"Pentium(R) Dual-Core  CPU      E5700  @ 3.00GHz": {2008, "não"},
		"Intel(R) Pentium(R) CPU G4400 @ 3.30GHz":         {2015, "não"},
		"Intel(R) Pentium(R) Gold G5400 CPU @ 3.70GHz":    {2018, "sim"},
		"Intel(R) Celeron(R) G4900 CPU @ 3.10GHz":         {2018, "sim"},
		"Intel(R) Celeron(R) CPU  N3060  @ 1.60GHz":       {2015, "não"},
		"Intel(R) Celeron(R) N4020 CPU @ 1.10GHz":         {2018, "sim"},
		"Intel(R) Celeron(R) CPU  J1800  @ 2.41GHz":       {2013, "não"},
		"Intel(R) N100": {2023, "sim"},
		"Intel(R) Xeon(R) CPU E3-1225 v5 @ 3.30GHz":     {0, "?"},
		"AMD Ryzen 5 5600G with Radeon Graphics":        {2021, "sim"},
		"AMD Ryzen 5 PRO 4650G with Radeon Graphics":    {2020, "sim"},
		"AMD Ryzen 7 1700 Eight-Core Processor":         {2017, "não"},
		"AMD Ryzen 5 2500U with Radeon Vega Mobile Gfx": {2018, "?"},
		"AMD Ryzen 5 2600 Six-Core Processor":           {2018, "sim"},
		"AMD FX(tm)-6300 Six-Core Processor":            {2013, "não"},
		"AMD PRO A10-8750B R7, 12 Compute Cores 4C+8G":  {2013, "não"},
		"AMD Phenom(tm) II X4 B95 Processor":            {2013, "não"},
		"Apple M2":                                      {2022, "?"},
		"Common KVM processor":                          {0, "?"},
		"":                                              {0, "?"},
	} {
		got := ParseCPU(nome)
		w := "?"
		if got.Known {
			w = map[bool]string{true: "sim", false: "não"}[got.Win11]
		}
		if got.Year != c.ano || w != c.win11 {
			t.Errorf("%q: %d %s, quero %d %s", nome, got.Year, w, c.ano, c.win11)
		}
	}
}

func TestDiscos(t *testing.T) {
	for m, quer := range map[string]string{"ST1000DM010-2EP102": "HDD", "ST500LM021-1KJ152": "HDD", "WDC WD10EZEX-08WN4A0": "HDD", "TOSHIBA MQ01ABD100": "HDD", "TOSHIBA DT01ACA050": "HDD", "HGST HTS545050A7E680": "HDD", "Hitachi HDS721050CLA362": "HDD",
		"WDC WDS240G2G0A-00JH30": "SSD", "KINGSTON SA400S37240G": "SSD", "CT240BX500SSD1": "SSD", "Samsung SSD 870 EVO 500GB": "SSD", "SAMSUNG MZ7LN256HAJQ-000H1": "", "SanDisk SD8SN8U256G1002": "SSD", "TOSHIBA KBG40ZNV256G": "", "Disco Qualquer": "", "": ""} {
		if got := DiskKind(m, "SATA"); got != quer {
			t.Errorf("%q: %q, quero %q", m, got, quer)
		}
	}
	if DiskKind("TOSHIBA KBG40ZNV256G", "NVMe") != "SSD" {
		t.Error("NVMe é sempre SSD")
	}
}

func TestRecomendacao(t *testing.T) {
	agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	const novo, velho = "12th Gen Intel(R) Core(TM) i5-12400", "Intel(R) Core(TM) i5-6500 CPU @ 3.20GHz"
	base := Facts{Windows: true, OSName: "Windows 11 Pro", CPU: novo, Memory: 16 << 30, TPM: "2.0", Disk: "SSD", LastSeen: agora}
	com := func(f func(*Facts)) Facts { x := base; f(&x); return x }
	for nome, c := range map[string]struct {
		f     Facts
		quer  Verdict
		parts []Part
		texto string
	}{
		"novo":                      {base, Keep, nil, ""},
		"não aceita o 11":           {com(func(f *Facts) { f.OSName, f.CPU, f.Disk = "Microsoft Windows 10 Pro", velho, "HDD" }), Replace, nil, "Não aceita o Windows 11, e o Windows 10 não recebe"},
		"aceita, com disco lento":   {com(func(f *Facts) { f.OSName, f.CPU, f.Disk = "Windows 10 Pro", "Intel(R) Core(TM) i5-10500", "HDD" }), Upgrade, []Part{PartSSD}, "O disco é mecânico"},
		"pouca memória":             {com(func(f *Facts) { f.Memory = 4095 << 20 }), Upgrade, []Part{PartMemory}, "Tem 4 GB de memória"},
		"8 GB com vídeo na conta":   {com(func(f *Facts) { f.Memory = 7900 << 20 }), Keep, nil, ""},
		"velho demais":              {com(func(f *Facts) { f.CPU = "Intel(R) Core(TM) i5-4570" }), Replace, nil, "O processador é de 2013"},
		"cansado e caindo":          {com(func(f *Facts) { f.CPU, f.Falls = "Intel(R) Core(TM) i5-9500", 2 }), Replace, nil, "Caiu 2 vezes em 7 dias"},
		"cansado sem problema":      {com(func(f *Facts) { f.CPU = "Intel(R) Core(TM) i5-9500" }), Keep, nil, "O processador é de 2019"},
		"cansado, lento pelo disco": {com(func(f *Facts) { f.CPU, f.Disk, f.BootSeconds = "Intel(R) Core(TM) i5-9500", "HDD", 400 }), Upgrade, []Part{PartSSD}, "Demora 6 min para ligar"},
		"novo caindo":               {com(func(f *Facts) { f.Falls = 2 }), Keep, nil, "Caiu 2 vezes"},
		"bateria":                   {com(func(f *Facts) { f.Battery = 30 }), Upgrade, []Part{PartBattery}, "segura 30%"},
		"disco morrendo":            {com(func(f *Facts) { f.DiskFailing = true }), Upgrade, []Part{PartSSD}, "vai falhar"},
		"parado":                    {com(func(f *Facts) { f.CPU, f.Disk, f.LastSeen = velho, "HDD", agora.AddDate(0, 0, -40) }), Idle, nil, "Sem contato há 40 dias"},
		"TPM desligado":             {com(func(f *Facts) { f.OSName, f.TPM = "Windows 10 Pro", "nenhum" }), Keep, nil, "veja se está desligado na BIOS"},
		"servidor":                  {com(func(f *Facts) { f.OSName, f.CPU = "Windows Server 2019 Standard", "Intel(R) Core(TM) i7-7700" }), Keep, nil, "O processador é de 2017"},
		"sem inventário":            {Facts{LastSeen: agora}, Unknown, nil, ""},
	} {
		got := Judge(c.f, agora)
		if got.Verdict != c.quer || !slices.Equal(got.Parts, c.parts) || !strings.Contains(strings.Join(got.Reasons, "; "), c.texto) || c.texto == "" && len(got.Reasons) > 0 {
			t.Errorf("%s: %+v", nome, got)
		}
	}
	pior, menos := Judge(com(func(f *Facts) { f.OSName, f.CPU, f.Falls = "Windows 10 Pro", velho, 3 }), agora), Judge(com(func(f *Facts) { f.CPU = velho }), agora)
	if pior.Weight <= menos.Weight {
		t.Errorf("quem tem mais motivos vem antes: %d %d", pior.Weight, menos.Weight)
	}
	for _, v := range Verdicts {
		if v.Label() == "" {
			t.Errorf("%s sem nome", v)
		}
	}
}
