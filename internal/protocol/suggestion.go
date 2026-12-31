package protocol

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Sugestão de programa (autoatendimento): o usuário não achou na loja o programa de que
// precisa e sugere à TI que o inclua. A sugestão não instala nada: a TI lê em Atendimento ›
// Pedidos de software, responde (vai avaliar, incluído na loja ou recusado, com o motivo) e o
// usuário acompanha a resposta na Central de software. Quem sugere vem do token do Windows de
// quem chamou o agente, como no pedido.
const SelfServiceSuggestPath = "/api/v1/agent/selfservice/suggest"

// Limites da sugestão, em caracteres (os formulários contam caracteres).
const (
	MaxSuggestionName   = 100 // o nome do programa
	MinSuggestionName   = 2
	MaxSuggestionDetail = 500 // para que o usuário precisa (opcional)
	MaxSuggestionNote   = 400 // a resposta da TI
	// MaxSuggestionsShown: quantas sugestões do usuário a loja mostra.
	MaxSuggestionsShown = 10
	// MaxOpenSuggestions: quantas sugestões sem resposta final o mesmo usuário pode ter.
	MaxOpenSuggestions = 5
	// MaxOpenSuggestionsPerMachine: quantas sem resposta final vêm da mesma máquina, de todas as
	// contas. A conta é a que o agente declara: com a credencial de uma máquina roubada, contas
	// inventadas teriam cada uma as suas 5; o teto por máquina segura a enxurrada.
	MaxOpenSuggestionsPerMachine = 20
)

// Estados da sugestão.
const (
	SuggestionNew       = "nova"       // ninguém da TI respondeu
	SuggestionReviewing = "avaliando"  // a TI viu e vai avaliar
	SuggestionAdded     = "adicionado" // o programa entrou na loja (ou a TI vai instalar)
	SuggestionRefused   = "recusado"   // a TI não vai incluir (com o motivo)
)

// SuggestionOpen: a sugestão ainda espera a resposta final da TI.
func SuggestionOpen(state string) bool { return state == SuggestionNew || state == SuggestionReviewing }

// SelfServiceSuggested: a resposta à sugestão registrada (SelfServiceResponse.Status). Uma
// sugestão recusada (repetida, sugestões demais) volta com SelfServiceRefused e o motivo.
const SelfServiceSuggested = "sugerida"

// SelfServiceSuggestion é a sugestão que o agente manda.
type SelfServiceSuggestion struct {
	SelfServiceUser
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
}

// Check confere o usuário e os textos (já sem espaço nas pontas: CleanSuggestion).
func (s SelfServiceSuggestion) Check() error {
	if err := s.SelfServiceUser.Check(); err != nil {
		return err
	}
	if err := CheckSuggestionText(s.Name, MinSuggestionName, MaxSuggestionName, false); err != nil {
		return fmt.Errorf("nome do programa: %w", err)
	}
	if err := CheckSuggestionText(s.Detail, 0, MaxSuggestionDetail, true); err != nil {
		return fmt.Errorf("para que você precisa: %w", err)
	}
	return nil
}

// CleanSuggestion tira os espaços das pontas do nome e do detalhe (CleanText); o nome fica numa
// linha só, com os espaços repetidos juntados.
func CleanSuggestion(name, detail string) (string, string) {
	return strings.Join(strings.Fields(name), " "), CleanText(detail)
}

// CleanText prepara um texto de várias linhas (o detalhe da sugestão, a resposta da TI): sem
// espaço nas pontas, e as quebras do Windows (o formulário manda CRLF) e o CR solto (texto
// colado de outro sistema) viram LF, e o tab (texto colado de uma planilha) vira espaço. Sem
// isso, o CR e o tab sobravam e a conferência recusava o texto por "caractere de controle".
func CleanText(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", " ").Replace(s))
}

// CheckSuggestionText confere um texto da sugestão (o nome, o detalhe ou a resposta da TI):
// UTF-8 válido, de min a max caracteres, sem caractere de controle (a quebra de linha só no
// texto de várias linhas) nem caractere invisível de formatação.
func CheckSuggestionText(s string, min, max int, multiline bool) error {
	if !utf8.ValidString(s) {
		return errors.New("texto inválido")
	}
	n := utf8.RuneCountInString(s)
	switch {
	case n < min && min <= 1:
		return errors.New("preencha")
	case n < min:
		return fmt.Errorf("use pelo menos %d caracteres", min)
	case n > max:
		return fmt.Errorf("use até %d caracteres (tem %d)", max, n)
	}
	for _, r := range s {
		if multiline && r == '\n' {
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return errors.New("o texto tem caractere de controle ou inválido")
		}
	}
	return nil
}

// SelfServiceSuggestionView é uma sugestão do usuário, como a Central mostra.
type SelfServiceSuggestionView struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Detail     string     `json:"detail,omitempty"`
	State      string     `json:"state"`
	Note       string     `json:"note,omitempty"` // a resposta da TI
	CreatedAt  time.Time  `json:"created_at"`
	AnsweredAt *time.Time `json:"answered_at,omitempty"`
}
