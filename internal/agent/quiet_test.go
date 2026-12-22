package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O job de campanha espera a reunião: volta adiado sem tocar na máquina, e o fim dela libera o
// pedido novo. Sem o "não atrapalhar" no job (o que a pessoa pediu), nada espera.
func TestJobEsperaReuniao(t *testing.T) {
	srv, id, cred := novoServidor(t)
	pub, priv, _ := jobs.GenerateKey()
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, &bytes.Buffer{})
	a.MachineID, a.JobKey = id, pub
	var adiante time.Duration
	a.now = func() time.Time { return time.Now().Add(adiante) }
	reuniao := true
	a.InCall = func() bool { return reuniao }
	instalou := 0
	a.ThirdParty = func(context.Context, int64, jobs.ThirdPartyParams) (string, error) {
		instalou++
		return "ok", nil
	}
	a.WinUpdate = func(context.Context, int64, jobs.WinUpdateParams) (string, error) { instalou++; return "ok", nil }
	ctx := context.Background()
	a.CheckIn(ctx)
	antes := buscas.Load()
	p := jobs.ThirdPartyParams{App: "firefox", Version: "145.0", SHA256: strings.Repeat("ab", 32), Size: 10, Installer: "nullsoft", Args: []string{"/S"}, Quiet: true}
	raw, _ := json.Marshal(p)
	wu, _ := json.Marshal(jobs.WinUpdateParams{Updates: []jobs.WinUpdate{{ID: "11111111-2222-3333-4444-555555555555", KB: "5000001"}}, Quiet: true})
	j1 := criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeThirdParty, raw })
	j2 := criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeWinUpdate, wu })
	a.CheckIn(ctx)
	for _, j := range []int64{j1, j2} {
		if row := estadoDoJob(srv, id, j); row.State != jobs.StatePostponed || !strings.Contains(row.Detail, jobs.ErrBusy.Error()) {
			t.Fatalf("job %d: %s %s", j, row.State, row.Detail)
		}
	}
	if instalou != 0 || buscas.Load() != antes {
		t.Fatalf("na reunião, nada roda na máquina: instalou %d, buscas %d", instalou, buscas.Load()-antes)
	}
	if a.checkQuiet() {
		t.Fatal("ainda em reunião")
	}
	// O intervalo entre duas reuniões não conta como fim.
	reuniao = false
	if a.checkQuiet() {
		t.Fatal("acabou de sair")
	}
	adiante = 3 * time.Minute
	reuniao = true
	a.checkQuiet()
	reuniao = false
	adiante = 6 * time.Minute
	if a.checkQuiet() {
		t.Fatal("a contagem recomeça")
	}
	adiante = 11 * time.Minute
	if !a.checkQuiet() || !slices.Equal(a.takeUnblocked(), []int64{j1, j2}) {
		t.Fatalf("livre há 5 min: %v", a.takeUnblocked())
	}
	if a.checkQuiet() {
		t.Error("avisa uma vez só")
	}
	a.CheckIn(ctx)
	if n, _ := srv.st.MarkJobsUnblocked(ctx, id, []int64{j1, j2}, time.Now()); n != 0 {
		t.Error("o servidor não marcou os liberados")
	}
	// O que não pede espera vai na hora, com reunião e tudo.
	reuniao = true
	p.Quiet = false
	raw, _ = json.Marshal(p)
	criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeThirdParty, raw })
	a.CheckIn(ctx)
	if instalou != 1 {
		t.Errorf("sem o não atrapalhar: instalou %d", instalou)
	}
}

func agenteEmReuniao(t *testing.T) (a *Agent, passa func(time.Duration), reuniao *bool) {
	t.Helper()
	agora, on := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC), true
	srv, _, cred := novoServidor(t)
	a = agenteDeTeste(t, srv, cred, &atomic.Int32{}, io.Discard)
	a.now = func() time.Time { return agora }
	a.InCall = func() bool { return on }
	return a, func(d time.Duration) { agora = agora.Add(d) }, &on
}

// O microfone que nunca solta segura uma vez, por 4 h; depois disso, nunca mais (até ser visto
// livre).
func TestEsperaTemLimite(t *testing.T) {
	a, passa, reuniao := agenteEmReuniao(t)
	if !a.quietHold(1) {
		t.Fatal("primeira vez: espera")
	}
	passa(quietMax - time.Minute)
	if a.checkQuiet() || !a.quietHold(2) {
		t.Fatal("dentro do prazo: espera")
	}
	passa(time.Minute)
	if !a.checkQuiet() {
		t.Fatal("no limite, libera mesmo em reunião")
	}
	for _, d := range []time.Duration{0, 24 * time.Hour, 72 * time.Hour} {
		if passa(d); a.checkQuiet() || a.quietHold(3) {
			t.Fatalf("depois do limite, sempre ocupado (%v): não espera de novo", d)
		}
	}
	// Visto livre: um prazo novo.
	*reuniao = false
	a.checkQuiet()
	passa(quietFree)
	a.checkQuiet()
	*reuniao = true
	if !a.quietHold(4) {
		t.Fatal("visto livre depois do prazo: volta a esperar")
	}
}

