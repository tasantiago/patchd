package provision

// Attempt é o que a história da ficha diz da instalação.
type Attempt struct {
	Began bool // chegou algum sinal de que ela começou
	Stops int  // quantas vezes o instalador parou com erro
}

// Como a ficha terminou.
const (
	OutcomeSuccess  = "sucesso"   // entregue
	OutcomeFailure  = "falha"     // cancelada depois de a instalação começar, sem o computador ter voltado
	OutcomeCanceled = "cancelada" // cancelada antes disso, ou com o computador já de volta
	OutcomePending  = "andamento"
)

func (o Order) Outcome(a Attempt) string {
	switch {
	case o.State == Delivered:
		return OutcomeSuccess
	case o.State != Canceled:
		return OutcomePending
	case a.Began && o.InstalledAt == nil:
		return OutcomeFailure
	}
	return OutcomeCanceled
}

// Tally soma os resultados.
type Tally struct{ Success, Failure, Canceled, Pending, Stops int }

func (t *Tally) Add(o Order, a Attempt) {
	switch t.Stops += a.Stops; o.Outcome(a) {
	case OutcomeSuccess:
		t.Success++
	case OutcomeFailure:
		t.Failure++
	case OutcomeCanceled:
		t.Canceled++
	default:
		t.Pending++
	}
}

// Rate: das que terminaram, quantas em cem deram certo. false: nenhuma terminou, e não há taxa. Canceladas e em andamento ficam de fora.
func (t Tally) Rate() (int, bool) {
	n := t.Success + t.Failure
	if n == 0 {
		return 0, false
	}
	return t.Success * 100 / n, true
}
