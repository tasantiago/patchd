package helpdesk

import (
	"errors"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// SelfFix é uma correção que quem usa o computador pode pedir sozinho na Central, antes de abrir um
// pedido (docs/pedir-ajuda.md): o texto é para quem não é da TI.
type SelfFix struct {
	ID, Label, Hint string
	Done            string // o que dizer quando deu certo
}

// SelfFixes: as que podem ser liberadas. Só as que não mexem na segurança, não reiniciam nada que a
// pessoa esteja usando e podem ser repetidas à vontade. O que muda mais que isso é do atendimento.
var SelfFixes = []SelfFix{
	{jobs.QuickFixPrint, "A impressora não imprime", "Esvazia a fila deste computador e religa a impressão. O que estava na fila se perde.",
		"A impressão foi destravada. Mande imprimir de novo."},
	{jobs.QuickFixDNS, "Um site ou sistema não abre", "O computador esquece os endereços antigos e pergunta de novo à rede. Nada se fecha.",
		"Os endereços foram renovados. Feche e abra o navegador e tente de novo."},
	{jobs.QuickFixClock, "O relógio está errado", "Acerta a hora com a rede. Hora errada também impede de entrar em sites e sistemas.",
		"O relógio foi acertado. Tente entrar de novo."},
	{jobs.QuickFixServices, "O som, a rede ou a impressão pararam", "Religa o que deveria estar funcionando no computador e parou.",
		"O que estava parado foi religado. Tente de novo."},
}

// SelfFixByID: a correção pelo nome.
func SelfFixByID(id string) (SelfFix, bool) {
	i := slices.IndexFunc(SelfFixes, func(f SelfFix) bool { return f.ID == id })
	if i < 0 {
		return SelfFix{}, false
	}
	return SelfFixes[i], true
}

// ParseSelfFixes lê a lista liberada ("impressao,dns"; vazio: nenhuma), na ordem da tela.
func ParseSelfFixes(v string) ([]SelfFix, error) {
	want := map[string]bool{}
	for _, id := range strings.Split(v, ",") {
		if id = strings.ToLower(strings.TrimSpace(id)); id == "" {
			continue
		}
		if _, ok := SelfFixByID(id); !ok {
			return nil, errors.New("correção desconhecida: " + id)
		}
		want[id] = true
	}
	var out []SelfFix
	for _, f := range SelfFixes {
		if want[f.ID] {
			out = append(out, f)
		}
	}
	return out, nil
}

// SelfFixState: como o job está, para a Central.
func SelfFixState(state string) string {
	switch {
	case !jobs.Final(state):
		return protocol.SelfFixRunning
	case state == jobs.StateDone:
		return protocol.SelfFixDone
	}
	return protocol.SelfFixFailed
}
