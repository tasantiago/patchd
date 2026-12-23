package protocol

import "time"

// Os sistemas da instituição na Central (docs/sistemas.md): a pessoa vê que o sistema está fora do ar, e que
// a TI já sabe, antes de ligar.
const (
	SystemUp      = "ok"
	SystemSlow    = "lento"
	SystemDown    = "fora"
	SystemUnknown = "?" // sem conferência recente

	MaxSystemHint = 160

	// SystemNoticeBase: a queda de um sistema também vai como aviso da TI (a Central das versões anteriores já
	// os mostra). Os números a partir daqui são de quedas, e não de avisos escritos por alguém.
	SystemNoticeBase = 1 << 40
)

// SelfServiceSystem é um sistema, como a Central mostra. O endereço não vai: ele é de quem atende.
type SelfServiceSystem struct {
	Name  string     `json:"name"`
	State string     `json:"state"`
	Since *time.Time `json:"since,omitempty"` // fora: desde quando
	Hint  string     `json:"hint,omitempty"`  // fora: o que fazer enquanto isso
}
