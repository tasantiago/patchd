package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"github.com/tasantiago/patchd/internal/protocol"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/recovery"
)

func TestServicoVistoPeloSystemd(t *testing.T) {
	for nome, c := range map[string]struct {
		show string
		quer recovery.Service
	}{
		"de pé":         {"LoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=enabled\n", recovery.Service{Enabled: true, Running: true}},
		"parado":        {"LoadState=loaded\nActiveState=inactive\nSubState=dead\nUnitFileState=enabled\n", recovery.Service{Enabled: true}},
		"desativado":    {"LoadState=loaded\nActiveState=inactive\nSubState=dead\nUnitFileState=disabled\n", recovery.Service{}},
		"caindo sempre": {"LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nUnitFileState=enabled\n", recovery.Service{Enabled: true}},
		"parando":       {"LoadState=loaded\nActiveState=deactivating\nSubState=stop-sigterm\nUnitFileState=enabled\n", recovery.Service{Enabled: true, Busy: true}},
		"bloqueado":     {"LoadState=masked\nActiveState=inactive\nSubState=dead\nUnitFileState=masked\n", recovery.Service{Blocked: true}},
		"sem a unidade": {"LoadState=not-found\nActiveState=inactive\nSubState=dead\nUnitFileState=\n", recovery.Service{}},
		"falhou de vez": {"LoadState=loaded\nActiveState=failed\nSubState=failed\nUnitFileState=enabled\n", recovery.Service{Enabled: true}},
		"até reiniciar": {"LoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=enabled-runtime\n", recovery.Service{Enabled: true, Running: true}},
	} {
		if s := systemdService(showProperties(c.show), false, false); s != c.quer {
			t.Errorf("%s: %+v, e não %+v", nome, s, c.quer)
		}
	}
}

func TestServicoDesligadoNoLaunchd(t *testing.T) {
	out := "disabled services = {\n\t\t\"com.exemplo.outro\" => disabled\n\t\t\"" + launchdLabel + "\" => enabled\n\t\t\"velho\" => true\n\t}\n"
	for l, quer := range map[string]bool{launchdLabel: false, "com.exemplo.outro": true, "velho": true, "nenhum": false} {
		if launchdDisabled(out, l) != quer {
			t.Errorf("%s: %v", l, !quer)
		}
	}
	p := recoveryPlist("rotulo", "/usr/local/sbin/patchd-recovery", []string{"-data-dir", "/tmp/a & b"})
	if err := xml.Unmarshal([]byte(p), new(struct{})); err != nil || !strings.Contains(p, "<string>/tmp/a &amp; b</string>") || !strings.Contains(p, "<string>recovery</string>") {
		t.Errorf("%v\n%s", err, p)
	}
	if u := recoveryUnit("/usr/local/sbin/patchd-recovery", []string{"-data-dir", "/tmp/a b%"}); !strings.Contains(u, `ExecStart=/usr/local/sbin/patchd-recovery service recovery -data-dir "/tmp/a b%%"`+"\n") {
		t.Error(u)
	}
}

// guarda é a recuperação vista pelo agente, num computador de mentira.
type guarda struct {
	*recoveryGuard
	existe, atual bool
	erro          error
	feito         []string
	agora         time.Time
}

func novaGuarda(t *testing.T) *guarda {
	g := &guarda{agora: time.Now()}
	g.recoveryGuard = &recoveryGuard{dir: t.TempDir(), logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: func() time.Time { return g.agora },
		state: func([]string) (bool, bool, error) { return g.existe, g.atual, nil },
		install: func([]string) error {
			g.feito, g.existe, g.atual = append(g.feito, "pôr"), g.erro == nil, g.erro == nil
			return g.erro
		},
		remove: func() error { g.feito, g.existe, g.atual = append(g.feito, "tirar"), false, false; return nil }}
	return g
}

func (g *guarda) quer(t *testing.T, que string, feito ...string) {
	t.Helper()
	if !slices.Equal(g.feito, feito) {
		t.Errorf("%s: %q, e não %q", que, g.feito, feito)
	}
	g.feito = nil
}

