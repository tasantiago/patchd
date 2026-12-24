package diagnose

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A demora para ligar e as quedas, num computador e no parque (docs/lentidao.md).

// A partir de quando a partida é demorada.
const (
	BootSlow     = 2 * 60 // s: vale olhar
	BootVerySlow = 5 * 60 // s: explica um chamado
)

// BootTime: "45 s", "2 min 10 s".
func BootTime(seconds int) string {
	if seconds < 60 {
		return fmt.Sprintf("%d s", seconds)
	}
	if s := seconds % 60; s != 0 && seconds < 600 {
		return fmt.Sprintf("%d min %d s", seconds/60, s)
	}
	return fmt.Sprintf("%d min", seconds/60)
}

// BootCause: o que atrasou, como se lê.
func BootCause(s protocol.DiagBootSlow) string {
	switch s.Kind {
	case protocol.BootSlowPolicy:
		return strings.TrimSpace("políticas de grupo " + s.Name)
	case protocol.BootSlowProfile:
		return "carregar o perfil da pessoa"
	case protocol.BootSlowService:
		return "serviço " + s.Name
	case protocol.BootSlowDriver:
		return "driver ou dispositivo " + s.Name
	case protocol.BootSlowSystem:
		return strings.TrimSpace("o próprio Windows " + s.Name)
	}
	return cmp.Or(s.Name, "um programa")
}

// bootAdvice: o próximo passo, pelo que mais atrasa.
func bootAdvice(kind string) string {
	switch kind {
	case protocol.BootSlowApp:
		return "Tire do início automático o programa que não precisa abrir com o computador (Gerenciador de Tarefas › Inicializar)."
	case protocol.BootSlowPolicy:
		return "Veja as políticas de grupo: mapear pasta ou impressora de um servidor que não responde segura a partida."
	case protocol.BootSlowProfile:
		return "O perfil da pessoa está pesado: veja o tamanho da Área de Trabalho e dos Documentos, e se eles moram num servidor."
	case protocol.BootSlowDriver:
		return "Atualize o driver, ou tire o dispositivo para testar."
	case protocol.BootSlowService:
		return "Veja se o serviço apontado precisa iniciar junto com o computador."
	}
	return "Veja a saúde do disco e o que abre com o computador."
}

func judgeBoot(d protocol.Diagnosis, add adder) {
	b := d.Boot
	if b == nil || b.Typical <= 0 {
		return
	}
	const area = "Partida"
	title := "Liga em " + BootTime(b.Typical)
	var parts []string
	if b.Samples > 1 {
		parts = append(parts, fmt.Sprintf("a do meio, em %d partidas; a última levou %s", b.Samples, BootTime(b.Seconds)))
	}
	if b.Desktop > 0 {
		parts = append(parts, "a área de trabalho aparece em "+BootTime(b.Desktop))
	}
	if b.Typical < BootSlow {
		add(LevelOK, area, title, strings.Join(parts, "; "), "")
		return
	}
	var slow []string
	for _, s := range b.Slow[:min(len(b.Slow), 4)] {
		slow = append(slow, fmt.Sprintf("%s (%s)", BootCause(s), BootTime(s.Seconds)))
	}
	do := bootAdvice("")
	if len(slow) > 0 {
		parts, do = append(parts, "o que mais atrasa: "+strings.Join(slow, ", ")), bootAdvice(b.Slow[0].Kind)
	}
	if slices.ContainsFunc(d.DiskHealth, func(h protocol.DiagDisk) bool { return h.Kind == "HDD" }) {
		do += " O disco é mecânico: um SSD resolve mais do que qualquer ajuste."
	}
	level := LevelWarn
	if b.Typical >= BootVerySlow {
		level = LevelError
	}
	add(level, area, "Demora para ligar: "+BootTime(b.Typical), strings.Join(parts, "; "), do)
}

// mergeVersions junta as versões do mesmo programa: num computador só, uma linha basta.
func mergeVersions(list []protocol.DiagCrash) []protocol.DiagCrash {
	var out []protocol.DiagCrash
	for _, c := range list {
		i := slices.IndexFunc(out, func(o protocol.DiagCrash) bool { return o.Kind == c.Kind && strings.EqualFold(o.Name, c.Name) })
		if i < 0 {
			out = append(out, c)
			continue
		}
		o := &out[i]
		o.Count += c.Count
		if c.Last.After(o.Last) {
			o.Last, o.Version, o.Detail = c.Last, c.Version, c.Detail
		}
	}
	return out
}

// Reading: a última leitura de um computador.
type Reading struct {
	ID string
	protocol.Experience
}

// Cause: algo que atrasa a partida em vários computadores.
type Cause struct {
	Kind, Name string
	Computers  int
	Seconds    int // em média, onde aparece
}

