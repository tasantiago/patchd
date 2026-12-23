package diag

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// "A rede cai toda hora" (docs/diagnostico.md): os sistemas já anotam cada vez que a rede some e volta; aqui se conta.
// Só conta a que caiu e voltou logo, na mesma rede: quem tirou o notebook do lugar demora mais. Suspender, desligar e
// desligar o Wi-Fi de propósito também não contam.

const (
	dropWindow = protocol.DiagDropDays * 24 * time.Hour
	dropBack   = 10 * time.Minute // voltou depois disto: a pessoa saiu do lugar
	powerNear  = 2 * time.Minute  // o sistema leva um tempo para anotar que suspendeu
	dropLimit  = 10 * time.Second // o prazo da leitura, dentro do bloco da rede
)

// linkEvent é uma placa que ficou sem rede (up falso) ou voltou.
type linkEvent struct {
	at   time.Time
	name string // a rede, ou a placa
	up   bool
}

// powerEvent é o computador suspendendo ou desligando (leaving), ou voltando.
type powerEvent struct {
	at      time.Time
	leaving bool
}

// asleep: entre from e to o computador suspendeu, desligou ou voltou, ou já estava suspenso.
func asleep(power []powerEvent, from, to time.Time) bool {
	last := powerEvent{}
	for _, p := range power { // em ordem
		if p.at.After(from.Add(-powerNear)) && p.at.Before(to.Add(powerNear)) {
			return true
		}
		if !p.at.After(from) {
			last = p
		}
	}
	return last.leaving
}

// countDrops junta as quedas.
func countDrops(links []linkEvent, power []powerEvent) *protocol.DiagDrops {
	slices.SortStableFunc(links, func(a, b linkEvent) int { return a.at.Compare(b.at) })
	slices.SortStableFunc(power, func(a, b powerEvent) int { return a.at.Compare(b.at) })
	out := &protocol.DiagDrops{}
	for i, e := range links {
		if e.up {
			continue
		}
		j := slices.IndexFunc(links[i+1:], func(x linkEvent) bool { return x.up && x.name == e.name })
		if j < 0 {
			continue
		}
		back := links[i+1+j].at
		if back.Sub(e.at) > dropBack || slices.ContainsFunc(links[i+1:i+1+j], func(x linkEvent) bool { return !x.up && x.name == e.name }) {
			continue // demorou, ou é a mesma queda anotada duas vezes
		}
		if asleep(power, e.at, back) {
			continue
		}
		out.Count++
		out.List = append(out.List, protocol.DiagDrop{At: e.at, Seconds: int(back.Sub(e.at).Round(time.Second) / time.Second), Name: e.name})
	}
	slices.Reverse(out.List)
	return out
}

// Os eventos do Windows. A rede conectou (10000) e desconectou (10001), no log do NetworkProfile, que vale para
// qualquer placa; e os de energia, no do sistema.
const (
	winLinkLog    = "Microsoft-Windows-NetworkProfile/Operational"
	winLinkQuery  = "(EventID=10000 or EventID=10001)"
	winPowerQuery = "Provider[@Name='Microsoft-Windows-Kernel-Power' or @Name='Microsoft-Windows-Kernel-General' or @Name='Microsoft-Windows-Power-Troubleshooter' or @Name='EventLog'] and " +
		"(EventID=1 or EventID=12 or EventID=13 or EventID=42 or EventID=107 or EventID=109 or EventID=506 or EventID=507 or EventID=6005 or EventID=6006)"
)

// winPower: o que cada evento de energia quer dizer. O número sozinho não basta: outras origens usam os mesmos.
var winPower = map[string]map[int64]bool{ // origem → número → está saindo
	"microsoft-windows-kernel-power":         {42: true, 107: false, 109: true, 506: true, 507: false},
	"microsoft-windows-kernel-general":       {12: false, 13: true},
	"microsoft-windows-power-troubleshooter": {1: false},
	"eventlog":                               {6005: false, 6006: true},
}

func winDrops(links, power []winEvent) *protocol.DiagDrops {
	var l []linkEvent
	for _, e := range links {
		if e.ID == 10000 || e.ID == 10001 {
			l = append(l, linkEvent{at: e.At, name: strings.TrimSpace(e.Named["Name"]), up: e.ID == 10000})
		}
	}
	var p []powerEvent
	for _, e := range power {
		if leaving, ok := winPower[strings.ToLower(e.Provider)][e.ID]; ok {
			p = append(p, powerEvent{e.At, leaving})
		}
	}
	return countDrops(l, p)
}

var (
	// "1766491234.123456 pc NetworkManager[812]: <info>  [1766491234.1230] device (wlp2s0): state change: activated -> failed (reason 'ssid-not-found', …"
	nmChange = regexp.MustCompile(`device \(([^)\s]{1,32})\): state change: ([a-z-]+) -> ([a-z-]+) \(reason '([a-z0-9-]+)'`)
	// "1766491234.123456 pc systemd-networkd[600]: enp1s0: Lost carrier"
	networkdLink = regexp.MustCompile(`systemd-networkd\[\d+\]: ([^:\s]{1,32}): (Lost|Gained) carrier`)
)

// onPurpose: por que a placa saiu da rede sem que seja uma queda.
var onPurpose = []string{"user-requested", "sleeping", "unmanaged", "now-managed", "connection-removed", "new-activation", "removed"}

// linuxDrops lê o journalctl (-o short-unix) do NetworkManager e do systemd-networkd.
func linuxDrops(text string) *protocol.DiagDrops {
	var l []linkEvent
	for _, line := range strings.Split(text, "\n") {
		sec, rest, ok := strings.Cut(line, " ")
		f, err := strconv.ParseFloat(sec, 64)
		if !ok || err != nil || f <= 0 || f > 1<<33 {
			continue
		}
		at := time.UnixMilli(int64(f * 1000)).UTC()
		if m := nmChange.FindStringSubmatch(rest); m != nil {
			switch {
			case m[3] == "activated":
				l = append(l, linkEvent{at, m[1], true})
			case m[2] == "activated" && !slices.Contains(onPurpose, m[4]):
				l = append(l, linkEvent{at, m[1], false})
			}
		} else if m := networkdLink.FindStringSubmatch(rest); m != nil {
			l = append(l, linkEvent{at, m[1], m[2] == "Gained"})
		}
	}
	return countDrops(l, nil)
}

var macMedia = regexp.MustCompile(`(?i)media: [^\n]*\((\d+)(G?)base`)

// macLink lê a velocidade do cabo no ifconfig: "media: autoselect (1000baseT <full-duplex>)".
func macLink(ifconfig string) int {
	m := macMedia.FindStringSubmatch(ifconfig)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if m[2] != "" {
		n *= 1000
	}
	return n
}
