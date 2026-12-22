package diag

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Quanto o computador demora para ligar (docs/lentidao.md), pelo que o próprio sistema mediu.

const slowStep = 3 * time.Second // menos que isso não explica demora nenhuma

// bootSlowKind: os números de evento em que o Windows aponta o que atrasou a partida.
var bootSlowKind = map[int64]string{101: protocol.BootSlowApp, 102: protocol.BootSlowDriver, 103: protocol.BootSlowService, 107: protocol.BootSlowPolicy, 108: protocol.BootSlowPolicy, 109: protocol.BootSlowDriver}

func ms(s string) time.Duration {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 || n > int64(24*time.Hour/time.Millisecond) {
		return 0
	}
	return time.Duration(n) * time.Millisecond
}

func seconds(d time.Duration) int { return int(d.Round(time.Second) / time.Second) }

func middle(l []time.Duration) time.Duration {
	if len(l) == 0 {
		return 0
	}
	l = slices.Clone(l)
	slices.Sort(l)
	return l[(len(l)-1)/2]
}

// winBoot junta as partidas que o Windows mediu (evento 100) e o que ele apontou como demorado (101 a
// 110). A partida logo depois de instalar atualizações demora sempre: só conta quando não há outra. nil:
// nenhuma medida.
func winBoot(boots, slow []winEvent) *protocol.DiagBoot {
	boots = slices.DeleteFunc(slices.Clone(boots), func(e winEvent) bool { return e.ID != 100 || ms(e.Named["BootTime"]) == 0 })
	if normal := slices.DeleteFunc(slices.Clone(boots), func(e winEvent) bool { return strings.EqualFold(e.Named["BootIsRebootAfterInstall"], "true") }); len(normal) > 0 {
		boots = normal
	}
	if len(boots) == 0 {
		return nil
	}
	slices.SortFunc(boots, func(a, b winEvent) int { return b.At.Compare(a.At) })
	boots = boots[:min(len(boots), protocol.MaxDiagBoots)]
	var total, desktop []time.Duration
	var set slowSet
	starts := map[string]bool{}
	for _, e := range boots {
		total, desktop = append(total, ms(e.Named["BootTime"])), append(desktop, ms(e.Named["MainPathBootTime"]))
		set.add(protocol.BootSlowProfile, "", ms(e.Named["BootUserProfileProcessingTime"]))
		starts[e.Named["BootStartTime"]] = true
	}
	for _, e := range slow {
		// StartTime é o da partida: é o que liga o atraso a uma das medidas acima.
		if e.ID < 101 || e.ID > 110 || !starts[e.Named["StartTime"]] {
			continue
		}
		kind := cmp.Or(bootSlowKind[e.ID], protocol.BootSlowSystem)
		name := cmp.Or(e.Named["FriendlyName"], e.Named["Name"])
		if kind == protocol.BootSlowPolicy {
			name = map[int64]string{107: "do computador", 108: "da pessoa"}[e.ID]
		}
		set.add(kind, name, ms(e.Named["TotalTime"]))
	}
	return &protocol.DiagBoot{Seconds: seconds(total[0]), Typical: seconds(middle(total)), Desktop: seconds(middle(desktop)), Samples: len(boots), Last: boots[0].At, Slow: set.list()}
}

// slowSet junta o que atrasou, por tipo e nome.
type slowSet struct {
	items []protocol.DiagBootSlow
	total []time.Duration
}

func (s *slowSet) add(kind, name string, took time.Duration) {
	if took < slowStep {
		return
	}
	i := slices.IndexFunc(s.items, func(x protocol.DiagBootSlow) bool { return x.Kind == kind && strings.EqualFold(x.Name, name) })
	if i < 0 {
		i = len(s.items)
		s.items, s.total = append(s.items, protocol.DiagBootSlow{Kind: kind, Name: name}), append(s.total, 0)
	}
	s.items[i].Count++
	s.total[i] += took
}

// list: o que mais pesou no conjunto das partidas vem primeiro.
func (s *slowSet) list() []protocol.DiagBootSlow {
	order := make([]int, len(s.items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(s.total[b], s.total[a]) })
	var out []protocol.DiagBootSlow
	for _, i := range order {
		x := s.items[i]
		x.Seconds = seconds(s.total[i] / time.Duration(x.Count))
		out = append(out, x)
	}
	return out[:min(len(out), protocol.MaxDiagBootSlow)]
}

// --- systemd --------------------------------------------------------------------------

var (
	systemdTotal = regexp.MustCompile(`(?m)^Startup finished in .* = ([0-9][0-9a-z. ]*)`)
	systemdStep  = regexp.MustCompile(`([A-Za-z0-9_][A-Za-z0-9@_.\\:-]*)\.(service|mount|device) @[0-9][0-9a-z. ]* \+([0-9][0-9a-z. ]*)`)
	systemdPart  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)(ms|us|min|s|h)`)
)

// systemdSpan: "1min 24.300s".
func systemdSpan(s string) time.Duration {
	var d time.Duration
	for _, m := range systemdPart.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseFloat(m[1], 64)
		unit := map[string]time.Duration{"us": time.Microsecond, "ms": time.Millisecond, "s": time.Second, "min": time.Minute, "h": time.Hour}[m[2]]
		if n > 1e6 {
			return 0
		}
		d += time.Duration(n * float64(unit))
	}
	return d
}

func parseSystemdBoot(total, chain string) *protocol.DiagBoot {
	m := systemdTotal.FindStringSubmatch(total)
	if m == nil {
		return nil
	}
	d := systemdSpan(m[1])
	if d <= 0 {
		return nil
	}
	var set slowSet
	for _, l := range strings.Split(chain, "\n") {
		if x := systemdStep.FindStringSubmatch(l); x != nil {
			kind := protocol.BootSlowService
			if x[2] != "service" {
				kind = protocol.BootSlowDriver
			}
			set.add(kind, x[1], systemdSpan(x[3]))
		}
	}
	return &protocol.DiagBoot{Seconds: seconds(d), Typical: seconds(d), Samples: 1, Slow: set.list()}
}