// Causes: o que mais atrasa as partidas do parque, pelo tempo somado de todos.
func Causes(list []Reading) []Cause {
	var out []Cause
	total := map[string]int{}
	key := func(kind, name string) string { return kind + "\x00" + strings.ToLower(name) }
	at := map[string]int{}
	for _, r := range list {
		if r.Boot == nil {
			continue
		}
		for _, s := range r.Boot.Slow {
			k := key(s.Kind, s.Name)
			if _, ok := at[k]; !ok {
				at[k] = len(out)
				out = append(out, Cause{Kind: s.Kind, Name: s.Name})
			}
			out[at[k]].Computers++
			total[k] += s.Seconds
		}
	}
	for i := range out {
		out[i].Seconds = total[key(out[i].Kind, out[i].Name)] / out[i].Computers
	}
	slices.SortStableFunc(out, func(a, b Cause) int {
		return cmp.Or(cmp.Compare(b.Seconds*b.Computers, a.Seconds*a.Computers), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// Text: o que é, como se lê.
func (c Cause) Text() string { return BootCause(protocol.DiagBootSlow{Kind: c.Kind, Name: c.Name}) }

// Time: o atraso, como se lê.
func (c Cause) Time() string { return BootTime(c.Seconds) }

// Program: um programa que fecha sozinho ou para de responder no parque, em 7 dias.
type Program struct {
	Name      string
	Computers []string // os ids
	Crashes   int      // fechou sozinho
	Hangs     int      // parou de responder
	Last      time.Time
	Versions  []ProgramVersion // da que mais cai para a que menos cai
	Detail    string           // o componente em que mais cai
}

// ProgramVersion: uma versão dele.
type ProgramVersion struct {
	Version   string
	Computers int
	Times     int
}

// OnlyVersion: todas as quedas, em três computadores ou mais, vieram de uma versão só: é nela o defeito.
func (p Program) OnlyVersion() string {
	if len(p.Versions) == 1 && len(p.Computers) >= 3 {
		return p.Versions[0].Version
	}
	return ""
}

// Programs: os programas que caem no parque; os que atingem mais computadores primeiro.
func Programs(list []Reading) []Program {
	type tally struct {
		p        Program
		versions map[string]map[string]int // versão → computador → vezes
		details  map[string]int
	}
	all := map[string]*tally{}
	for _, r := range list {
		for _, c := range r.Crashes {
			if c.Kind != protocol.DiagCrashApp && c.Kind != protocol.DiagCrashHang || c.Name == "" {
				continue
			}
			k := strings.ToLower(c.Name)
			t := all[k]
			if t == nil {
				t = &tally{p: Program{Name: c.Name}, versions: map[string]map[string]int{}, details: map[string]int{}}
				all[k] = t
			}
			if !slices.Contains(t.p.Computers, r.ID) {
				t.p.Computers = append(t.p.Computers, r.ID)
			}
			if c.Kind == protocol.DiagCrashHang {
				t.p.Hangs += c.Count
			} else {
				t.p.Crashes += c.Count
			}
			if c.Last.After(t.p.Last) {
				t.p.Last = c.Last
			}
			if t.versions[c.Version] == nil {
				t.versions[c.Version] = map[string]int{}
			}
			t.versions[c.Version][r.ID] += c.Count
			if c.Detail != "" {
				t.details[c.Detail] += c.Count
			}
		}
	}
	out := make([]Program, 0, len(all))
	for _, t := range all {
		for v, by := range t.versions {
			x := ProgramVersion{Version: v, Computers: len(by)}
			for _, n := range by {
				x.Times += n
			}
			t.p.Versions = append(t.p.Versions, x)
		}
		slices.SortFunc(t.p.Versions, func(a, b ProgramVersion) int {
			return cmp.Or(cmp.Compare(b.Computers, a.Computers), cmp.Compare(b.Times, a.Times), cmp.Compare(a.Version, b.Version))
		})
		top := 0
		for d, n := range t.details {
			if n > top || n == top && d < t.p.Detail {
				t.p.Detail, top = d, n
			}
		}
		out = append(out, t.p)
	}
	slices.SortFunc(out, func(a, b Program) int {
		return cmp.Or(cmp.Compare(len(b.Computers), len(a.Computers)), cmp.Compare(b.Crashes+b.Hangs, a.Crashes+a.Hangs), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// Falls: as quedas do próprio computador (tela azul, desligar sozinho três vezes ou mais, calor, disco),
// como se leem; vazio: nenhuma. weight ordena: a mais grave e a que mais se repete primeiro.
func Falls(e protocol.Experience) (texts []string, weight int) {
	for _, c := range e.Crashes {
		label, w := "", 0
		switch {
		case c.Kind == protocol.DiagCrashSystem:
			label, w = "tela azul "+c.Name, 100
			if c.Name == "" { // o Linux e o Mac não têm tela azul nem código
				label = "o sistema caiu"
			}
			if s := bugcheck[c.Name]; s != "" {
				label += " (" + s + ")"
			}
		case c.Kind == protocol.DiagCrashHeat:
			label, w = "desligou por calor", 100
		case c.Kind == protocol.DiagCrashDisk || c.Kind == protocol.DiagCrashFiles:
			label, w = "erro no disco", 50
		case c.Kind == protocol.DiagCrashPower && c.Count >= 3:
			label, w = "desligou sem encerrar", 10
		default:
			continue
		}
		texts = append(texts, label+", "+plural(c.Count, "vez", "vezes"))
		weight += w * c.Count
	}
	return texts, weight
}
