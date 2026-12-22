package protocol

import "time"

// Pen drives e discos USB (docs/pen-drives.md): o modelo, o número de série e quando foi visto. Nunca o
// que há dentro.

// USBDevice é um disco USB visto pelo agente.
type USBDevice struct {
	Name    string    `json:"name"`             // "Kingston DataTraveler 3.0"
	Serial  string    `json:"serial,omitempty"` // vazio: o aparelho não tem, ou o sistema não diz
	Bytes   uint64    `json:"bytes,omitempty"`  // 0: não se sabe
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}

// Limites da lista.
const (
	MaxUSBDevices = 20
	maxUSBText    = 120
)

// ClipUSBDevices corta a lista e os textos nos limites, e tira o que não tem nome nem hora. now é o
// relógio do servidor: um computador com a data errada não põe nada no futuro.
func ClipUSBDevices(l []USBDevice, now time.Time) []USBDevice {
	var out []USBDevice
	for _, d := range l {
		d.Name, d.Serial = diagLine(d.Name, maxUSBText), diagLine(d.Serial, maxUSBText)
		if len(out) == MaxUSBDevices || d.Name == "" || d.LastAt.IsZero() {
			continue
		}
		if d.LastAt.After(now) {
			d.LastAt = now
		}
		if d.FirstAt.IsZero() || d.FirstAt.After(d.LastAt) {
			d.FirstAt = d.LastAt
		}
		d.FirstAt, d.LastAt = d.FirstAt.UTC().Truncate(time.Second), d.LastAt.UTC().Truncate(time.Second)
		out = append(out, d)
	}
	return out
}
