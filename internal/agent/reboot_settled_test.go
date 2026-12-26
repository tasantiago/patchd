package agent

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A pessoa reinicia pelo menu do Windows, sem job: o check-in seguinte conta ao servidor. Antes, o painel e a Central cobravam o
// reinício já feito até a busca do outro dia.
func TestReinicioFeitoPelaPessoaChegaAoServidor(t *testing.T) {
	srv, id, cred := novoServidor(t)
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, io.Discard)
	pendente, boot, leituras := true, time.Now().UTC().Add(-48*time.Hour), 0
	var falha error
	agora := func() protocol.RebootStatus {
		p, b := pendente, boot
		return protocol.RebootStatus{Pending: &p, LastBoot: &b}
	}
	a.RebootStatus = func(context.Context) (protocol.RebootStatus, error) { leituras++; return agora(), falha }
	a.Scan = func(context.Context) protocol.PatchScanReport {
		buscas.Add(1)
		rb := agora()
		return protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC(), Scans: []protocol.ScanResult{{Source: "wua-default"}}, Reboot: &rb}
	}
	ciclo := func(quer int32, caso string) {
		t.Helper()
		if out := a.CheckIn(t.Context()); out != outcomeOK {
			t.Fatalf("%s: %v", caso, out)
		}
		if n := buscas.Load(); n != quer {
			t.Fatalf("%s: %d busca(s), quer %d", caso, n, quer)
		}
	}
	noServidor := func(quer bool, caso string) {
		t.Helper()
		ms, err := srv.st.Machines(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if m.ID == id && (m.RebootPending == nil || *m.RebootPending != quer) {
				t.Errorf("%s: o servidor mostra %v", caso, m.RebootPending)
			}
		}
	}
	ciclo(1, "a busca do dia")
	noServidor(true, "a busca do dia")
	ciclo(1, "ainda não reiniciou")
	falha = errors.New("sem resposta")
	pendente = false
	ciclo(1, "a leitura falhou")
	falha = nil

	// Reiniciou, e a pendência acabou.
	boot = time.Now().UTC().Add(time.Second)
	ciclo(2, "depois de reiniciar")
	noServidor(false, "depois de reiniciar")
	leituras = 0
	ciclo(2, "sem pendência, nada a conferir")
	if leituras != 0 {
		t.Errorf("%d leitura(s) do reinício num computador sem pendência", leituras)
	}

	// Reiniciou, e a pendência continua: uma busca, e não uma por check-in.
	st, err := loadState(a.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	pendente, st.RebootPending = true, true
	st.LastScanAt, boot = time.Now().UTC().Add(-3*time.Hour), time.Now().UTC().Add(-2*time.Hour)
	if err := saveState(a.DataDir, st); err != nil {
		t.Fatal(err)
	}
	ciclo(3, "reiniciou e continua")
	ciclo(3, "a mesma pendência, já contada")
	noServidor(true, "reiniciou e continua")
}
