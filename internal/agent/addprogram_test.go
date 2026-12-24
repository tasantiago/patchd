package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O job instalar (Linux): o agente instala e manda o inventário antes do resultado; o servidor só conclui se o programa apareceu nele.
func TestInstalarProgramaPorJob(t *testing.T) {
	srv, id, cred := novoServidor(t)
	pub, priv, _ := jobs.GenerateKey()
	var buscas atomic.Int32
	log := &bytes.Buffer{}
	a := agenteDeTeste(t, srv, cred, &buscas, log)
	a.MachineID, a.JobKey = id, pub
	pacote := func(nome string) protocol.Software {
		return protocol.Software{Name: nome, Version: "1.0", Scope: "machine", Source: protocol.SourceDpkg}
	}
	pc := &maquinaWindows{sw: []protocol.Software{pacote("bash")}}
	a.Inventory = pc.inventario
	ctx := context.Background()
	a.CheckIn(ctx)
	params, _ := json.Marshal(jobs.InstallParams{App: "vlc", Name: "VLC", LinuxPackages: jobs.LinuxPackages{Apt: []string{"vlc"}}})
	roda := func() store.JobRow {
		t.Helper()
		j := criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeInstall, params })
		a.CheckIn(ctx)
		return estadoDoJob(srv, id, j)
	}
	// Quem não é Linux: recusado.
	if e := roda(); e.State != jobs.StateRejected || !strings.Contains(e.Detail, "só o Linux") {
		t.Fatalf("sem a instalação: %+v", e)
	}
	var pedidos []jobs.InstallParams
	a.AddProgram = func(_ context.Context, _ int64, p jobs.InstallParams) (string, error) {
		pedidos = append(pedidos, p)
		pc.troca(pacote("bash"), pacote("vlc"))
		return "VLC instalado pelo apt: vlc 1.0", nil
	}
	if e := roda(); e.State != jobs.StateDone || e.Detail != "VLC instalado pelo apt: vlc 1.0" || len(pedidos) != 1 || pedidos[0].App != "vlc" {
		t.Fatalf("instalou: %+v\n%s", e, log)
	}
	select { // o painel fica sabendo já do que o computador passou a saber fazer
	case <-a.wakeChan():
	default:
		t.Error("o próximo contato não foi antecipado")
	}
	// "ok" sem o programa no inventário: falhou.
	pc.troca(pacote("bash"))
	a.CheckIn(ctx)
	a.AddProgram = func(context.Context, int64, jobs.InstallParams) (string, error) { return "ok", nil }
	if e := roda(); e.State != jobs.StateFailed || !strings.Contains(e.Detail, "ainda não mostra VLC") {
		t.Errorf("não apareceu: %+v", e)
	}
	for quer, err := range map[string]error{
		jobs.StateRejected + ": tiraria outro":    fmt.Errorf("%w: tiraria outro", jobs.ErrRefused),
		jobs.StatePostponed + ": apt ocupado":     fmt.Errorf("%w: apt ocupado", jobs.ErrRetry),
		jobs.StateFailed + ": o disco está cheio": errors.New("o disco está cheio"),
	} {
		a.AddProgram = func(context.Context, int64, jobs.InstallParams) (string, error) { return "", err }
		estado, motivo, _ := strings.Cut(quer, ": ")
		if e := roda(); e.State != estado || !strings.Contains(e.Detail, "agente: "+motivo) && !strings.Contains(e.Detail, "falha: "+motivo) {
			t.Errorf("%s: %+v", quer, e)
		}
	}
}
