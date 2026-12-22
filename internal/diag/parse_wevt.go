package diag

import (
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
)

// Os eventos do Windows pelo wevtutil (internal/wevt).
type winEvent = wevt.Event

// groupWin agrupa por origem e número do evento; a mensagem é a do mais recente.
func groupWin(log string, list []winEvent) []protocol.DiagEvent {
	type key struct {
		src string
		id  int64
	}
	at := map[key]int{}
	var out []protocol.DiagEvent
	for _, e := range list {
		k := key{e.Provider, e.ID}
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, protocol.DiagEvent{Log: log, Source: e.Provider, ID: e.ID, Level: protocol.DiagError})
		}
		g := &out[i]
		g.Count++
		if e.Level == 1 {
			g.Level = protocol.DiagCritical
		}
		if g.Message == "" || e.At.After(g.Last) {
			msg := e.Message
			if msg == "" {
				msg = strings.Join(e.Data, " · ")
			}
			g.Message = msg
		}
		if e.At.After(g.Last) {
			g.Last = e.At
		}
	}
	return out
}

// winCrashes: as quedas de 7 dias. O 41 (a máquina voltou sem ter sido encerrada) e o 6008
// contam o mesmo desligamento: o 6008 só entra quando não há 41 perto dele.
func winCrashes(system, apps []winEvent) []protocol.DiagCrash {
	var set crashSet
	var power []time.Time
	for _, e := range system {
		p := strings.ToLower(e.Provider)
		switch {
		case e.ID == 41 && strings.Contains(p, "kernel-power"):
			power = append(power, e.At)
			if code := e.Named["BugcheckCode"]; code != "" && code != "0" {
				continue // a tela azul conta pelo evento dela (1001)
			}
			set.add(protocol.DiagCrashPower, "", e.At, "")
		case e.ID == 1001 && (strings.Contains(p, "systemerrorreporting") || p == "bugcheck"):
			name := ""
			if len(e.Data) > 0 {
				name = strings.ToUpper(strings.SplitN(e.Data[0], " ", 2)[0])
				name = strings.Replace(name, "0X", "0x", 1)
			}
			set.add(protocol.DiagCrashSystem, name, e.At, "")
		case p == "disk" && (e.ID == 7 || e.ID == 51 || e.ID == 153):
			set.add(protocol.DiagCrashDisk, "", e.At, e.Message)
		case e.ID == 129 && (strings.Contains(p, "stor") || strings.Contains(p, "nvme") || strings.Contains(p, "iastor")):
			set.add(protocol.DiagCrashDisk, "", e.At, e.Message)
		case strings.Contains(p, "ntfs") && (e.ID == 55 || e.ID == 98 && e.Level > 0 && e.Level <= 2):
			set.add(protocol.DiagCrashFiles, "", e.At, e.Message)
		case e.ID == 4101 && strings.Contains(p, "display"):
			set.add(protocol.DiagCrashDriver, "", e.At, "")
		case e.ID == 86 && strings.Contains(p, "kernel-power"):
			set.add(protocol.DiagCrashHeat, "", e.At, "")
		}
	}
	for _, e := range system {
		if e.ID != 6008 {
			continue
		}
		near := false
		for _, at := range power {
			if d := e.At.Sub(at); d > -10*time.Minute && d < 10*time.Minute {
				near = true
			}
		}
		if !near {
			set.add(protocol.DiagCrashPower, "", e.At, "")
		}
	}
	for _, e := range apps {
		if len(e.Data) == 0 {
			continue
		}
		name := e.Data[0]
		if v := e.Named["AppName"]; v != "" {
			name = v
		}
		version, module := "", ""
		if len(e.Data) > 1 {
			version = e.Data[1]
		}
		if len(e.Data) > 3 {
			module = e.Data[3] // o componente em que ele caiu: um suplemento, o driver de vídeo
		}
		switch {
		case e.ID == 1000 && e.Provider == "Application Error":
			if module != "" && !strings.EqualFold(module, name) && !strings.EqualFold(module, "unknown") {
				module = "caiu no componente " + module
			} else {
				module = ""
			}
			set.addVersion(protocol.DiagCrashApp, name, version, e.At, module)
		case e.ID == 1002 && e.Provider == "Application Hang":
			set.addVersion(protocol.DiagCrashHang, name, version, e.At, "")
		}
	}
	return set.list()
}