// Quem atende telefone o dia inteiro: muitas reuniões curtas gastam as vezes, e não o dia.
func TestEsperaTemLimiteDeVezes(t *testing.T) {
	a, passa, reuniao := agenteEmReuniao(t)
	adiou := 0
	for i := range int64(12) {
		*reuniao = true
		if a.quietHold(2*i + 1) {
			adiou++
			if !a.quietHold(2*i + 2) {
				t.Fatal("dois jobs na mesma reunião contam uma vez")
			}
		}
		*reuniao = false
		a.checkQuiet()
		passa(quietFree)
		a.checkQuiet()
	}
	if adiou != quietTimes {
		t.Errorf("adiou %d vezes, o limite é %d", adiou, quietTimes)
	}
	passa(quietRenew)
	*reuniao = true
	if !a.quietHold(99) {
		t.Error("no dia seguinte, espera de novo")
	}
}

func TestApresentacaoDaCentral(t *testing.T) {
	srv, _, cred := novoServidor(t)
	a := agenteDeTeste(t, srv, cred, &atomic.Int32{}, io.Discard)
	a.Presenting() // antes de o laço começar
	var adiante time.Duration
	a.now = func() time.Time { return time.Now().Add(adiante) }
	if a.quietHold(1) {
		t.Error("agente que não sabe esperar (fora do Windows)")
	}
	a.InCall = func() bool { return false }
	if !a.quietHold(1) {
		t.Error("com a apresentação, espera")
	}
	adiante = presentingFor + time.Second
	if a.quietHold(2) {
		t.Error("a Central parou de avisar: acabou")
	}
}

// O reinício já agendado que cairia no meio de uma reunião é cancelado perto da hora, volta adiado
// e não vira falha; sem reunião, ou sem conseguir cancelar, segue.
func TestReinicioNaoCaiNaReuniao(t *testing.T) {
	srv, id, cred := novoServidor(t)
	pub, priv, _ := jobs.GenerateKey()
	a := agenteDeTeste(t, srv, cred, &atomic.Int32{}, io.Discard)
	a.MachineID, a.JobKey = id, pub
	var adiante time.Duration
	a.now = func() time.Time { return time.Now().Add(adiante) }
	reuniao := false
	a.InCall = func() bool { return reuniao }
	sim, boot := true, time.Now().UTC().Add(-time.Hour)
	a.RebootStatus = func(context.Context) (protocol.RebootStatus, error) {
		return protocol.RebootStatus{Pending: &sim, LastBoot: &boot}, nil
	}
	a.Restart = func(context.Context, int64, time.Duration) error { return nil }
	cancelou, falha := 0, error(nil)
	a.AbortRestart = func(context.Context) error { cancelou++; return falha }
	ctx := context.Background()
	a.CheckIn(ctx)
	raw, _ := jobs.RebootParamsJSON(30 * time.Minute)
	raw, err := jobs.WithQuiet(jobs.TypeReboot, raw)
	if err != nil {
		t.Fatal(err)
	}
	job := criaJob(t, srv, priv, id, func(j *jobs.Job) { j.Type, j.Params = jobs.TypeReboot, raw })
	a.CheckIn(ctx)
	st, _ := loadState(a.DataDir)
	if st.PendingReboot == nil || !st.PendingReboot.Quiet {
		t.Fatalf("agendado: %+v", st.PendingReboot)
	}
	reuniao = true
	adiante = 20 * time.Minute
	if a.checkQuietReboot(ctx) || cancelou != 0 {
		t.Fatal("ainda longe da hora: a reunião pode acabar antes")
	}
	// O agente reiniciou no meio do caminho: a vigia volta do estado.
	a.qs.reboot = nil
	a.restoreState()
	adiante = 28 * time.Minute
	falha = errors.New("sem permissão")
	if a.checkQuietReboot(ctx) || len(a.qs.waiting) != 0 {
		t.Fatal("não cancelou: nada a contar")
	}
	falha = nil
	if !a.checkQuietReboot(ctx) || cancelou != 2 {
		t.Fatalf("cancelou %d", cancelou)
	}
	a.CheckIn(ctx)
	if row := estadoDoJob(srv, id, job); row.State != jobs.StatePostponed || !strings.Contains(row.Detail, "cancelado") {
		t.Fatalf("job: %s %s", row.State, row.Detail)
	}
	if st, _ := loadState(a.DataDir); st.PendingReboot != nil {
		t.Error("o estado ainda guarda o reinício cancelado")
	}
	reuniao = false
	a.checkQuiet()
	adiante += quietFree
	if !a.checkQuiet() || !slices.Equal(a.takeUnblocked(), []int64{job}) {
		t.Error("acabou a reunião: o reinício pode ser pedido de novo")
	}
	if a.checkQuietReboot(ctx) {
		t.Error("nada agendado")
	}
}
