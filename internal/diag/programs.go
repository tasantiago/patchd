package diag

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"
)

// Program é um programa como a pessoa o vê: o navegador tem dezenas de processos, e ela abriu um só.
type Program struct {
	Name   string  // chrome.exe, firefox
	CPU    float64 // % da máquina inteira, na janela da leitura
	Memory uint64  // o que é só dele, quando o sistema diz; senão, o que ocupa
	Count  int     // processos
	Mine   bool    // da pessoa, e não do sistema
}

// programsGap: mais do que o do diagnóstico: a soma de muitos processos oscila.
const programsGap = 2 * time.Second

// Programs lê o que pesa agora, somado por programa, o maior em memória na frente. Sem os que não pesam nada.
func Programs(ctx context.Context) ([]Program, error) {
	before, err := readProcesses(ctx)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	select {
	case <-time.After(programsGap):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	after, err := readProcesses(ctx)
	if err != nil {
		return nil, err
	}
	return byProgram(before, after, time.Since(start), cpuCount()), nil
}

func byProgram(before, after []proc, window time.Duration, cpus int) []Program {
	prev := map[int64]proc{}
	for _, p := range before {
		prev[p.pid] = p
	}
	sum := map[string]*Program{}
	for _, p := range after {
		name, _, _ := strings.Cut(p.name, " Helper") // "Google Chrome Helper (Renderer)", no Mac
		if strings.HasPrefix(name, "kworker/") {     // o núcleo do Linux
			name = "kworker"
		}
		key := strings.ToLower(name)
		g := sum[key]
		if g == nil {
			g = &Program{Name: name}
			sum[key] = g
		}
		g.Count++
		g.Mine = g.Mine || p.mine
		g.CPU += usage(p, prev, window, cpus)
		g.Memory += cmp.Or(p.own, p.mem)
	}
	out := make([]Program, 0, len(sum))
	for _, g := range sum {
		if g.CPU = math.Round(min(g.CPU, 100)*10) / 10; g.CPU >= 0.5 || g.Memory >= 1<<20 {
			out = append(out, *g)
		}
	}
	slices.SortFunc(out, func(a, b Program) int {
		return cmp.Or(cmp.Compare(b.Memory, a.Memory), strings.Compare(a.Name, b.Name))
	})
	return out
}
