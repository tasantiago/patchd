// Package usbstore anota os pen drives e discos USB ligados ao computador (docs/pen-drives.md): o
// modelo, o número de série e quando. Só funciona com o servidor mandando, e nunca olha os arquivos.
package usbstore

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	lookEvery = time.Minute
	// keep: por quanto tempo o agente repete ao servidor o que já foi tirado.
	keep = 24 * time.Hour
)

// Device é um disco USB ligado agora.
type Device struct {
	Name, Serial string
	Bytes        uint64
}

// Attached são os ligados agora.
func Attached(ctx context.Context) ([]Device, error) { return attached(ctx) }

func (d Device) key() string { return strings.ToLower(d.Serial + "\x00" + d.Name) }

type seen struct {
	Device
	first, last time.Time
}

// Watch olha o que está ligado a cada minuto. O zero serve; os campos são para os testes.
type Watch struct {
	List func(ctx context.Context) ([]Device, error)
	Now  func() time.Time
	Log  *slog.Logger

	mu     sync.Mutex
	on     bool
	failed string
	seen   map[string]seen
}

// SetPolicy liga e desliga. Desligar esquece o que foi visto.
func (w *Watch) SetPolicy(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.on = on; !on {
		w.seen, w.failed = nil, ""
	}
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Run olha até o contexto acabar.
func (w *Watch) Run(ctx context.Context) {
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Look(ctx)
		}
	}
}

// Look olha uma vez.
func (w *Watch) Look(ctx context.Context) {
	w.mu.Lock()
	on := w.on
	w.mu.Unlock()
	if !on {
		return
	}
	list := w.List
	if list == nil {
		list = attached
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	l, err := list(ctx)
	now := w.now().UTC()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.on { // desligaram enquanto olhava
		return
	}
	if err != nil {
		if w.failed != err.Error() && w.Log != nil { // uma vez por motivo: a olhada é de minuto em minuto
			w.Log.Warn("pen drives: não deu para ler os discos USB", "error", err)
		}
		w.failed = err.Error()
		return
	}
	w.failed = ""
	if w.seen == nil {
		w.seen = map[string]seen{}
	}
	for _, d := range l {
		if d.Name = strings.Join(strings.Fields(d.Name), " "); d.Name == "" {
			d.Name = "Disco USB"
		}
		d.Serial = strings.TrimSpace(d.Serial)
		s, known := w.seen[d.key()]
		if !known {
			s.first = now
		}
		s.Device, s.last = d, now
		w.seen[d.key()] = s
	}
	for k, s := range w.seen {
		if now.Sub(s.last) > keep || s.last.After(now.Add(time.Hour)) { // o relógio voltou: recomeça
			delete(w.seen, k)
		}
	}
}

// Report: o que foi visto nas últimas 24 horas, o mais recente na frente.
func (w *Watch) Report() []protocol.USBDevice {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []protocol.USBDevice
	for _, s := range w.seen {
		out = append(out, protocol.USBDevice{Name: s.Name, Serial: s.Serial, Bytes: s.Bytes, FirstAt: s.first, LastAt: s.last})
	}
	slices.SortFunc(out, func(x, y protocol.USBDevice) int {
		return cmp.Or(y.LastAt.Compare(x.LastAt), y.FirstAt.Compare(x.FirstAt), cmp.Compare(x.Serial, y.Serial), cmp.Compare(x.Name, y.Name))
	})
	return out[:min(len(out), protocol.MaxUSBDevices)]
}

// cardReader: o leitor de cartão embutido aparece como disco USB o tempo todo, com ou sem cartão.
func cardReader(name string) bool {
	n := strings.ToUpper(name)
	for _, w := range []string{"CARD READER", "CARDREADER", "CRW", "SD/MMC", "MS/MS", "COMPACT FLASH", "SM/XD", "MULTI-CARD", "MULTICARD"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}
