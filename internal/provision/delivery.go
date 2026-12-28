package provision

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// Resultados de uma conferência da entrega.
const (
	Pass    = "ok"
	Pending = "atencao" // falta alguma coisa
	NotSeen = "sem_dado"
)

// Item é uma linha da conferência: o que foi olhado, o resultado e o que se viu.
type Item struct {
	Label  string `json:"o_que"`
	Result string `json:"resultado"`
	Text   string `json:"texto,omitempty"`
}

// ResultLabel: o resultado para a tela e o papel.
func ResultLabel(r string) string {
	switch r {
	case Pass:
		return "conforme"
	case Pending:
		return "pendente"
	}
	return "não conferido"
}

// Delivery é o relatório de entrega e conformidade, como estava na hora em que o computador foi entregue. Fica guardado na ficha: o que o computador
// virar depois não muda o que foi entregue.
type Delivery struct {
	At       time.Time `json:"quando"`
	By       string    `json:"quem"`
	To       string    `json:"recebeu"`
	Note     string    `json:"observacao,omitempty"`
	Name     string    `json:"nome"`
	System   string    `json:"sistema"`
	Model    string    `json:"modelo"`
	Agent    string    `json:"agente"`
	Items    []Item    `json:"conferencia"`
	Lost     []string  `json:"programas_de_antes,omitempty"` // o que ele tinha antes de formatar e não tem agora
	Redo     []string  `json:"refazer,omitempty"`            // as impressoras e as pastas de rede que a pessoa tinha
	Programs int       `json:"programas"`
	// O roteiro da casa, com quem fez cada passo, e o termo, com os campos preenchidos.
	Steps []Tick `json:"roteiro,omitempty"`
	Terms string `json:"termo,omitempty"`
	// A troca: o computador que este substituiu, e o que foi feito dele.
	Replaced string `json:"substitui,omitempty"`
	Old      string `json:"antigo,omitempty"`
}

// O que foi feito do computador antigo, na troca.
const (
	OldTaken = "recolhido"
	OldStays = "fica" // continua em uso, de propósito
	OldLater = "depois"
)

// OldLabel: o destino do antigo, para a tela e o papel. Vazio: ninguém disse.
func OldLabel(s string) string {
	switch s {
	case OldTaken:
		return "recolhido"
	case OldStays:
		return "continua em uso"
	case OldLater:
		return "falta recolher"
	}
	return "não informado"
}

// PendingItems: quantas linhas não estão conformes.
func (d Delivery) PendingItems() (n int) {
	for _, i := range d.Items {
		if i.Result != Pass {
			n++
		}
	}
	return n
}

// Limites da entrega.
const (
	MaxReceiver     = 120
	MaxDeliveryNote = 1000
	MaxLost         = 200
)

// CheckDelivery confere o que a pessoa escreveu ao entregar.
func CheckDelivery(to, note string) error {
	if n := utf8.RuneCountInString(to); n < 3 || n > MaxReceiver {
		return fmt.Errorf("diga quem recebeu, de 3 a %d caracteres", MaxReceiver)
	}
	if utf8.RuneCountInString(note) > MaxDeliveryNote {
		return errors.New("a observação é longa demais")
	}
	return nil
}
