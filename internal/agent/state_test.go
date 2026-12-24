package agent

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Rede e discos (Aula 12.1) vão em todo check-in, sem envio à parte; uma falha parcial da
// coleta vai junto (em errors) e aparece no log do agente.
func TestCheckinLevaEstado(t *testing.T) {
	srv, id, cred := novoServidor(t)
	var buscas atomic.Int32
	var log bytes.Buffer
	a := agenteDeTeste(t, srv, cred, &buscas, &log)
	coletas := 0
	a.State = func(context.Context) protocol.MachineState {
		coletas++
		return protocol.MachineState{CollectedAt: time.Now().UTC(),
			Interfaces: []protocol.NetInterface{{Name: "eth0", IPv4: []string{"192.0.2.1/24"}, Up: true}},
			Disks:      []protocol.Disk{{Mount: "C:", FS: "NTFS", TotalBytes: 100, FreeBytes: 10}},
			Errors:     []string{"discos: D: volume bloqueado"}}
	}
	ctx := context.Background()
	for range 2 {
		if out := a.CheckIn(ctx); out != outcomeOK {
			t.Fatalf("ciclo: %v", out)
		}
	}
	if coletas != 2 || srv.conta("/api/v1/agent/checkin") != 2 {
		t.Errorf("uma coleta por check-in: coletas=%d checkins=%d", coletas, srv.conta("/api/v1/agent/checkin"))
	}
	h, _, _ := srv.st.HostState(ctx, id)
	if h.State == nil || len(h.State.Disks) != 1 || h.State.Disks[0].Mount != "C:" || h.CheckinAddr != "127.0.0.1" {
		t.Errorf("estado no servidor: %+v", h)
	}
	if !strings.Contains(log.String(), "coleta de rede e discos incompleta") {
		t.Errorf("falha parcial no log:\n%s", log.String())
	}

	// Sem coletor (State nil), o check-in vai como antes.
	a.State = nil
	if out := a.CheckIn(ctx); out != outcomeOK {
		t.Fatalf("sem coletor: %v", out)
	}
}

// Uma leitura que não volta não prende o agente: ele continua no ar, sem o estado, e não abre outra coleta por cima da que está presa.
func TestCheckinSemEsperarUmaColetaPresa(t *testing.T) {
	antes := stateWait
	stateWait = 50 * time.Millisecond
	t.Cleanup(func() { stateWait = antes })
	srv, id, cred := novoServidor(t)
	var buscas atomic.Int32
	var log bytes.Buffer
	a := agenteDeTeste(t, srv, cred, &buscas, &log)
	solta := make(chan struct{})
	var coletas atomic.Int32
	a.State = func(context.Context) protocol.MachineState {
		if coletas.Add(1) == 2 {
			<-solta
		}
		return protocol.MachineState{CollectedAt: time.Now().UTC(), Disks: []protocol.Disk{{Mount: fmt.Sprintf("/%d", coletas.Load()), TotalBytes: 100, FreeBytes: 10}}}
	}
	contato := func(quer string) {
		t.Helper()
		if out := a.CheckIn(t.Context()); out != outcomeOK {
			t.Fatalf("check-in: %v", out)
		}
		if h, _, _ := srv.st.HostState(t.Context(), id); h.State == nil || h.State.Disks[0].Mount != quer {
			t.Errorf("no servidor: %+v; quero %s", h.State, quer)
		}
	}
	contato("/1")
	contato("/1") // a segunda coleta prende: vale a de antes
	contato("/1") // e continua presa
	if n := coletas.Load(); n != 2 || !strings.Contains(log.String(), "não terminou a tempo") || !strings.Contains(log.String(), "continua presa") {
		t.Errorf("%d coletas; log:\n%s", n, log.String())
	}
	close(solta)
	for fim := time.Now().Add(5 * time.Second); len(a.stuckState) == 0 && time.Now().Before(fim); time.Sleep(time.Millisecond) {
	}
	contato("/3")

	// Um pânico na coleta também não derruba o agente.
	a.State = func(context.Context) protocol.MachineState { panic("disco esquisito") }
	contato("/3")
	if !strings.Contains(log.String(), "disco esquisito") {
		t.Error("o pânico não foi ao log")
	}
}
