package helpdesk

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Como pedidos parecidos foram resolvidos: a resposta que outro colega já deu vale mais que
// começar do zero (docs/pedir-ajuda.md). Só palavras em comum, sem serviço de fora.

// Solved é um pedido já resolvido, com o que foi feito.
type Solved struct {
	Ticket Ticket
	Fix    string // o texto do "resolver"
}

// Lesson é uma solução que já serviu.
type Lesson struct {
	Fix   string
	Times int   // em quantos pedidos parecidos
	ID    int64 // o mais novo deles
	By    string
	At    time.Time
	Same  bool // já aconteceu neste computador
	score int
}

const (
	pastWord    = 4 // palavras menores que isto não dizem o assunto
	pastMachine = 3 // o mesmo computador vale como tantas palavras
	pastMinFix  = 8 // "feito", "ok" não ensinam nada
)

// comuns: palavras de quatro letras ou mais que aparecem em qualquer pedido.
var comuns = map[string]bool{"para": true, "pela": true, "pelo": true, "esta": true, "este": true, "essa": true, "esse": true, "isso": true, "isto": true,
	"minha": true, "meus": true, "minhas": true, "mais": true, "como": true, "quando": true, "onde": true, "desde": true, "hoje": true, "ontem": true,
	"computador": true, "maquina": true, "consigo": true, "favor": true, "ajuda": true, "problema": true, "preciso": true, "estou": true, "estao": true,
	"aqui": true, "tudo": true, "nada": true, "muito": true, "ainda": true, "agora": true, "depois": true, "aparece": true, "tambem": true, "porque": true,
	"funciona": true, "funcionando": true, "dando": true, "fica": true, "ficou": true, "gostaria": true, "obrigado": true, "obrigada": true, "tarde": true}

var semAcento = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c")

// words: as palavras que dizem do que o texto trata, sem acento, sem plural e sem repetir.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(semAcento.Replace(strings.ToLower(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if utf8.RuneCountInString(w) < pastWord || comuns[w] {
			continue
		}
		out[strings.TrimSuffix(w, "s")] = true
	}
	return out
}

// Similar escolhe até n soluções de pedidos do mesmo assunto que o t: as com mais palavras em
// comum, as que serviram mais vezes e as mais novas. A mesma solução aparece uma vez, contada.
func Similar(t Ticket, solved []Solved, n int) []Lesson {
	want := words(t.Text)
	byFix := map[string]*Lesson{}
	var order []string
	for _, s := range solved {
		fix := strings.Join(strings.Fields(s.Fix), " ")
		if s.Ticket.ID == t.ID || s.Ticket.Category != t.Category || utf8.RuneCountInString(fix) < pastMinFix {
			continue
		}
		score := 0
		for w := range words(s.Ticket.Text) {
			if want[w] {
				score++
			}
		}
		same := t.MachineID != "" && s.Ticket.MachineID == t.MachineID
		if same {
			score += pastMachine
		}
		// "Outro" não é assunto: sem nada em comum, não é parecido.
		if score == 0 && t.Category == "outro" {
			continue
		}
		at := s.Ticket.UpdatedAt
		if s.Ticket.ClosedAt != nil {
			at = *s.Ticket.ClosedAt
		}
		key := semAcento.Replace(strings.ToLower(strings.TrimRight(fix, ".!")))
		p := byFix[key]
		if p == nil {
			p = &Lesson{Fix: fix}
			byFix[key], order = p, append(order, key)
		}
		p.Times++
		p.Same = p.Same || same
		p.score = max(p.score, score)
		if at.After(p.At) {
			p.At, p.ID, p.By = at, s.Ticket.ID, s.Ticket.ClosedBy
		}
	}
	out := make([]Lesson, 0, len(order))
	for _, k := range order {
		out = append(out, *byFix[k])
	}
	slices.SortStableFunc(out, func(a, b Lesson) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.Times, a.Times), b.At.Compare(a.At))
	})
	return out[:min(n, len(out))]
}
