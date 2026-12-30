package localadmin

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
)

// contaFalsa é a conta de fábrica, em memória.
type contaFalsa struct {
	desligada bool
	teimosa   bool // uma política a desliga na hora
	falha     error
	mudou     int
	dir       string
	agora     time.Time
	recusa    string
	anotada   bool // o prazo já estava no disco quando ela foi ligada
}

func (c *contaFalsa) liga(on bool) error {
	if c.falha != nil {
		return c.falha
	}
	if on {
		raw, _ := os.ReadFile(filepath.Join(c.dir, switchFile))
		c.anotada = strings.Contains(string(raw), `"until"`)
	}
	c.desligada = !on || c.teimosa
	return nil
}

func novaConta(t *testing.T) *contaFalsa {
	return &contaFalsa{desligada: true, dir: t.TempDir(), agora: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
}

// agente: o Switch de um agente que acabou de iniciar.
func (c *contaFalsa) agente() *Switch {
	s := newSwitch(c.dir, func(string, ...any) {})
	s.refusal = func() string { return c.recusa }
	s.account = func() (string, bool, error) { return "Administrador", c.desligada, nil }
	s.turn, s.now, s.Changed = c.liga, func() time.Time { return c.agora }, func() { c.mudou++ }
	return s
}

var cincoMinutos = jobs.LocalAdminOnParams{Guard: 7, Seconds: 300}

func TestContaLigadaNoAtendimento(t *testing.T) {
	c := novaConta(t)
	s := c.agente()
	d, err := s.TurnOn(t.Context(), 1, cincoMinutos)
	if err != nil || c.desligada || !c.anotada || c.mudou != 1 || !strings.Contains(d, "Administrador ligada") {
		t.Fatalf("%q %v, desligada %v, prazo gravado antes %v", d, err, c.desligada, c.anotada)
	}
	// Pedir de novo não estica o prazo.
	c.agora = c.agora.Add(4 * time.Minute)
	if d, err := s.TurnOn(t.Context(), 2, cincoMinutos); err != nil || !strings.Contains(d, "60 segundos") {
		t.Errorf("de novo: %q %v", d, err)
	}
	s.Tick()
	if c.desligada {
		t.Error("desligou antes do prazo")
	}
	// O computador reiniciou, o servidor sumiu, e o Windows recusou a primeira tentativa.
	s, c.agora, c.falha = c.agente(), c.agora.Add(time.Minute), errors.New("o Windows recusou")
	s.Tick()
	if c.falha = nil; c.desligada {
		t.Fatal("desligou com o Windows recusando?")
	}
	s = c.agente()
	if s.Tick(); !c.desligada || c.mudou != 2 {
		t.Fatalf("o prazo acabou, e a conta continua ligada (%d mudanças)", c.mudou)
	}
	// Alguém a ligou depois: não é mais com o patchd.
	c.desligada = false
	c.agora = c.agora.Add(time.Hour)
	if s.Tick(); c.desligada {
		t.Error("desligou uma conta que não foi ele que ligou")
	}
}

func TestContaQueJaEstavaLigadaFicaComoEsta(t *testing.T) {
	c := novaConta(t)
	c.desligada = false
	s := c.agente()
	if d, err := s.TurnOn(t.Context(), 1, cincoMinutos); err != nil || !strings.HasPrefix(d, jobs.LocalAdminWasOn) {
		t.Fatalf("%q %v", d, err)
	}
	c.agora = c.agora.Add(time.Hour)
	s.Tick()
	if was, err := s.Rotating(8); was || err != nil || c.desligada || c.mudou != 0 || s.Off() != nil || c.desligada {
		t.Errorf("mexeu na conta que a instituição deixou ligada: %v %v", was, err)
	}
}

func TestContaLigadaDesligaNaTrocaDaSenha(t *testing.T) {
	c := novaConta(t)
	s := c.agente()
	_, _ = s.TurnOn(t.Context(), 1, cincoMinutos)
	priv, _ := machinebox.Generate()
	pub, _ := machinebox.Public(priv)
	quando := ""
	r := Runner{BoxKeyID: machinebox.KeyID(pub), Open: func(p string, b []byte) ([]byte, error) { return machinebox.Open(priv, p, b) },
		Refusal: func() string { return "" }, Rotating: s.Rotating,
		Set: func(string) (string, bool, error) {
			quando = map[bool]string{true: "já desligada", false: "ainda ligada"}[c.desligada]
			return "Administrador", c.desligada, nil
		}}
	troca := func(guarda int64) string {
		t.Helper()
		b, _ := machinebox.Seal(pub, adminpw.PurposeMachine, []byte(adminpw.Generate()))
		d, err := r.Run(t.Context(), 1, jobs.LocalAdminParams{Guard: guarda, BoxKey: machinebox.KeyID(pub), New: base64.StdEncoding.EncodeToString(b)})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := troca(8); quando != "já desligada" || !strings.Contains(d, "foi desligada") {
		t.Errorf("%s: %q", quando, d)
	}
	if d := troca(9); !strings.Contains(d, "continua assim") {
		t.Errorf("sem atendimento: %q", d)
	}
	// O pedido de ligar que chegou depois da troca é da senha de antes, mesmo com o agente reiniciado.
	if _, err := c.agente().TurnOn(t.Context(), 2, cincoMinutos); !errors.Is(err, jobs.ErrRefused) || !c.desligada {
		t.Errorf("atrasado: %v", err)
	}
	// Não desligou: a senha troca do mesmo jeito, e o agente continua tentando.
	_, _ = s.TurnOn(t.Context(), 3, jobs.LocalAdminOnParams{Guard: 9, Seconds: 300})
	c.falha = errors.New("o Windows recusou")
	if d := troca(10); quando != "ainda ligada" || !strings.Contains(d, "ainda não desligou") {
		t.Errorf("%s: %q", quando, d)
	}
	c.falha, c.agora = nil, c.agora.Add(5*time.Minute)
	if s.Tick(); !c.desligada {
		t.Error("não tentou de novo")
	}
}

func TestContaQueNaoLiga(t *testing.T) {
	c := novaConta(t)
	s := c.agente()
	c.recusa = "é um controlador de domínio"
	if _, err := s.TurnOn(t.Context(), 1, cincoMinutos); !errors.Is(err, jobs.ErrRefused) || !c.desligada {
		t.Errorf("controlador: %v", err)
	}
	c.recusa, c.falha = "", errors.New("o Windows recusou")
	if _, err := s.TurnOn(t.Context(), 1, cincoMinutos); err == nil || errors.Is(err, jobs.ErrRefused) || s.st.On != nil {
		t.Errorf("recusa do Windows: %v %+v", err, s.st.On)
	}
	c.falha, c.teimosa = nil, true
	if _, err := s.TurnOn(t.Context(), 1, cincoMinutos); err == nil || !strings.Contains(err.Error(), "política") || s.st.On != nil {
		t.Errorf("política que desliga: %v %+v", err, s.st.On)
	}
	// Sem onde gravar o prazo, não liga.
	c.teimosa, s.dir = false, filepath.Join(c.dir, "nao-existe", "x")
	if _, err := s.TurnOn(t.Context(), 1, cincoMinutos); err == nil || !c.desligada {
		t.Errorf("sem gravar o prazo: %v, desligada %v", err, c.desligada)
	}
}

func TestRelogioQueVoltaNaoEsticaAContaLigada(t *testing.T) {
	c := novaConta(t)
	s := c.agente()
	_, _ = s.TurnOn(t.Context(), 1, cincoMinutos)
	c.agora = c.agora.Add(-time.Minute) // o acerto pequeno do relógio não conta
	if s.Tick(); c.desligada {
		t.Error("um acerto de relógio desligou a conta")
	}
	c.agora = c.agora.Add(-24 * time.Hour)
	if s.Tick(); !c.desligada {
		t.Error("voltar o relógio esticou o prazo")
	}
	// Desinstalar: desliga já.
	_, _ = s.TurnOn(t.Context(), 1, cincoMinutos)
	if err := c.agente().Off(); err != nil || !c.desligada {
		t.Errorf("desinstalação: %v, desligada %v", err, c.desligada)
	}
}