func TestCopiaGuardadaEhADaVersaoQueFunciona(t *testing.T) {
	g := novaGuarda(t)
	g.Started()
	g.quer(t, "a primeira vez", "pôr")
	g.Started()
	g.CheckedIn(false)
	g.quer(t, "já está")

	g.atual = false // o agente se atualizou
	g.agora = g.agora.Add(recoveryCheck)
	g.Started()
	g.quer(t, "a versão nova ainda não provou nada: a cópia da anterior fica")
	g.CheckedIn(false)
	g.quer(t, "falou com o servidor", "pôr")

	g.existe, g.atual = false, false // alguém tirou, ou o antivírus
	g.agora = g.agora.Add(recoveryCheck)
	g.Started()
	g.CheckedIn(false)
	g.quer(t, "no mesmo dia, não insiste")
	g.agora = g.agora.Add(recoveryAgain)
	g.CheckedIn(false)
	g.quer(t, "no dia seguinte", "pôr")

	g.CheckedIn(true)
	if g.quer(t, "o servidor desligou", "tirar"); !recovery.Off(g.dir) {
		t.Error("e não ficou anotado")
	}
	g.Started()
	g.CheckedIn(true)
	g.quer(t, "continua desligada")
	g.CheckedIn(false)
	g.quer(t, "ligou de novo", "pôr")

	g.existe, g.atual = false, false
	g.agora = g.agora.Add(2 * recoveryAgain)
	if err := recovery.Pause(g.dir, g.agora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	g.Started()
	g.quer(t, "em pausa")

	g = novaGuarda(t)
	g.erro = errors.New("acesso negado")
	g.Started()
	g.Started()
	g.quer(t, "o que falhou também espera", "pôr")
}

func TestSinalDeVidaDoServico(t *testing.T) {
	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, para := context.WithCancel(context.Background())
	for range 3 {
		newHeartbeat(context.Background(), dir, logger)
	}
	h := newHeartbeat(ctx, dir, logger)
	prazo := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	h.Next(prazo)
	if a, ok := recovery.ReadAlive(dir); !ok || a.Short != 3 || !a.Next.Equal(prazo) || a.Stopped {
		t.Errorf("%+v", a)
	}
	h.Good()
	if a, _ := recovery.ReadAlive(dir); a.Short != 0 {
		t.Errorf("falou com o servidor: %+v", a)
	}
	para()
	for fim := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if a, _ := recovery.ReadAlive(dir); a.Stopped {
			break
		} else if time.Now().After(fim) {
			t.Fatal("o sistema pediu a parada, e não ficou anotado")
		}
	}
	h.Next(prazo) // o check-in que ainda terminava
	if a, _ := recovery.ReadAlive(dir); !a.Stopped {
		t.Error("a anotação se perdeu")
	}
	newHeartbeat(context.Background(), dir, logger)
	if a, _ := recovery.ReadAlive(dir); a.Short != 0 || a.Stopped {
		t.Errorf("parado de propósito e iniciado de novo: %+v", a)
	}
}

// O processo pode acabar antes de a anotação feita à parte chegar ao disco: a do fim não depende dela.
func TestAnotaAParadaAntesDeSair(t *testing.T) {
	dir, logger := t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil))
	h := newHeartbeat(context.Background(), dir, logger)
	ctx, para := context.WithCancel(context.Background())
	h.Leaving(ctx)
	if a, _ := recovery.ReadAlive(dir); a.Stopped {
		t.Error("saiu sem ninguém pedir, e ficou como pedido")
	}
	para()
	h.Leaving(ctx)
	if a, _ := recovery.ReadAlive(dir); !a.Stopped {
		t.Error("a parada pedida não ficou anotada")
	}
}

func TestPausa(t *testing.T) {
	for s, quer := range map[string]time.Duration{"30m": 30 * time.Minute, "2h": 2 * time.Hour, "3d": 72 * time.Hour, "30d": recovery.MaxPause} {
		if d, err := pauseTime(s); err != nil || d != quer {
			t.Errorf("%s: %v %v", s, d, err)
		}
	}
	for _, s := range []string{"", "d", "0", "-1h", "31d", "9999999999d", "10s", "amanhã", "1d2h"} {
		if d, err := pauseTime(s); err == nil {
			t.Errorf("%q aceito: %v", s, d)
		}
	}
	if !requireAdmin(io.Discard) {
		t.Skip("a pausa exige administrador")
	}
	dir := t.TempDir()
	look := func(k string) (string, bool) { return dir, k == "PATCHD_DATA_DIR" }
	var out bytes.Buffer
	if c := runService([]string{"pause", "3h"}, look, &out, &out); c != exitOK || !strings.Contains(out.String(), "service resume") {
		t.Fatalf("%d %s", c, &out)
	}
	if ate, on := recovery.Paused(dir, time.Now()); !on || time.Until(ate) < 2*time.Hour {
		t.Error(ate, on)
	}
	if c := runService([]string{"resume"}, look, &out, &out); c != exitOK {
		t.Fatalf("%d %s", c, &out)
	}
	if _, on := recovery.Paused(dir, time.Now()); on {
		t.Error("a pausa continua")
	}
	if c := runService([]string{"pause", "um dia"}, look, &out, &out); c != exitConfig {
		t.Error(c)
	}
}

