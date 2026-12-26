package campaign

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/window"
)

// Campanha que repete (docs/campanhas-que-repetem.md). Cada execução é uma campanha inteira, com
// os alvos resolvidos no dia, o piloto dela e o próprio resultado: nada da anterior se perde. As
// execuções ficam ligadas pela primeira (Campaign.OriginID), e a repetição é uma por conjunto. A
// próxima execução leva os dados da mais nova: mudar a repetição é executar de novo com o ajuste.

// Os ritmos.
const (
	RepeatWeekly  = "semana" // nos dias escolhidos, toda semana
	RepeatMonthly = "mes"    // num dia do mês
	RepeatPatch   = "patch"  // N dias depois da segunda terça-feira, o dia das correções da Microsoft
)

const (
	// MaxRepeatDay: até o dia 28, que existe em todo mês.
	MaxRepeatDay = 28
	// MaxPatchDays: até onde vai o "dias depois" da segunda terça-feira, sem passar do mês seguinte.
	MaxPatchDays = 14
	// RepeatGrace: quanto a execução espera na hora marcada pela anterior, que ainda anda, ou pelo
	// servidor, que estava fora do ar. Depois disso, ela fica para a próxima data.
	RepeatGrace = 6 * time.Hour
	// MaxRepeatNote: o motivo guardado da execução que não saiu, em bytes.
	MaxRepeatNote = 500
)

// Repeat é a repetição de um conjunto de execuções.
type Repeat struct {
	OriginID int64
	Kind     string
	Days     window.Days   // RepeatWeekly
	Day      int           // RepeatMonthly: o dia; RepeatPatch: dias depois da segunda terça-feira
	Start    time.Duration // a hora, desde a meia-noite local
	Location *time.Location
	// AllBuildings: cada execução leva também os prédios que passaram a ter equipamentos depois.
	AllBuildings bool
	NextAt       time.Time
	// Note: por que a última execução não saiu ("" quando saiu), e quando.
	Note   string
	NoteAt *time.Time
	SetBy  string
	SetAt  time.Time
}

// Validate confere o ritmo.
func (r Repeat) Validate() error {
	switch {
	case r.Location == nil:
		return errors.New("a repetição precisa de um fuso")
	case r.Start < 0 || r.Start >= 24*time.Hour || r.Start%time.Minute != 0:
		return errors.New("a hora da repetição é inválida")
	}
	switch r.Kind {
	case RepeatWeekly:
		if r.Days&window.AllDays == 0 || r.Days&^window.AllDays != 0 {
			return errors.New("escolha ao menos um dia da semana")
		}
	case RepeatMonthly:
		if r.Day < 1 || r.Day > MaxRepeatDay {
			return fmt.Errorf("o dia do mês vai de 1 a %d", MaxRepeatDay)
		}
	case RepeatPatch:
		if r.Day < 0 || r.Day > MaxPatchDays {
			return fmt.Errorf("os dias depois da segunda terça-feira vão de 0 a %d", MaxPatchDays)
		}
	default:
		return fmt.Errorf("ritmo desconhecido %q", r.Kind)
	}
	return nil
}

// secondTuesday: o dia da segunda terça-feira do mês.
func secondTuesday(y int, m time.Month) int {
	first := time.Date(y, m, 1, 12, 0, 0, 0, time.UTC).Weekday()
	return 1 + (int(time.Tuesday)-int(first)+7)%7 + 7
}

