package api

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// O formulário das janelas de manutenção (prédios, horário fixo das campanhas e dos jobs): os
// dias, as durações oferecidas e o fuso.

// windowDurations: as durações oferecidas, em minutos (de 30 min a 24 h).
var windowDurations = []int{30, 60, 90, 120, 180, 240, 360, 480, 720, 1440}

var dayValues = []struct{ Value, Label string }{
	{"seg", "seg"}, {"ter", "ter"}, {"qua", "qua"}, {"qui", "qui"}, {"sex", "sex"}, {"sab", "sáb"}, {"dom", "dom"},
}

// WithTimezone define o fuso sugerido no formulário da janela (PATCHD_TIMEZONE).
func WithTimezone(tz string) Option {
	return func(a *api) { a.timezone = tz }
}

type durationOption struct {
	Minutes int
	Label   string
}

func durationLabel(m int) string {
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

func validDay(d string) bool {
	for _, x := range dayValues {
		if x.Value == d {
			return true
		}
	}
	return false
}

func validDuration(m int) bool {
	for _, x := range windowDurations {
		if x == m {
			return true
		}
	}
	return false
}

// loadZone aceita só nomes IANA com "/" (America/Porto_Velho) ou UTC: "Local" dependeria
// do relógio do container, e o nome vai para a janela gravada.
func loadZone(tz string) (*time.Location, error) {
	if tz != "UTC" && (!strings.Contains(tz, "/") || len(tz) > 64 || strings.ContainsAny(tz, " .\\")) {
		return nil, errors.New("fuso inválido")
	}
	return time.LoadLocation(tz)
}
