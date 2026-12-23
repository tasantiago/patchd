package macrestart

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/protocol"
)

// bancada é um Mac de mentira, com um relógio que só anda quando alguém espera.
type bancada struct {
	mu       sync.Mutex
	hora     time.Time
	quem     []protocol.LoggedUser
	abertos  map[string][]string // uid → programas
	teimosos map[string]time.Duration
	fechando map[string]time.Time
	fv       string
	quebrado bool // o osascript não responde
	avisos   []string
	marcado  string
	cancelou int
	dormiu   func(n int) // chamada a cada espera, com quantas já houve
	esperas  int
	eventos  []string
}

func (b *bancada) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case name == "/usr/bin/id":
		return []byte(map[string]string{"ana.souza": "501", "rui.lima": "502"}[args[1]]), nil
	case name == fdesetupPath:
		if b.fv == "" {
			return nil, errors.New("exit status 1")
		}
		return []byte(b.fv), nil
	case name == pkillPath:
		b.cancelou++
		b.marcado = ""
		b.eventos = append(b.eventos, "cancelado")
		return nil, nil
	case name == "/bin/launchctl":
		if b.quebrado {
			return nil, errors.New("osascript: erro")
		}
		uid, js := args[1], args[len(args)-1]
		var out []string
		var ficam []string
		for _, p := range b.abertos[uid] {
			if quando, ok := b.fechando[p]; ok && !b.hora.Before(quando) {
				continue // terminou de fechar
			}
			ficam = append(ficam, p)
			if strings.Contains(js, "CLOSE = true") {
				if d, teimoso := b.teimosos[p]; !teimoso {
					b.fechando[p] = b.hora
				} else if d > 0 {
					b.fechando[p] = b.hora.Add(d)
				}
			}
			out = append(out, fmt.Sprintf(`{"id":"exemplo.%s","name":%q}`, p, p))
		}
		b.abertos[uid] = ficam
		if strings.Contains(js, "CLOSE = true") {
			b.eventos = append(b.eventos, b.hora.Format("15:04:05")+" pediu para fechar "+uid)
		}
		return []byte("[" + strings.Join(out, ",") + "]"), nil
	}
	return nil, fmt.Errorf("comando que não conheço: %s", name)
}

func nova(quem ...string) (*bancada, *Restarter) {
	b := &bancada{hora: time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC), abertos: map[string][]string{}, teimosos: map[string]time.Duration{}, fechando: map[string]time.Time{}, fv: "FileVault is Off.\n"}
	for i, q := range quem {
		b.quem = append(b.quem, protocol.LoggedUser{Account: q, Session: protocol.SessionConsole, Active: i == 0})
	}
	agora := func() time.Time { b.mu.Lock(); defer b.mu.Unlock(); return b.hora }
	r := &Restarter{Run: b, Now: agora, Spawn: func(f func()) { f() }, Log: func(string, ...any) {},
		Mac: macsession.Mac{Run: b, Users: func(context.Context) ([]protocol.LoggedUser, error) { return b.quem, nil }},
		Start: func(_ context.Context, name string, args ...string) error {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.marcado = name + " " + strings.Join(args[:2], " ")
			return nil
		},
		Tell: func(_ context.Context, title, text string) (string, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.avisos = append(b.avisos, b.hora.Format("15:04:05")+" "+text)
			return "", nil
		},
		Sleep: func(ctx context.Context, d time.Duration) bool {
			if ctx.Err() != nil {
				return false
			}
			b.mu.Lock()
			b.hora = b.hora.Add(d)
			b.esperas++
			b.mu.Unlock()
			if b.dormiu != nil {
				b.dormiu(b.esperas)
			}
			return ctx.Err() == nil
		}}
	return b, r
}

func (b *bancada) confere(t *testing.T, r *Restarter, marcado, held string, eventos ...string) {
	t.Helper()
	if b.marcado != marcado {
		t.Errorf("marcado: %q, quero %q", b.marcado, marcado)
	}
	if got := r.TakeHeld(); got != held {
		t.Errorf("desistiu: %q, quero %q", got, held)
	}
	if r.TakeHeld() != "" {
		t.Error("a resposta se lê uma vez")
	}
	if !slices.Equal(b.eventos, eventos) {
		t.Errorf("eventos: %q, quero %q", b.eventos, eventos)
	}
}

