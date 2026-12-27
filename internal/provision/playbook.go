package provision

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Playbook é o roteiro da casa: os passos que só a equipe conhece, e o termo que a pessoa assina. Um passo que começa com "Windows:" ou "Linux:" só vale
// para a imagem daquele sistema.
type Playbook struct {
	Before, After []string // antes de formatar, e depois que o computador volta
	Terms         string
	UpdatedAt     time.Time
	UpdatedBy     string
}

// Tick é um passo feito numa ficha.
type Tick struct {
	Step string    `json:"passo"`
	By   string    `json:"quem"`
	At   time.Time `json:"quando"`
}

// Limites do roteiro.
const (
	MaxSteps     = 30
	MaxStep      = 200
	MaxTermsText = 6000
)

// ParseSteps lê os passos, um por linha. Linhas vazias e marcadores de lista saem; o passo repetido vale uma vez.
func ParseSteps(text string) ([]string, error) {
	var out []string
	for l := range strings.SplitSeq(protocol.CleanText(text), "\n") {
		l = Line(strings.TrimLeft(strings.TrimSpace(l), "-*•▪☐ "))
		if l == "" || slices.Contains(out, l) {
			continue
		}
		if utf8.RuneCountInString(l) > MaxStep {
			return nil, fmt.Errorf("um passo tem no máximo %d caracteres", MaxStep)
		}
		if out = append(out, l); len(out) > MaxSteps {
			return nil, fmt.Errorf("o roteiro tem no máximo %d passos em cada parte", MaxSteps)
		}
	}
	return out, nil
}

// Validate confere o roteiro, já lido.
func (p Playbook) Validate() error {
	if utf8.RuneCountInString(p.Terms) > MaxTermsText {
		return errors.New("o termo é longo demais")
	}
	return text("o termo", p.Terms, 0, MaxTermsText)
}

// StepsFor: os passos que valem para o sistema os, sem o prefixo dos outros.
func StepsFor(steps []string, os string) []string {
	var out []string
	for _, s := range steps {
		only, rest, ok := strings.Cut(s, ":")
		if name := strings.ToLower(strings.TrimSpace(only)); ok && (name == Windows || name == Linux) {
			if name != os {
				continue
			}
			s = Line(rest)
		}
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Done acha o passo feito (nil: falta).
func (o Order) Done(step string) *Tick {
	for i := range o.Steps {
		if o.Steps[i].Step == step {
			return &o.Steps[i]
		}
	}
	return nil
}

// Missing: os passos que faltam nesta ficha.
func (o Order) Missing(steps []string) []string {
	return slices.DeleteFunc(slices.Clone(steps), func(s string) bool { return o.Done(s) != nil })
}

// FillTerms troca os campos do termo pelos da ficha: {pessoa}, {computador}, {modelo}, {tombo}, {serie}, {setor}, {sala}, {predio}, {sistema}, {data} e {ficha}.
func FillTerms(terms string, values map[string]string) string {
	pairs := make([]string, 0, 2*len(TermsFields))
	for _, f := range TermsFields {
		v := values[f]
		if v == "" {
			v = "________________"
		}
		pairs = append(pairs, "{"+f+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(terms)
}

// TermsFields: os campos que o termo aceita.
var TermsFields = []string{"pessoa", "computador", "modelo", "tombo", "serie", "setor", "sala", "predio", "sistema", "data", "ficha"}