func TestRecuperacaoSemPastaDeDados(t *testing.T) {
	var out bytes.Buffer
	falta := filepath.Join(t.TempDir(), "nao-existe")
	if c := runRecovery([]string{"-data-dir", falta}, os.LookupEnv, &out); c == exitOK {
		t.Error("sem a pasta de dados, disse que está tudo bem")
	}
	if _, err := os.Stat(falta); err == nil {
		t.Error("criou a pasta, sem a proteção que ela precisa ter")
	}
}

// Sem credencial que sirva, pôr o agente de volta não adianta: a recuperação não conta como falha da versão. Com um registro à espera, ela segue valendo.
func TestRecuperacaoSemCredencial(t *testing.T) {
	dir := t.TempDir()
	if !identityLost(dir) {
		t.Error("sem o arquivo")
	}
	if err := os.WriteFile(credential.Path(dir), []byte("\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !identityLost(dir) {
		t.Error("estragada")
	}
	if err := saveOffline(dir, offlineEnrollment{ServerURL: "https://patchd.exemplo.local", Token: "t"}); err != nil {
		t.Fatal(err)
	}
	if identityLost(dir) {
		t.Error("à espera do registro")
	}
	dir = t.TempDir()
	if err := credential.Save(dir, credential.Credential{MachineID: "m", Credential: "c"}); err != nil {
		t.Fatal(err)
	}
	if identityLost(dir) {
		t.Error("inteira")
	}
}

type semServico struct{ recovery.Host }

func (semServico) Look(context.Context) (recovery.Service, error) {
	return recovery.Service{Program: true, Installed: true, Blocked: true}, nil
}
func (semServico) Why(context.Context, time.Time) string { return "" }

// Sem o servidor, a recuperação guarda e não insiste a cada olhada. O que ele recusa por estar errado não é mandado para sempre.
func TestRecuperacaoContaAoServidor(t *testing.T) {
	var responde, pedidos atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.RecoveryPath {
			return
		}
		pedidos.Add(1)
		w.WriteHeader(int(responde.Load()))
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	for _, c := range []struct {
		primeira int
	}{{http.StatusServiceUnavailable}, {http.StatusUnprocessableEntity}} {
		dir := t.TempDir()
		if err := credential.Save(dir, credential.Credential{MachineID: "m", Credential: "c", ServerURL: srv.URL}); err != nil {
			t.Fatal(err)
		}
		agora := time.Now()
		k := &recovery.Keeper{Host: semServico{}, Dir: dir, Every: time.Minute, Now: func() time.Time { return agora }, Sleep: func(context.Context, time.Duration) {},
			Lock: func() (func(), bool, error) { return func() {}, true, nil }, Log: func(string, ...any) {}}
		anda := func(minutos int) {
			t.Helper()
			for range minutos {
				agora = agora.Add(time.Minute)
				if err := recoveryStep(t.Context(), k, agentConfig{DataDir: dir}, slog.New(slog.DiscardHandler)); err != nil {
					t.Fatal(err)
				}
			}
		}
		pedidos.Store(0)
		responde.Store(int32(c.primeira))
		anda(13) // cinco de espera, e as outras olhadas
		n := pedidos.Load()
		responde.Store(http.StatusOK)
		anda(6)
		if n != 1 && c.primeira != http.StatusServiceUnavailable || pedidos.Load() == n && c.primeira == http.StatusServiceUnavailable {
			t.Errorf("%d: %d pedidos, depois %d", c.primeira, n, pedidos.Load())
		}
		pedidos.Store(0)
		anda(5)
		if pedidos.Load() != 0 {
			t.Errorf("%d: contou de novo o que o servidor já sabe", c.primeira)
		}
	}
}
