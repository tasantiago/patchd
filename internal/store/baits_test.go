package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoIscas interface {
	SaveBaitHits(ctx context.Context, machineID string, hits []protocol.BaitHit, at time.Time) (int, error)
	BaitHits(ctx context.Context, f BaitFilter) ([]BaitHit, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

func testarIscas(t *testing.T, st contratoIscas, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Second)
	registra("note-a")
	registra("note-b")
	hit := protocol.BaitHit{At: agora, Folder: `C:\Users\ana\isca`, What: []string{"fotos.jpg: conteúdo trocado", "x\x00y"}, Isolated: true,
		Writers: []protocol.BaitWriter{{Name: "cifra.exe", PID: 42, Bytes: 1 << 40}}}
	salva := func(id string, quer int, l ...protocol.BaitHit) {
		t.Helper()
		if n, err := st.SaveBaitHits(ctx, id, l, agora.Add(time.Minute)); err != nil || n != quer {
			t.Fatalf("%s: %d %v, quero %d", id, n, err, quer)
		}
	}
	salva("note-a", 1, hit)
	salva("note-a", 1, protocol.BaitHit{At: agora.Add(time.Hour), Folder: "y", Error: "sem firewall"}, hit) // o agente repete
	salva("note-b", 1, hit)
	l, err := st.BaitHits(ctx, BaitFilter{MachineID: "note-a"})
	if err != nil || len(l) != 2 || l[0].Error != "sem firewall" || !l[1].Isolated || len(l[1].Writers) != 1 || l[1].Writers[0].Bytes != 1<<40 || l[1].What[1] != "x\ufffdy" {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := st.BaitHits(ctx, BaitFilter{Since: agora.Add(time.Hour)}); len(l) != 0 {
		t.Errorf("desde depois: %+v", l)
	}
	if err := st.MergeMachines(ctx, "note-b", "note-a", "o mesmo equipamento", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.BaitHits(ctx, BaitFilter{MachineID: "note-b"}); len(l) != 0 {
		t.Errorf("ficou no registro incorporado: %+v", l)
	}
}

func TestIscasMemoria(t *testing.T) {
	st := NewMemory()
	testarIscas(t, st, registraMaquinas(t, st))
}

func TestIscasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarIscas(t, st, registraMaquinas(t, st))
	if _, err := st.Prune(t.Context(), Retention{History: 90 * 24 * time.Hour, Jobs: 100 * 24 * time.Hour}, time.Now().Add(200*24*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.BaitHits(t.Context(), BaitFilter{}); len(l) != 0 {
		t.Errorf("retenção: %+v", l)
	}
}
