package api

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Os horários do canal do Telegram (docs/telegram.md), no fuso do painel.

const (
	// TelegramQuietKey: as horas em que o canal recebe sem som.
	TelegramQuietKey = "PATCHD_TELEGRAM_SILENCIO"
	// TelegramOutageKey: quando a queda em massa avisa.
	TelegramOutageKey     = "PATCHD_TELEGRAM_QUEDA"
	TelegramOutageDefault = "07:00-17:30"
	// TelegramWeeklyKey: quando sai o relatório da semana.
	TelegramWeeklyKey     = "PATCHD_TELEGRAM_SEMANA"
	TelegramWeeklyDefault = "seg 08:00"

	tgAlways = "sempre"
	tgOff    = "desligado"
	tgWeekS  = "fim de semana"
)

func parseHM(s string) (int, bool) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 || len(m) != 2 {
		return 0, false
	}
	return hh*60 + mm, true
}

func hm(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// DayRange é uma faixa do dia (pode atravessar a meia-noite).
type DayRange struct {
	Off, Always bool
	From, To    int  // minutos do dia
	Weekend     bool // no silêncio: o fim de semana inteiro também
}

// ParseTelegramHours lê "HH:MM-HH:MM", "desligado", "sempre" (só com always) e, com weekend, o
// ", fim de semana" no fim.
func ParseTelegramHours(v string, always, weekend bool) (DayRange, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	var r DayRange
	if weekend {
		if head, tail, ok := strings.Cut(v, ","); ok && strings.TrimSpace(tail) == tgWeekS {
			v, r.Weekend = strings.TrimSpace(head), true
		}
	}
	switch {
	case v == "" || v == tgOff:
		if r.Weekend {
			return r, errors.New("diga também o horário (ex.: 22:00-07:00, fim de semana)")
		}
		r.Off = true
		return r, nil
	case v == tgAlways && always:
		r.Always = true
		return r, nil
	}
	a, b, ok := strings.Cut(v, "-")
	from, ok1 := parseHM(a)
	to, ok2 := parseHM(b)
	if !ok || !ok1 || !ok2 || from == to {
		return r, errors.New("use HH:MM-HH:MM (ex.: 22:00-07:00) ou \"desligado\"")
	}
	r.From, r.To = from, to
	return r, nil
}

// String: como a tela mostra (e como se grava).
func (r DayRange) String() string {
	switch {
	case r.Off:
		return tgOff
	case r.Always:
		return tgAlways
	}
	s := hm(r.From) + "-" + hm(r.To)
	if r.Weekend {
		s += ", " + tgWeekS
	}
	return s
}

// Has diz se a hora t (já no fuso certo) cai na faixa.
func (r DayRange) Has(t time.Time) bool {
	switch {
	case r.Off:
		return false
	case r.Always:
		return true
	case r.Weekend && (t.Weekday() == time.Saturday || t.Weekday() == time.Sunday):
		return true
	}
	m := t.Hour()*60 + t.Minute()
	if r.From < r.To {
		return m >= r.From && m < r.To
	}
	return m >= r.From || m < r.To
}

var weekdays = []string{"dom", "seg", "ter", "qua", "qui", "sex", "sab"}

// WeekSlot é um dia da semana com hora.
type WeekSlot struct {
	Off bool
	Day time.Weekday
	Min int
}

// ParseTelegramWeekly lê "seg 08:00" ou "desligado".
func ParseTelegramWeekly(v string) (WeekSlot, error) {
	v = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(v)), "á", "a")
	if v == "" || v == tgOff {
		return WeekSlot{Off: true}, nil
	}
	f := strings.Fields(v)
	if len(f) == 2 {
		for i, d := range weekdays {
			if m, ok := parseHM(f[1]); ok && f[0] == d {
				return WeekSlot{Day: time.Weekday(i), Min: m}, nil
			}
		}
	}
	return WeekSlot{}, errors.New("use o dia (dom, seg, ter, qua, qui, sex, sab) e a hora, ex.: seg 08:00, ou \"desligado\"")
}

func (w WeekSlot) String() string {
	if w.Off {
		return tgOff
	}
	return weekdays[w.Day] + " " + hm(w.Min)
}

// Last: a última vez que o horário passou, até now (no fuso de now).
func (w WeekSlot) Last(now time.Time) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), w.Min/60, w.Min%60, 0, 0, now.Location())
	t = t.AddDate(0, 0, -((int(now.Weekday()) - int(w.Day) + 7) % 7))
	if t.After(now) {
		t = t.AddDate(0, 0, -7)
	}
	return t
}
