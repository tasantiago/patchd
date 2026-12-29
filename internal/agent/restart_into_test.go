package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// docs/bios-config.md, seção 11: o reinício que para numa tela vai sem o sinal de pendente; se ele não acontece, ou se outro mais cedo toma o lugar
// dele, o recado sai da placa, para o próximo reinício não parar na BIOS sem ninguém ter pedido.
func TestReinicioQueParaNaBIOS(t *testing.T) {
	srv, id, cred := novoServidor(t)
	pub, priv, _ := jobs.GenerateKey()
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, &bytes.Buffer{})
	a.MachineID, a.JobKey = id, pub
	boot, pendente := time.Now().UTC().Add(-time.Hour), true
	a.RebootStatus = func(context.Context) (protocol.RebootStatus, error) {
		return protocol.RebootStatus{LastBoot: &boot, Pending: &pendente}, nil
	}
	var comum, telas, saiu []string
	a.Restart = func(_ context.Context, _ int64, d time.Duration) error { comum = append(comum, d.String()); return nil }
	a.AbortRestart = func(context.Context) error { return nil }
	ctx := context.Background()
	a.CheckIn(ctx)
	pede := func(raw json.RawMessage, err error) (state, detail string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeReboot, raw })
		a.CheckIn(ctx)
		l, _ := srv.st.Jobs(ctx, id, 1)
		return l[0].State, l[0].Detail
	}
	if s, d := pede(jobs.RebootIntoParamsJSON(30*time.Minute, jobs.RebootIntoBIOS)); s != jobs.StateRejected || !strings.Contains(d, "nem parar na tela da BIOS") || len(comum) != 0 {
		t.Errorf("sem saber: %s %s %v", s, d, comum)
	}
	a.RestartInto = func(_ context.Context, _ int64, d time.Duration, tela string) error {
		telas = append(telas, tela+" "+d.String())
		return nil
	}
	a.StayOut = func(_ context.Context, tela string) error { saiu = append(saiu, tela); return nil }
	if s, _ := pede(jobs.RebootIntoParamsJSON(30*time.Minute, jobs.RebootIntoBIOS)); s != jobs.StateDelivered || strings.Join(telas, ",") != "bios 30m0s" || len(comum) != 0 {
		t.Fatalf("marcado: %s %v %v", s, telas, comum)
	}
	// Um comum, mais cedo, toma o lugar: vai o de sempre, e o recado sai.
	if s, _ := pede(jobs.RebootParamsJSON(5 * time.Minute)); s != jobs.StateDelivered || strings.Join(comum, ",") != "5m0s" || strings.Join(saiu, ",") != "bios" {
		t.Errorf("trocado: %s %v %v", s, comum, saiu)
	}
	// Marcado de novo, e cancelado na máquina: passada a hora, o recado sai.
	st, _ := loadState(a.DataDir)
	st.PendingReboot = &PendingReboot{JobID: 99, BootBefore: boot, At: time.Now().UTC().Add(-time.Hour), Into: jobs.RebootIntoBIOS}
	if n := a.resolveReboot(ctx, &st); n != 0 || st.PendingReboot != nil || strings.Join(saiu, ",") != "bios,bios" {
		t.Errorf("não aconteceu: %d %v", n, saiu)
	}
	// Sem esperar o ciclo (o computador pode estar sem rede): a vigia de cada minuto apaga cinco minutos depois da hora, uma vez, e pede o ciclo.
	saiu = nil
	marcado := &PendingReboot{JobID: 99, BootBefore: boot, At: time.Now().UTC().Add(-4 * time.Minute), Into: jobs.RebootIntoBIOS}
	a.watchReboot(marcado)
	if a.checkStayOut(ctx) || len(saiu) != 0 {
		t.Errorf("ainda pode estar desligando: %v", saiu)
	}
	marcado.At = marcado.At.Add(-2 * time.Minute)
	a.watchReboot(marcado)
	if !a.checkStayOut(ctx) || a.checkStayOut(ctx) || strings.Join(saiu, ",") != "bios" {
		t.Errorf("cancelado: %v", saiu)
	}
	marcado.BootBefore = boot.Add(-2 * time.Hour)
	a.watchReboot(marcado)
	if a.checkStayOut(ctx) || len(saiu) != 1 {
		t.Errorf("aconteceu: %v", saiu)
	}
	marcado.Into, marcado.BootBefore = "", boot
	a.watchReboot(marcado)
	if a.checkStayOut(ctx) || len(saiu) != 1 {
		t.Errorf("sem recado na placa: %v", saiu)
	}
	saiu = []string{"bios", "bios"}
	// O que aconteceu não apaga nada: a placa já leu o recado.
	st.PendingReboot = &PendingReboot{JobID: 99, BootBefore: boot.Add(-2 * time.Hour), At: time.Now().UTC(), Into: jobs.RebootIntoBIOS}
	if n := a.resolveReboot(ctx, &st); n != 99 || len(saiu) != 2 {
		t.Errorf("aconteceu: %d %v", n, saiu)
	}
}
