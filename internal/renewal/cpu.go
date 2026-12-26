package renewal

import (
	"regexp"
	"strconv"
	"strings"
)

// CPU é o que o nome do processador diz.
type CPU struct {
	Year int // do lançamento da geração; 0: não se sabe
	// Win11: está na lista de processadores do Windows 11. Known falso: não dá para dizer pelo nome.
	Win11, Known bool
}

var (
	marks       = strings.NewReplacer("(R)", "", "(TM)", "", "(r)", "", "(tm)", " ")
	intelCore   = regexp.MustCompile(`(?i)\bi[3579]-(\d{3,5})([A-Z]{0,2})`)
	intelUltra  = regexp.MustCompile(`(?i)\bcore (?:ultra )?[3579] (?:processor )?\d{3}`)
	intelSmallG = regexp.MustCompile(`(?i)\b(?:pentium|celeron)\b.*\bG(\d{3,4})`)
	intelSmallN = regexp.MustCompile(`(?i)\b(?:pentium|celeron|processor|intel)\b.*\b[NJ](\d{2,4})\b`)
	intelOld    = regexp.MustCompile(`(?i)\bcore ?2\b|\bpentium (?:dual|d|4)\b|\bceleron (?:dual|d|m)\b|\batom\b`)
	ryzen       = regexp.MustCompile(`(?i)\bryzen(?: threadripper)?(?: ai)?(?: \d)?(?: pro)? (\d)\d{2,3}([A-Z]{0,2})`)
	amdOld      = regexp.MustCompile(`(?i)\bfx ?-|\bphenom|\bathlon (?:ii|64|x2|x4)|\ba(?:4|6|8|10|12)[- ](?:pro[- ])?\d{4}|\bsempron|\bturion|\be[12]-\d{4}`)
	apple       = regexp.MustCompile(`(?i)\bapple m(\d)`)
)

// Os anos de cada geração.
var (
	intelYears = map[int]int{1: 2010, 2: 2011, 3: 2012, 4: 2013, 5: 2015, 6: 2015, 7: 2017, 8: 2018, 9: 2019, 10: 2020, 11: 2021, 12: 2022, 13: 2023, 14: 2024}
	smallYears = map[byte]int{'1': 2012, '2': 2012, '3': 2013, '4': 2015, '5': 2018, '6': 2020, '7': 2022}
	ryzenYears = map[string]int{"1": 2017, "2": 2018, "3": 2019, "4": 2020, "5": 2021, "6": 2022, "7": 2023, "8": 2024, "9": 2025}
	appleYears = map[string]int{"1": 2020, "2": 2022, "3": 2023, "4": 2024, "5": 2025}
)

// ParseCPU lê o nome do processador como o sistema o mostra ("Intel(R) Core(TM) i5-8500 CPU @ 3.00GHz").
func ParseCPU(model string) CPU {
	c := parseCPU(model)
	c.Win11 = c.Win11 && c.Known
	return c
}

func parseCPU(model string) CPU {
	s := strings.Join(strings.Fields(marks.Replace(model)), " ")
	if m := intelCore.FindStringSubmatch(s); m != nil {
		n, gen := m[1], 1
		switch {
		case len(n) == 5, len(n) == 4 && n[0] == '1': // i7-10700, i5-1135G7
			gen, _ = strconv.Atoi(n[:2])
		case len(n) == 4:
			gen, _ = strconv.Atoi(n[:1])
		}
		c := CPU{Year: intelYears[gen], Win11: gen >= 8, Known: intelYears[gen] != 0}
		// Exceções da lista: o i7-7820HQ (em alguns modelos) e os da linha X da 7ª geração.
		if gen == 7 && (n == "7820" || strings.HasPrefix(strings.ToUpper(m[2]), "X")) {
			c.Known = false
		}
		return c
	}
	if intelUltra.MatchString(s) {
		return CPU{Year: 2024, Win11: true, Known: true}
	}
	if m := intelSmallG.FindStringSubmatch(s); m != nil {
		year := smallYears[m[1][0]]
		if len(m[1]) == 3 {
			year = 2011
		} else if strings.HasPrefix(m[1], "49") {
			year = 2018
		}
		return CPU{Year: year, Win11: year >= 2018, Known: year != 0}
	}
	if m := intelSmallN.FindStringSubmatch(s); m != nil {
		switch n := m[1]; {
		case len(n) < 4: // N95, N100, N200
			return CPU{Year: 2023, Win11: true, Known: true}
		case n[0] >= '4':
			return CPU{Year: 2018, Win11: true, Known: true}
		case n[0] == '3':
			return CPU{Year: 2015, Known: true}
		}
		return CPU{Year: 2013, Known: true}
	}
	if m := ryzen.FindStringSubmatch(s); m != nil {
		c := CPU{Year: ryzenYears[m[1]], Win11: m[1] != "1", Known: ryzenYears[m[1]] != 0}
		// Os 2000 com vídeo (2200G, 2500U) são da primeira geração por dentro, e a lista só tem parte deles.
		if m[1] == "2" && strings.ContainsAny(strings.ToUpper(m[2]), "GU") {
			c.Known = false
		}
		return c
	}
	if m := apple.FindStringSubmatch(s); m != nil {
		return CPU{Year: appleYears[m[1]]}
	}
	switch {
	case intelOld.MatchString(s):
		return CPU{Year: 2008, Known: true}
	case amdOld.MatchString(s):
		return CPU{Year: 2013, Known: true}
	}
	return CPU{}
}

var (
	hddModel = regexp.MustCompile(`(?i)^(?:ata )?(?:st\d{3,}[a-z]{2}|(?:wdc )?wd\d{2,}|(?:toshiba )?(?:dt0|mq0|mk\d|md0|mg0|hdw)|hgst|hitachi|hts\d|hds\d|maxtor|(?:samsung )?h[dm]\d{3})`)
	ssdModel = regexp.MustCompile(`(?i)ssd|nvme|solid state|^(?:wdc )?wds\d|^kingston s|^ct\d+|^crucial|^sandisk|\bmz[-n]|^adata su|^patriot|^hfs|^skhynix|^micron`)
)

// DiskKind: "HDD" (mecânico), "SSD", ou vazio quando o modelo não deixa claro. bus é o que o Windows diz do barramento.
func DiskKind(model, bus string) string {
	m := strings.TrimSpace(model)
	switch {
	case strings.EqualFold(bus, "NVMe") || ssdModel.MatchString(m):
		return "SSD"
	case hddModel.MatchString(m):
		return "HDD"
	}
	return ""
}
