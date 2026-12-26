// Package renewal diz quais computadores trocar primeiro, quais só precisam de uma peça e quais estão parados (docs/renovacao.md). Junta o que o
// patchd já sabe do hardware; cada decisão vem com os motivos, para quem assina o pedido de compra conferir.
package renewal

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// oldYears: com esta idade, a peça de reposição some e o conserto não compensa.
	oldYears = 10
	// tiredYears: com esta, um computador que dá problema já não vale o conserto.
	tiredYears = 7
	// lowMemory: menos que isto (8 GB, com a folga do vídeo) trava com o navegador e o editor abertos.
	lowMemory = 7 << 30
	// IdleDays: sem contato há isto, ninguém está usando.
	IdleDays   = 30
	badBattery = 50 // % da carga de nova
	slowBoot   = 180
)

// Verdict é a recomendação.
type Verdict string

const (
	Replace Verdict = "trocar"
	Upgrade Verdict = "melhorar" // uma peça resolve
	Idle    Verdict = "parado"
	Keep    Verdict = "manter"
	Unknown Verdict = "sem-dados"
)

// Verdicts: na ordem da tela.
var Verdicts = []Verdict{Replace, Upgrade, Idle, Keep, Unknown}

// Label: como se lê.
func (v Verdict) Label() string {
	return map[Verdict]string{Replace: "Trocar", Upgrade: "Uma peça resolve", Idle: "Parado", Keep: "Manter", Unknown: "Sem dados"}[v]
}

// Part é uma peça a comprar.
type Part string

const (
	PartSSD     Part = "SSD"
	PartMemory  Part = "memória"
	PartBattery Part = "bateria"
)

// Facts é o que se sabe de um computador.
type Facts struct {
	Windows     bool
	OSName      string
	CPU         string
	Memory      uint64
	TPM         string // "2.0", "1.2", "nenhum"; vazio: não se sabe
	Disk        string // o do sistema: "HDD", "SSD" ou vazio
	DiskFailing bool
	Battery     int // % da carga de nova; 0: não se sabe, ou não tem
	BootSeconds int // a partida do meio; 0: não se sabe
	Falls       int // quedas do próprio computador em 7 dias (tela azul, calor, disco)
	LastSeen    time.Time
}

// Result é a recomendação para um computador.
type Result struct {
	Verdict Verdict
	Year    int // do processador; 0: não se sabe
	Reasons []string
	Parts   []Part
	Weight  int // quem pesa mais vem antes
}

// Judge decide o que fazer com um computador.
func Judge(f Facts, now time.Time) Result {
	c := ParseCPU(f.CPU)
	r := Result{Year: c.Year, Verdict: Keep}
	why := func(weight int, format string, args ...any) {
		r.Weight += weight
		r.Reasons = append(r.Reasons, fmt.Sprintf(format, args...))
	}
	age := 0
	if c.Year > 0 {
		age = now.Year() - c.Year
	}
	replace, trouble := age >= oldYears, false
	before11 := f.Windows && strings.Contains(f.OSName, "Windows") && !strings.Contains(f.OSName, "Windows 11") && !strings.Contains(f.OSName, "Server")
	if before11 && c.Known && !c.Win11 {
		replace = true
		why(30, "Não aceita o Windows 11, e o %s não recebe mais correções gratuitas", shortWindows(f.OSName))
	}
	if age >= tiredYears {
		why(2*min(age, 16), "O processador é de %d", c.Year)
	}
	if f.Falls > 0 {
		trouble = true
		why(10, "Caiu %s em 7 dias", times(f.Falls))
	}
	if f.DiskFailing {
		trouble = true
		why(12, "O disco avisa que vai falhar")
		r.Parts = append(r.Parts, PartSSD)
	} else if f.Disk == "HDD" {
		why(6, "O disco é mecânico")
		r.Parts = append(r.Parts, PartSSD)
	}
	if f.Memory > 0 && f.Memory < lowMemory {
		why(5, "Tem %d GB de memória", int(math.Ceil(float64(f.Memory)/(1<<30))))
		r.Parts = append(r.Parts, PartMemory)
	}
	if f.BootSeconds >= slowBoot {
		why(4, "Demora %d min para ligar", f.BootSeconds/60)
		trouble = trouble || f.Disk == "SSD" // com o disco mecânico, a culpa é dele, e a peça resolve
	}
	if f.Battery > 0 && f.Battery < badBattery {
		why(2, "A bateria segura %d%% da carga de nova", f.Battery)
		r.Parts = append(r.Parts, PartBattery)
	}
	if before11 && c.Known && c.Win11 && (f.TPM == "1.2" || f.TPM == "nenhum") {
		why(0, "O processador aceita o Windows 11, mas o TPM 2.0 não aparece: veja se está desligado na BIOS")
	}
	switch {
	case !f.LastSeen.IsZero() && now.Sub(f.LastSeen) >= IdleDays*24*time.Hour:
		r.Verdict = Idle
		r.Reasons = append([]string{fmt.Sprintf("Sem contato há %d dias", int(now.Sub(f.LastSeen).Hours()/24))}, r.Reasons...)
		r.Parts = nil
	case replace || age >= tiredYears && trouble:
		r.Verdict = Replace
		r.Parts = nil // não se compra peça para o que vai sair
	case len(r.Parts) > 0:
		r.Verdict = Upgrade
	case f.CPU == "" && f.Memory == 0:
		r.Verdict = Unknown
	}
	return r
}

func times(n int) string {
	if n == 1 {
		return "1 vez"
	}
	return fmt.Sprintf("%d vezes", n)
}

// shortWindows: "Microsoft Windows 10 Pro" vira "Windows 10".
func shortWindows(name string) string {
	f := strings.Fields(strings.TrimPrefix(name, "Microsoft "))
	return strings.Join(f[:min(len(f), 2)], " ")
}
