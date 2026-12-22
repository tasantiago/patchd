package bait

import (
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// writerWindow: de quanto em quanto tempo se fotografa quanto cada processo já gravou.
const writerWindow = time.Minute

// minWritten: menos que isto no intervalo não diz nada.
const minWritten = 256 << 10

type written struct {
	name  string
	bytes uint64
}

// recentWriters: os processos que mais gravaram desde a última fotografia (até um minuto antes). Medir
// só depois do disparo perderia o programa que já terminou de passar.
func (w *Watcher) recentWriters() []protocol.BaitWriter { return rank(w.base, w.counters()) }

func rank(before, after map[uint32]written) []protocol.BaitWriter {
	var out []protocol.BaitWriter
	for pid, a := range after {
		b := before[pid] // o que nasceu no meio conta desde o zero
		if b.name != a.name || a.bytes < b.bytes {
			b = written{}
		}
		if n := a.bytes - b.bytes; n >= minWritten {
			out = append(out, protocol.BaitWriter{Name: a.name, PID: pid, Bytes: n})
		}
	}
	slices.SortFunc(out, func(x, y protocol.BaitWriter) int {
		if x.Bytes != y.Bytes {
			if x.Bytes > y.Bytes {
				return -1
			}
			return 1
		}
		return int(x.PID) - int(y.PID)
	})
	return out[:min(len(out), protocol.MaxBaitWriters)]
}
