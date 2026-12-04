package store

import (
	"context"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// Toda pergunta do catálogo (jobs.Sensors) é aceita pelo banco: o sensor novo sem a migração
// que o põe na regra da tabela vira falha interna ao perguntar.
func TestBancoAceitaTodosOsSensores(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	pg := NewPostgres(pool)
	for _, s := range jobs.Sensors {
		if _, err := pg.CreateQuestion(ctx, Question{Sensor: s, Arg: "x", Target: "todas", Machines: 1, CreatedBy: "t"}); err != nil {
			t.Errorf("sensor %q: %v", s, err)
		}
	}
}
