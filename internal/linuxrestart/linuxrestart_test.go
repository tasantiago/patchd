package linuxrestart

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
)

// bancada: um relógio que só anda quando alguém espera, e o que aparece na tela.
type bancada struct {
	hora     time.Time
	comandos []string
	avisos   []string
	marcado  bool
	falha    error // do shutdown
	tela     error // do aviso
	log      int
	dormiu   func()
}

func (b *bancada) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	b.comandos = append(b.comandos, name+" "+strings.Join(args, " "))
	if b.falha == nil {
		b.marcado = args[0] == "-r"
	}
	return nil, b.falha
}

func (b *bancada) restarter() *Restarter {
	return &Restarter{Run: b, Now: func() time.Time { return b.hora }, Spawn: func(f func()) { f() }, Scheduled: func() bool { return b.marcado }, Log: func(string, ...any) { b.log++ },
		Tell: func(_ context.Context, titulo, texto string) (string, error) {
			b.avisos = append(b.avisos, b.hora.Format("15:04")+" "+titulo+": "+texto)
			return "ana", b.tela
		},
		Sleep: func(ctx context.Context, d time.Duration) bool {
			b.hora = b.hora.Add(d)
			if b.dormiu != nil {
				b.dormiu()
			}
			return ctx.Err() == nil
		}}
}

func aBancada() *bancada { return &bancada{hora: time.Date(2026, 12, 24, 14, 0, 0, 0, time.Local)} }

func TestAvisaNaTelaEDeNovoPertoDaHora(t *testing.T) {
	b := aBancada()
	if err := b.restarter().Schedule(t.Context(), 42, 3*time.Hour+30*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(b.comandos) != 1 || !strings.HasPrefix(b.comandos[0], "/usr/sbin/shutdown -r +180 patchd (job 42): esta máquina vai reiniciar em 180 minuto(s)") {
		t.Errorf("%q", b.comandos)
	}
	if len(b.avisos) != 2 || !strings.HasPrefix(b.avisos[0], "14:00 "+Title) || !strings.Contains(b.avisos[0], "às 17:00, em 180 minutos") || !strings.Contains(b.avisos[0], "o que não for salvo se perde") ||
		!strings.HasPrefix(b.avisos[1], "16:55") || !strings.Contains(b.avisos[1], "às 17:00, em 5 minutos") {
		t.Errorf("%q", b.avisos)
	}
}

func TestReinicioPertoAvisaUmaVezSo(t *testing.T) {
	for _, d := range []time.Duration{time.Minute, 2 * time.Minute, 10 * time.Minute} {
		b := aBancada()
		if err := b.restarter().Schedule(t.Context(), 1, d); err != nil || len(b.avisos) != 1 {
			t.Errorf("%v: %v %q", d, err, b.avisos)
		}
	}
	if g := Notice(aBancada().hora, aBancada().hora.Add(time.Minute), forUpdates); !strings.Contains(g, "vai reiniciar em 1 minuto,") {
		t.Errorf("%q", g)
	}
}

func TestReinicioCanceladoNaoAvisaDeNovo(t *testing.T) {
	// Um administrador, com "shutdown -c".
	b := aBancada()
	b.dormiu = func() { b.marcado = false }
	if err := b.restarter().Schedule(t.Context(), 1, time.Hour); err != nil || len(b.avisos) != 1 {
		t.Errorf("%v %q", err, b.avisos)
	}
	// O próprio agente, porque a TI pediu outro mais cedo.
	b = aBancada()
	r := b.restarter()
	b.dormiu = func() {
		b.dormiu = nil
		if err := r.Abort(t.Context()); err != nil {
			t.Error(err)
		}
	}
	if err := r.Schedule(t.Context(), 1, time.Hour); err != nil || len(b.avisos) != 1 || !slices.Contains(b.comandos, "/usr/sbin/shutdown -c") {
		t.Errorf("%v %q %q", err, b.avisos, b.comandos)
	}
}

func TestSemReinicioNaoHaAviso(t *testing.T) {
	b := aBancada()
	b.falha = errors.New("sem o logind")
	if err := b.restarter().Schedule(t.Context(), 1, time.Hour); err == nil || len(b.avisos) != 0 {
		t.Errorf("%v %q", err, b.avisos)
	}
}

func TestSemNinguemNaTelaOReinicioSegue(t *testing.T) {
	b := aBancada()
	b.tela = askscreen.ErrNoUser
	if err := b.restarter().Schedule(t.Context(), 1, time.Hour); err != nil || b.log != 0 {
		t.Errorf("ninguém na tela não é defeito: %v, %d no log", err, b.log)
	}
	b = aBancada()
	b.tela = askscreen.ErrNoDialog
	if err := b.restarter().Schedule(t.Context(), 1, time.Hour); err != nil || b.log != 2 {
		t.Errorf("sem como avisar, fica no log: %v, %d", err, b.log)
	}
}
