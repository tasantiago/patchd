package api

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// lojaFechada: a página é fechada logo depois de o job ser criado, e o banco recusa a conexão fechada, como o PostgreSQL.
type lojaFechada struct {
	*store.Memory
	fecha context.CancelFunc
}

func (l lojaFechada) CreateJob(ctx context.Context, j store.NewJob) error {
	defer l.fecha()
	return l.Memory.CreateJob(ctx, j)
}

func (l lojaFechada) AttachBIOSJob(ctx context.Context, id, job int64, at time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return l.Memory.AttachBIOSJob(ctx, id, job, at)
}

func (l lojaFechada) CancelJob(ctx context.Context, id int64, by string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return l.Memory.CancelJob(ctx, id, by)
}

// A senha da BIOS nunca vai para o computador sem a guarda saber por qual job.
func TestSenhaDaBIOSComAPaginaFechada(t *testing.T) {
	const id = "bios-1"
	guarda, _ := machinebox.Generate()
	pub, _ := machinebox.Public(guarda)
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	_, chave, _ := jobs.GenerateKey()
	st := store.NewMemory()
	if _, err := st.SaveInventory(t.Context(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: id}}); err != nil {
		t.Fatal(err)
	}
	pw, _ := biospw.Generate()
	envelope, err := biospw.Seal(pub, id, pw)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := st.CreateBIOSPassword(t.Context(), store.BIOSPassword{MachineID: id, Escrow: envelope, EscrowKeyID: machinebox.KeyID(pub), CreatedAt: time.Now(), CreatedBy: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, fecha := context.WithCancel(t.Context())
	a := &api{store: lojaFechada{st, fecha}, jobKey: chave, now: time.Now}
	WithBIOSEscrow(guarda)(a)
	job, ok, err := a.issueBIOSWrite(ctx, id, b, biosFacts{Firmware: &protocol.Firmware{Interface: protocol.FirmwareHP}, BoxKey: caixaPub, BoxKeyID: machinebox.KeyID(caixaPub)}, biosCurrent{}, "ana")
	if err != nil || !ok || ctx.Err() == nil {
		t.Fatalf("%d %v %v", job, ok, err)
	}
	if l, _ := st.BIOSPasswords(t.Context(), id); len(l) != 1 || l[0].JobID != job {
		t.Errorf("a guarda não sabe do job %d: %+v", job, l)
	}
}
