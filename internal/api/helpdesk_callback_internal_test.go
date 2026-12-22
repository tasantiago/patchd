package api

import (
	"testing"
	"time"
)

func TestHoraDoRetorno(t *testing.T) {
	loc := time.FixedZone("-03", -3*3600)
	terca := time.Date(2026, 12, 22, 23, 50, 0, 0, loc) // 02:50 UTC do dia seguinte
	for escolha, quer := range map[string]string{"30min": "amanhã às 00:20", "1h": "amanhã às 00:50", "amanha": "amanhã às 09:00", "segunda": "28/12 às 09:00", "hora": "24/12 às 14:30"} {
		at, err := callbackAt(escolha, "2026-12-24T14:30", terca.UTC(), loc)
		if err != nil || callbackText(at, terca.UTC(), loc) != quer {
			t.Errorf("%s: %s %v", escolha, callbackText(at, terca, loc), err)
		}
	}
	segunda := time.Date(2026, 12, 21, 8, 0, 0, 0, loc)
	if at, _ := callbackAt("segunda", "", segunda, loc); at.Day() != 28 {
		t.Errorf("na segunda, é a próxima: %s", at)
	}
	if at, _ := callbackAt("segunda", "", segunda.AddDate(0, 0, -1), loc); at.Day() != 21 {
		t.Errorf("no domingo, é amanhã: %s", at)
	}
	if callbackText(segunda.Add(time.Hour), segunda, loc) != "hoje às 09:00" {
		t.Error("hoje")
	}
	for _, x := range [][2]string{{"", ""}, {"hora", ""}, {"hora", "24/12"}, {"nunca", ""}} {
		if _, err := callbackAt(x[0], x[1], terca, loc); err == nil {
			t.Errorf("%v: aceitou", x)
		}
	}
}
