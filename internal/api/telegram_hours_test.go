package api

import (
	"testing"
	"time"
)

func TestHorariosDoCanal(t *testing.T) {
	sex := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC) // sexta
	as := func(dias, h, m int) time.Time {
		return sex.AddDate(0, 0, dias).Add(time.Duration(h*60+m) * time.Minute)
	}
	noite, err := ParseTelegramHours(" 22:00-07:00 , FIM de semana", false, true)
	if err != nil || noite.String() != "22:00-07:00, fim de semana" {
		t.Fatal(noite, err)
	}
	for h, quer := range map[time.Time]bool{as(0, 21, 59): false, as(0, 22, 0): true, as(0, 6, 59): true, as(0, 7, 0): false, as(1, 12, 0): true, as(3, 12, 0): false} {
		if noite.Has(h) != quer {
			t.Errorf("%s: %v", h, !quer)
		}
	}
	dia, _ := ParseTelegramHours("07:00-17:30", true, false)
	if !dia.Has(as(0, 17, 29)) || dia.Has(as(0, 17, 30)) || dia.Has(as(0, 6, 0)) {
		t.Error("dia")
	}
	if r, _ := ParseTelegramHours("sempre", true, false); !r.Has(as(0, 3, 0)) || r.String() != "sempre" {
		t.Error("sempre")
	}
	if r, err := ParseTelegramHours("", false, true); err != nil || r.Has(as(0, 3, 0)) || r.String() != "desligado" {
		t.Error("desligado")
	}
	for _, ruim := range []string{"22:00", "22:00-22:00", "25:00-07:00", "22:0-7:00", "sempre", "desligado, fim de semana", "22:00-07:00, feriado"} {
		if _, err := ParseTelegramHours(ruim, false, true); err == nil {
			t.Errorf("aceitou %q", ruim)
		}
	}
	w, err := ParseTelegramWeekly(" SEG 08:00 ")
	if err != nil || w.String() != "seg 08:00" {
		t.Fatal(w, err)
	}
	seg := as(-4, 8, 0)
	for _, agora := range []time.Time{seg, as(0, 1, 0), as(3, 7, 59)} {
		if u := w.Last(agora); !u.Equal(seg) {
			t.Errorf("%s: %s", agora, u)
		}
	}
	if s, _ := ParseTelegramWeekly("sáb 10:30"); s.String() != "sab 10:30" {
		t.Error(s)
	}
	for _, ruim := range []string{"segunda 08:00", "seg", "seg 8", "08:00 seg"} {
		if _, err := ParseTelegramWeekly(ruim); err == nil {
			t.Errorf("aceitou %q", ruim)
		}
	}
}