const quinze = "/sbin/shutdown -r +15"

func TestReiniciaDepoisDeFecharTudo(t *testing.T) {
	b, r := nova("ana.souza", "rui.lima")
	b.abertos["501"], b.abertos["502"] = []string{"TextEdit", "Safari"}, []string{"Pages"}
	b.teimosos["Pages"] = 20 * time.Second // a pessoa responde à janela a tempo
	if err := r.Schedule(t.Context(), 7, 15*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	b.confere(t, r, quinze, "", "14:13:30 pediu para fechar 501", "14:13:30 pediu para fechar 502")
	quer := []string{"14:00:00 Este Mac vai reiniciar às " + b.quinze() + ", em 15 minutos, a pedido da equipe de TI.\n\nSalve o que estiver aberto. Um pouco antes, os programas fecham sozinhos; se algum pedir para salvar, responda na janela dele.",
		"14:10:00 Este Mac vai reiniciar às " + b.quinze() + ", em 5 minutos, a pedido da equipe de TI.\n\nSalve o que estiver aberto. Um pouco antes, os programas fecham sozinhos; se algum pedir para salvar, responda na janela dele."}
	if !slices.Equal(b.avisos, quer) {
		t.Errorf("avisos:\n%q\nquero\n%q", b.avisos, quer)
	}
}

func (b *bancada) quinze() string {
	return time.Date(2026, 12, 23, 14, 15, 0, 0, time.UTC).Local().Format("15:04")
}

// Um programa com algo por salvar segura o reinício: o trabalho da pessoa vale mais.
func TestProgramaAbertoSeguraOReinicio(t *testing.T) {
	b, r := nova("ana.souza")
	avisou := 0
	r.Held = func() { avisou++ }
	b.abertos["501"] = []string{"TextEdit", "Safari", "Pages"}
	b.teimosos["TextEdit"], b.teimosos["Pages"] = 0, 0
	if err := r.Schedule(t.Context(), 7, 5*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	b.confere(t, r, "", "o reinício foi cancelado: TextEdit e Pages continuaram abertos, e pode haver algo por salvar", "14:03:30 pediu para fechar 501", "cancelado")
	if avisou != 1 || len(b.avisos) != 2 || !strings.HasPrefix(b.avisos[1], "14:04:3") || !strings.Contains(b.avisos[1], "foi cancelado, porque TextEdit e Pages continuaram abertos.") {
		t.Errorf("avisos: %d %q", avisou, b.avisos)
	}
}

// Cancelado por outro pedido enquanto os programas fechavam: não conta como desistência, nem avisa a pessoa.
func TestCanceladoEnquantoFecha(t *testing.T) {
	b, r := nova("ana.souza")
	b.abertos["501"], b.teimosos["TextEdit"] = []string{"TextEdit"}, 0
	b.dormiu = func(n int) {
		if n == 3 { // a espera até fechar, e duas conferências
			_ = r.Abort(context.Background())
		}
	}
	if err := r.Schedule(t.Context(), 7, 5*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	b.confere(t, r, "", "", "14:03:30 pediu para fechar 501", "cancelado")
	if len(b.avisos) != 1 {
		t.Errorf("avisos: %q", b.avisos)
	}
}

// A desistência que ninguém leu não vale para o pedido seguinte.
func TestDesistenciaVelhaNaoContaDeNovo(t *testing.T) {
	b, r := nova("ana.souza")
	b.abertos["501"], b.teimosos["TextEdit"] = []string{"TextEdit"}, 0
	_ = r.Schedule(t.Context(), 7, 5*time.Minute, false)
	b.abertos["501"] = nil
	if err := r.Schedule(t.Context(), 8, 15*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	if why := r.TakeHeld(); why != "" || b.marcado != quinze {
		t.Errorf("%q %q", why, b.marcado)
	}
}

// Sem conseguir olhar a sessão, não se sabe se há algo por salvar: não reinicia.
func TestSemVerOsProgramasNaoReinicia(t *testing.T) {
	b, r := nova("ana.souza")
	b.quebrado = true
	if err := r.Schedule(t.Context(), 7, 5*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	if why := r.TakeHeld(); b.marcado != "" || !strings.Contains(why, "não deu para conferir se há algo por salvar") {
		t.Errorf("reiniciou: %q %q", b.marcado, why)
	}
}

func TestForcadoNaoFechaNemDesiste(t *testing.T) {
	b, r := nova("ana.souza")
	b.fv = "FileVault is On.\n"
	b.abertos["501"], b.teimosos["TextEdit"] = []string{"TextEdit"}, 0
	if err := r.Schedule(t.Context(), 7, 15*time.Minute, true); err != nil {
		t.Fatal(err)
	}
	b.confere(t, r, quinze, "")
	if len(b.avisos) != 2 || !strings.Contains(b.avisos[0], "Salve agora o que estiver aberto: o que não for salvo se perde.") || !strings.Contains(b.avisos[0], "digite a sua senha na tela") {
		t.Errorf("avisos: %q", b.avisos)
	}
}

// Com o FileVault, o Mac espera a senha antes de subir. Sem ninguém na frente, ficaria fora da rede.
func TestFileVaultSemNinguemNaFrente(t *testing.T) {
	for nome, c := range map[string]struct {
		fv     string
		quem   []string
		force  bool
		recusa bool
	}{
		"ligado, ninguém":              {"FileVault is On.\n", nil, false, true},
		"ligado, ninguém, assim mesmo": {"FileVault is On.\n", nil, true, false},
		"não deu para saber, ninguém":  {"", nil, false, true},
		"ainda cifrando, ninguém":      {"FileVault is On.\nEncryption in progress: Percent completed = 40\n", nil, false, true},
		"desligado, ninguém":           {"FileVault is Off.\n", nil, false, false},
		"ligado, com gente":            {"FileVault is On.\n", []string{"ana.souza"}, false, false},
	} {
		b, r := nova(c.quem...)
		b.fv = c.fv
		err := r.Schedule(t.Context(), 7, 15*time.Minute, c.force)
		if errors.Is(err, jobs.ErrRefused) != c.recusa || c.recusa != (b.marcado == "") {
			t.Errorf("%s: %v %q", nome, err, b.marcado)
		}
		if len(c.quem) == 0 && len(b.avisos) > 0 {
			t.Errorf("%s: avisou a tela de entrada: %q", nome, b.avisos)
		}
	}
	// A conta que ficou aberta na troca rápida não é alguém na frente do Mac.
	b, r := nova("ana.souza")
	b.fv, b.quem[0].Active = "FileVault is On.\n", false
	if err := r.Schedule(t.Context(), 7, 15*time.Minute, false); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("sessão de fundo: %v", err)
	}
}

func TestCancelarOReinicio(t *testing.T) {
	b, r := nova("ana.souza")
	var acompanha func()
	r.Spawn = func(f func()) { acompanha = f }
	b.abertos["501"] = []string{"TextEdit"}
	if err := r.Schedule(t.Context(), 7, 15*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	if err := r.Abort(t.Context()); err != nil || b.marcado != "" || b.cancelou != 1 {
		t.Fatalf("cancelar: %v %q", err, b.marcado)
	}
	acompanha() // o acompanhamento do pedido cancelado não fecha nada nem conta uma desistência
	b.confere(t, r, "", "", "cancelado")
	r.Start = func(context.Context, string, ...string) error { return errors.New("sem o shutdown") }
	if err := r.Schedule(t.Context(), 8, 15*time.Minute, false); err == nil {
		t.Error("não marcou, e não disse")
	}
}

// Quebrados, os minutos sobem: o shutdown só conta minutos inteiros, e o aviso não pode ser menor que o prometido.
func TestMinutosInteiros(t *testing.T) {
	b, r := nova()
	if err := r.Schedule(t.Context(), 7, 4*time.Minute+10*time.Second, false); err != nil || b.marcado != "/sbin/shutdown -r +5" {
		t.Errorf("%v %q", err, b.marcado)
	}
}
