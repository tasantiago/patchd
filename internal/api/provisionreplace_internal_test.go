package api

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
)

// O antigo que ainda fala: só conta um dia depois da entrega, por 90 dias, e quando ninguém disse que ele fica.
func TestTrocadosAindaEmUso(t *testing.T) {
	agora := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	a := &api{now: func() time.Time { return agora }}
	for nome, c := range map[string]struct {
		entregue, visto time.Duration // há quanto tempo
		antigo, estado  string
		outra           bool // ele ganhou outra ficha depois
		quer            int
	}{
		"em uso":             {48 * time.Hour, time.Hour, provision.OldLater, provision.Delivered, false, 1},
		"ninguém disse":      {48 * time.Hour, time.Hour, "", provision.Delivered, false, 1},
		"no mesmo dia":       {5 * time.Hour, time.Minute, provision.OldTaken, provision.Delivered, false, 0},
		"parou de falar":     {240 * time.Hour, 230 * time.Hour, provision.OldTaken, provision.Delivered, false, 0},
		"fica, de propósito": {48 * time.Hour, time.Hour, provision.OldStays, provision.Delivered, false, 0},
		"faz muito tempo":    {91 * 24 * time.Hour, time.Hour, "", provision.Delivered, false, 0},
		"cancelada":          {48 * time.Hour, time.Hour, "", provision.Canceled, false, 0},
		"já em outra":        {48 * time.Hour, time.Hour, "", provision.Delivered, true, 0},
	} {
		fim := agora.Add(-c.entregue)
		fichas := []provision.Order{{ID: 1, State: c.estado, Hostname: "PC-NOVO", ReplacesID: "velho", ClosedAt: &fim, Delivery: &provision.Delivery{Old: c.antigo}}, {ID: 2, State: provision.Delivered, ReplacesID: "sumiu", ClosedAt: &fim}}
		if c.outra {
			fichas = append(fichas, provision.Order{ID: 3, State: provision.Prepared, MachineID: "velho", CreatedAt: fim.Add(time.Hour)})
		}
		l := a.replacedStillInUse(map[string]equip{"velho": {ID: "velho", Name: "PC-VELHO", LastSeen: agora.Add(-c.visto)}}, fichas)
		if len(l) != c.quer {
			t.Errorf("%s: %+v", nome, l)
		}
	}
}
