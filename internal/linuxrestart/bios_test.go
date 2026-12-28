package linuxrestart

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

type placa struct {
	linhas   []string
	resposta string
	falha    map[string]error // por pedaço do comando
}

func (p *placa) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	l := name + " " + strings.Join(args, " ")
	p.linhas = append(p.linhas, l)
	for k, err := range p.falha {
		if strings.Contains(l, k) {
			return nil, err
		}
	}
	return []byte(p.resposta + "\n"), nil
}

// O recado à placa sai antes do shutdown, e volta atrás se ele falha: senão, o próximo reinício pararia na BIOS sem ninguém ter pedido.
func TestReinicioNaTelaDaBIOS(t *testing.T) {
	ctx := context.Background()
	p := &placa{resposta: `s "yes"`}
	if !CanOpenBIOS(ctx, p) {
		t.Error("a placa que aceita")
	}
	for _, r := range []string{`s "na"`, `s "no"`, ""} {
		if CanOpenBIOS(ctx, &placa{resposta: r}) {
			t.Errorf("%q não é um sim", r)
		}
	}
	if CanOpenBIOS(ctx, &placa{falha: map[string]error{"CanReboot": errors.New("sem logind")}}) {
		t.Error("sem o logind")
	}

	novo := func(p *placa, avisos *[]string) *Restarter {
		return &Restarter{Run: p, Now: time.Now, Scheduled: func() bool { return true }, Log: t.Logf, Spawn: func(f func()) { f() },
			Sleep: func(context.Context, time.Duration) bool { return false },
			Tell: func(_ context.Context, _, text string) (string, error) {
				*avisos = append(*avisos, text)
				return "", nil
			}}
	}
	var avisos []string
	p = &placa{}
	if err := novo(p, &avisos).ScheduleInto(ctx, 9, 5*time.Minute, jobs.RebootIntoBIOS); err != nil {
		t.Fatal(err)
	}
	if len(p.linhas) != 2 || !strings.HasSuffix(p.linhas[0], "SetRebootToFirmwareSetup b true") || !strings.HasPrefix(p.linhas[1], shutdownPath+" -r +5 patchd (job 9)") {
		t.Errorf("%q", p.linhas)
	}
	if len(avisos) != 1 || !strings.Contains(avisos[0], "parar na tela da BIOS") {
		t.Errorf("o aviso: %q", avisos)
	}

	p = &placa{falha: map[string]error{shutdownPath: errors.New("quebrou")}}
	if err := novo(p, &avisos).ScheduleInto(ctx, 9, 5*time.Minute, jobs.RebootIntoBIOS); err == nil {
		t.Error("o shutdown falhou, e ninguém soube")
	}
	if n := len(p.linhas); n != 3 || !strings.HasSuffix(p.linhas[2], "SetRebootToFirmwareSetup b false") {
		t.Errorf("o recado ficou na placa: %q", p.linhas)
	}
	p = &placa{}
	if err := novo(p, &avisos).ScheduleInto(ctx, 9, 5*time.Minute, jobs.RebootIntoOptions); !errors.Is(err, jobs.ErrRefused) || len(p.linhas) != 0 {
		t.Errorf("as opções são do Windows: %v %q", err, p.linhas)
	}
}
