package alerts

// Bell adianta a passada de todos os canais de aviso: uma isca mexida não espera 5 minutos.
type Bell []chan struct{}

// NewBell cria n campainhas, uma por Watcher.
func NewBell(n int) Bell {
	b := make(Bell, n)
	for i := range b {
		b[i] = make(chan struct{}, 1)
	}
	return b
}

// Ring toca todas. Nunca espera: quem está no meio de uma passada faz outra em seguida.
func (b Bell) Ring() {
	for _, c := range b {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}
