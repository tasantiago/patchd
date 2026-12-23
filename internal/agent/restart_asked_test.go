package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// docs/macos.md: o reinício que a TI pede vai mesmo sem o sinal de pendente; a recusa e a desistência chegam ao servidor com o
// motivo; e o job das campanhas, que depende do sinal, continua recusado no Mac.
func TestReinicioPedidoPelaTI(t *testing.T) {
	srv, id, cred := novoServidor(t)
	pub, priv, _ := jobs.GenerateKey()
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, &bytes.Buffer{})
	a.MachineID, a.JobKey = id, pub
	boot := time.Now().UTC().Add(-time.Hour)
	a.RebootStatus = func(context.Context) (protocol.RebootStatus, error) {
		return protocol.RebootStatus{LastBoot: &boot, Note: "sem sinal"}, nil
	}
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
	pedido, _ := jobs.RebootAskedParamsJSON(5*time.Minute, false)

	// Um agente que não sabe atender recusa.
	if s, d := pede(pedido, nil); s != jobs.StateRejected || !strings.Contains(d, "só reinicia pelo patchd quando há um reinício pendente") {
		t.Errorf("sem RestartAsked: %s %s", s, d)
	}
	var veio string
	var erro error
	a.RestartAsked = func(_ context.Context, _ int64, d time.Duration, force bool) error {
		veio = fmt.Sprint(d, force)
		return erro
	}
	desistiu := ""
	a.RestartHeld = func() string { why := desistiu; desistiu = ""; return why }
	// O das campanhas depende do sinal.
	if s, d := pede(jobs.RebootParamsJSON(5 * time.Minute)); s != jobs.StateRejected || !strings.Contains(d, "peça o reinício na página da máquina") || veio != "" {
		t.Errorf("sem o sinal: %s %s %q", s, d, veio)
	}
	// A recusa do Mac vai com o motivo, sem o prefixo de dentro.
	erro = fmt.Errorf("%w: o FileVault está ligado e não há ninguém na frente deste Mac", jobs.ErrRefused)
	if s, d := pede(pedido, nil); s != jobs.StateRejected || d != "recusado pelo agente: o FileVault está ligado e não há ninguém na frente deste Mac" {
		t.Errorf("recusa: %s %s", s, d)
	}
	// Marcado: espera a volta da máquina.
	erro = nil
	if s, d := pede(jobs.RebootAskedParamsJSON(15*time.Minute, true)); s != jobs.StateDelivered || veio != "15m0s true" {
		t.Errorf("marcado: %s %s %q", s, d, veio)
	}
	if st, _ := loadState(a.DataDir); st.PendingReboot == nil {
		t.Fatal("o reinício marcado não ficou no estado")
	}
	// O agente desistiu: o job termina adiado, com o que segurou, e outro pedido pode ir.
	desistiu = "o reinício foi cancelado: TextEdit continuou aberto, e pode haver algo por salvar"
	a.CheckIn(ctx)
	l, _ := srv.st.Jobs(ctx, id, 1)
	if l[0].State != jobs.StatePostponed || !strings.Contains(l[0].Detail, "TextEdit continuou aberto") {
		t.Errorf("desistência: %s %s", l[0].State, l[0].Detail)
	}
	if st, _ := loadState(a.DataDir); st.PendingReboot != nil {
		t.Error("o reinício cancelado ficou no estado")
	}
	// E o que deu certo.
	if s, _ := pede(pedido, nil); s != jobs.StateDelivered {
		t.Errorf("de novo: %s", s)
	}
	boot = time.Now().UTC().Add(time.Minute)
	a.CheckIn(ctx)
	if l, _ = srv.st.Jobs(ctx, id, 1); l[0].State == jobs.StateDelivered || strings.Contains(l[0].Detail, "cancelado") {
		t.Errorf("depois do boot: %s %s", l[0].State, l[0].Detail)
	}
}