// Next é a primeira data depois de after (zero numa repetição inválida).
func (r Repeat) Next(after time.Time) time.Time {
	if r.Validate() != nil {
		return time.Time{}
	}
	h, m := int(r.Start/time.Hour), int(r.Start%time.Hour/time.Minute)
	l := after.In(r.Location)
	at := func(y int, mo time.Month, d int) time.Time { return time.Date(y, mo, d, h, m, 0, 0, r.Location) }
	if r.Kind == RepeatWeekly {
		for d := range 9 { // hoje, os sete seguintes e um de folga para o horário de verão
			t := at(l.Year(), l.Month(), l.Day()+d)
			if r.Days.Has(t.Weekday()) && t.After(after) {
				return t.UTC()
			}
		}
		return time.Time{}
	}
	// A data do mês passado ainda pode estar por vir: 14 dias depois da segunda terça pode cair a 28.
	for k := range 4 {
		first := time.Date(l.Year(), l.Month()+time.Month(k), 1, 12, 0, 0, 0, r.Location)
		day := r.Day
		if r.Kind == RepeatPatch {
			day += secondTuesday(first.Year(), first.Month())
		}
		if t := at(first.Year(), first.Month(), day); t.After(after) {
			return t.UTC()
		}
	}
	return time.Time{}
}

// String: "toda semana (seg, qua), às 08:00".
func (r Repeat) String() string {
	at := fmt.Sprintf(", às %02d:%02d", int(r.Start/time.Hour), int(r.Start%time.Hour/time.Minute))
	switch {
	case r.Kind == RepeatWeekly && r.Days == window.AllDays:
		return "todo dia" + at
	case r.Kind == RepeatWeekly:
		return "toda semana (" + strings.ReplaceAll(r.Days.String(), ",", ", ") + ")" + at
	case r.Kind == RepeatMonthly:
		return fmt.Sprintf("todo mês, no dia %d", r.Day) + at
	case r.Kind == RepeatPatch && r.Day == 0:
		return "todo mês, na segunda terça-feira" + at
	case r.Kind == RepeatPatch && r.Day == 1:
		return "todo mês, no dia seguinte à segunda terça-feira" + at
	case r.Kind == RepeatPatch:
		return fmt.Sprintf("todo mês, %d dias depois da segunda terça-feira", r.Day) + at
	}
	return ""
}

// Run é uma execução do conjunto, com a conta dos jobs, para comparar uma com a outra.
type Run struct {
	ID        int64
	State     string
	Detail    string
	CreatedBy string
	CreatedAt time.Time
	Archived  bool
	// Os equipamentos do escopo e, dos jobs: todos, os que deram certo e os que não deram.
	Machines, Jobs, Done, Failed int
}

// Origin: a primeira execução do conjunto da campanha (ela mesma, quando não veio de outra).
func (c Campaign) Origin() int64 {
	if c.OriginID != 0 {
		return c.OriginID
	}
	return c.ID
}

// PausedByPerson: a pausa foi pedida por alguém, e não pelo servidor ao ver uma falha.
func (c Campaign) PausedByPerson() bool {
	return c.State == StatePaused && strings.HasPrefix(c.Detail, "pausada por ")
}

// Selection: o que foi escolhido na campanha, para resolver os alvos de novo.
func (s Scope) Selection() Selection {
	return Selection{Buildings: s.Buildings, Floors: s.Floors, Unlocated: s.Unlocated, Pilot: s.Pilot}
}

// Again: a campanha como nova, com os mesmos dados (o escopo vem do plano do dia).
func (c Campaign) Again() Campaign {
	n := c
	n.ID, n.OriginID = 0, c.Origin()
	n.State, n.Detail, n.Notes, n.RingDoneAt, n.ArchivedAt = "", "", nil, nil, nil
	n.CurrentIdx, n.LaunchedIdx, n.AcceptedIdx = 0, 0, 0
	n.CreatedAt, n.UpdatedAt, n.CreatedBy, n.Scope = time.Time{}, time.Time{}, "", nil
	return n
}

// storedDetail: a campanha criada só para repetir, sem executar na hora. Ela nasce encerrada, com
// este detalhe, e guarda os dados da primeira execução.
const storedDetail = "guardada para repetir: não executou"

// Store marca a campanha nova como guardada (Again a devolve pronta para executar).
func (c *Campaign) Store() { c.State, c.Detail = StateCanceled, storedDetail }

// IsStored: a campanha só guarda os dados da repetição.
func IsStored(state, detail string) bool { return state == StateCanceled && detail == storedDetail }
