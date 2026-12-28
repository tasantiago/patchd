package api

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
)

func TestCartaoDaBancada(t *testing.T) {
	agora := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	a := &api{now: func() time.Time { return agora }}
	hoje := a.startOfDay(agora)
	antes := func(d time.Duration) *time.Time { x := agora.Add(-d); return &x }
	prazo := agora.Add(time.Hour)
	b := provision.Playbook{After: []string{"A", "B", "Linux: C"}}
	for nome, c := range map[string]struct {
		o            provision.Order
		coluna       int
		aviso, conta string
	}{
		"nova":              {provision.Order{State: provision.Prepared, CreatedAt: agora.Add(-time.Hour)}, 0, "", ""},
		"esperando":         {provision.Order{State: provision.Prepared, CreatedAt: agora.Add(-73 * time.Hour)}, 0, "esperando a autorização", ""},
		"vencida":           {provision.Order{State: provision.Authorized, AuthorizedAt: antes(80 * time.Hour), ExpiresAt: antes(8 * time.Hour)}, 0, "a autorização venceu", ""},
		"autorizada":        {provision.Order{State: provision.Authorized, AuthorizedAt: antes(time.Hour), ExpiresAt: &prazo}, 1, "", "até "},
		"computador errado": {provision.Order{State: provision.Authorized, AuthorizedAt: antes(time.Hour), ExpiresAt: &prazo, Stage: provision.StageWrong, StageAt: antes(time.Minute)}, 1, "em outro computador", ""},
		"instalando":        {provision.Order{State: provision.Installing, ExpiresAt: &prazo, Stage: provision.StageStarted, StageAt: antes(time.Hour)}, 2, "", "A instalação começou"},
		"sem sinal":         {provision.Order{State: provision.Installing, ExpiresAt: &prazo, Stage: provision.StageCopied, StageAt: antes(4 * time.Hour)}, 2, "sem sinal", ""},
		"voltou":            {provision.Order{State: provision.Installed, ImageOS: provision.Windows, InstalledAt: antes(time.Hour), Steps: []provision.Tick{{Step: "A"}}}, 3, "", "falta um passo"},
		"voltou faz tempo":  {provision.Order{State: provision.Installed, ImageOS: provision.Linux, InstalledAt: antes(100 * time.Hour)}, 3, "esperando a entrega", "faltam 3 passos"},
		"entregue hoje":     {provision.Order{State: provision.Delivered, ClosedAt: antes(time.Hour), Delivery: &provision.Delivery{To: "Rui"}}, 4, "", "com Rui"},
		"entregue ontem":    {provision.Order{State: provision.Delivered, ClosedAt: antes(20 * time.Hour)}, -1, "", ""},
		"cancelada":         {provision.Order{State: provision.Canceled, ClosedAt: antes(time.Hour)}, -1, "", ""},
	} {
		l, x := a.benchCard(c.o, b, hoje)
		if l != c.coluna || !strings.Contains(x.Alert, c.aviso) || c.aviso == "" && x.Alert != "" || !strings.Contains(x.Note, c.conta) {
			t.Errorf("%s: coluna %d, %+v", nome, l, x)
		}
	}
	if g := a.benchLine([]provision.Order{{Hostname: "PC-1", State: provision.Prepared, CreatedAt: agora.Add(-99 * time.Hour)}, {Hostname: "PC-2", State: provision.Prepared, CreatedAt: agora}}, b); g != "Esperando a autorização: PC-1" {
		t.Errorf("a frase do robô: %q", g)
	}
	for d, quer := range map[time.Duration]string{0: "—", 20 * time.Second: "1 min", 40 * time.Minute: "40 min", 2*time.Hour + 2*time.Minute: "2 h", 2*time.Hour + 20*time.Minute: "2 h 20 min", 30 * time.Hour: "30 h", 75 * time.Hour: "3 dias"} {
		if g := spanText(d); g != quer {
			t.Errorf("%s: %q, quero %q", d, g, quer)
		}
	}
}
