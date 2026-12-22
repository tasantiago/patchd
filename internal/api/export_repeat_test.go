package api

import "time"

// Os testes repetem de propósito o mesmo formulário para ver a segunda recusa: a janela do clique duplo
// começa desligada, e o teste dela a liga.
func init() { repeatWindow = 0 }

// SetRepeatWindow liga a janela num teste; devolve a função que a desliga.
func SetRepeatWindow(d time.Duration) func() {
	repeatWindow = d
	return func() { repeatWindow = 0 }
}
