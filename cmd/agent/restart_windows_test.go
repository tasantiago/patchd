package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

type runnerGravadorWin struct{ linhas []string }

func (r *runnerGravadorWin) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.linhas = append(r.linhas, name+" "+strings.Join(args, " | "))
	return nil, nil
}

func TestReinicioAgendadoWindows(t *testing.T) {
	r := &runnerGravadorWin{}
	if err := newRestart(r)(context.Background(), 7, 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(r.linhas) != 1 || !strings.HasSuffix(strings.SplitN(r.linhas[0], " ", 2)[0], `System32\shutdown.exe`) ||
		!strings.Contains(r.linhas[0], "/r | /t | 900 | /d | p:2:17 | /c | patchd (job 7): este computador vai reiniciar em 15 minuto(s)") {
		t.Errorf("%v", r.linhas)
	}
}

func TestReinicioNumaTelaWindows(t *testing.T) {
	r := &runnerGravadorWin{}
	into, out := newRestartInto(context.Background(), r)
	ctx := context.Background()
	for _, tela := range []string{jobs.RebootIntoBIOS, jobs.RebootIntoOptions} {
		if err := into(ctx, 7, 5*time.Minute, tela); err != nil {
			t.Fatal(err)
		}
		if err := out(ctx, tela); err != nil {
			t.Fatal(err)
		}
	}
	quer := []string{
		"/r | /fw | /t | 300 | /d | p:2:4 | /c | patchd (job 7): este computador vai reiniciar em 5 minuto(s) e parar na tela da BIOS",
		"/a | /fw",
		"/r | /o | /t | 300 | /d | p:2:4 | /c | patchd (job 7): este computador vai reiniciar em 5 minuto(s) e parar nas opções de inicialização",
	}
	if len(r.linhas) != len(quer) {
		t.Fatalf("%v", r.linhas)
	}
	for i := range quer {
		if !strings.Contains(r.linhas[i], quer[i]) {
			t.Errorf("%d: %q sem %q", i, r.linhas[i], quer[i])
		}
	}
}
