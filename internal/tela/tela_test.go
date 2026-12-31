package tela

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type relogio struct {
	mu sync.Mutex
	t  time.Time
}

func (r *relogio) now() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *relogio) passa(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

func novo() (*Hub, *relogio, *[]Info) {
	r := &relogio{t: time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)}
	h := New()
	h.Now = r.now
	var fim []Info
	var mu sync.Mutex
	h.OnEnd = func(i Info) { mu.Lock(); fim = append(fim, i); mu.Unlock() }
	return h, r, &fim
}

func ativa(t *testing.T, h *Hub, id, maq string) {
	t.Helper()
	if _, err := h.Agent(context.Background(), id, maq, Update{State: protocol.ScreenStateActive, Frame: []byte("q1"), FrameW: 1280, FrameH: 720,
		ScreenW: 1920, ScreenH: 1080}, 0); err != nil {
		t.Fatal(err)
	}
}

func TestSessaoDaTela(t *testing.T) {
	h, r, fim := novo()
	ctx := context.Background()
	s, err := h.Create(Request{MachineID: "m1", Admin: "ana", Reason: "chamado 1", Control: true, Duration: 30 * time.Minute, Width: 1280})
	if err != nil || len(s.ID) != 32 || s.State != StateWaiting {
		t.Fatalf("%+v %v", s, err)
	}
	// Uma por máquina; três por admin.
	if _, err := h.Create(Request{MachineID: "m1", Admin: "bia", Duration: time.Minute}); !errors.Is(err, ErrMachineBusy) {
		t.Fatalf("segunda na máquina: %v", err)
	}
	for _, m := range []string{"m2", "m3"} {
		if _, err := h.Create(Request{MachineID: m, Admin: "ana", Duration: time.Minute}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Create(Request{MachineID: "m4", Admin: "ana", Duration: time.Minute}); !errors.Is(err, ErrAdminLimit) {
		t.Fatalf("quarta do admin: %v", err)
	}
	// Antes de ativa: nada de clique; outra máquina não fala pela sessão.
	if err := h.Click(s.ID, "ana", 10, 10, protocol.ScreenLeft); !errors.Is(err, ErrNotActive) {
		t.Fatalf("clique aguardando: %v", err)
	}
	if _, err := h.Agent(ctx, s.ID, "m2", Update{State: protocol.ScreenStateActive}, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outra máquina: %v", err)
	}
	ativa(t, h, s.ID, "m1")
	if i, _ := h.Get(s.ID); i.State != StateActive || i.Seq != 1 || i.Started.IsZero() {
		t.Fatalf("ativa: %+v", i)
	}
	// O clique vira coordenada da tela de verdade (1280x720 → 1920x1080); fora, fica na borda.
	if err := h.Click(s.ID, "ana", 640, 360, protocol.ScreenRight); err != nil {
		t.Fatal(err)
	}
	if err := h.Click(s.ID, "ana", 5000, -3, protocol.ScreenLeft); err != nil {
		t.Fatal(err)
	}
	if err := h.Click(s.ID, "bia", 1, 1, protocol.ScreenLeft); !errors.Is(err, ErrNotFound) {
		t.Fatalf("clique de outro admin: %v", err)
	}
	if err := h.Click(s.ID, "ana", 1, 1, "meio"); err == nil {
		t.Fatal("botão desconhecido")
	}
	if err := h.Key(s.ID, "ana", "ctrl+c"); err != nil {
		t.Fatal(err)
	}
	if err := h.Key(s.ID, "ana", "ctrl+alt+del"); err == nil {
		t.Fatal("tecla fora da lista")
	}
	if err := h.Text(s.ID, "ana", "olá"); err != nil {
		t.Fatal(err)
	}
	if err := h.Scroll(s.ID, "ana", -3); err != nil {
		t.Fatal(err)
	}
	rep, err := h.Agent(ctx, s.ID, "m1", Update{State: protocol.ScreenStateActive}, time.Second)
	if err != nil || rep.End || len(rep.Inputs) != 5 {
		t.Fatalf("entradas: %+v %v", rep, err)
	}
	if c := rep.Inputs[0]; c.X != 960 || c.Y != 540 || c.Button != protocol.ScreenRight {
		t.Fatalf("clique: %+v", c)
	}
	if c := rep.Inputs[1]; c.X != 1918 || c.Y != 0 {
		t.Fatalf("clique na borda: %+v", c)
	}
	if i, _ := h.Get(s.ID); i.Clicks != 2 || i.Keys != 1 || i.Chars != 3 || i.Scrolls != 1 {
		t.Fatalf("contagem: %+v", i)
	}

	// Sem entrada, o agente espera; o clique que chega no meio solta a espera na hora.
	feito := make(chan protocol.ScreenReply)
	go func() {
		rep, _ := h.Agent(ctx, s.ID, "m1", Update{State: protocol.ScreenStateActive}, 10*time.Second)
		feito <- rep
	}()
	time.Sleep(50 * time.Millisecond)
	if err := h.Key(s.ID, "ana", "enter"); err != nil {
		t.Fatal(err)
	}
	select {
	case rep := <-feito:
		if len(rep.Inputs) != 1 || rep.Inputs[0].Key != "enter" {
			t.Fatalf("depois da espera: %+v", rep)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a espera não soltou com o clique")
	}

	// O visualizador recebe o quadro novo.
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = h.Agent(ctx, s.ID, "m1", Update{State: protocol.ScreenStateActive, Frame: []byte("q2"), FrameW: 1280, FrameH: 720, ScreenW: 1920, ScreenH: 1080}, 0)
	}()
	f, seq, open, err := h.Frame(ctx, s.ID, "ana", 1)
	if err != nil || string(f) != "q2" || seq != 2 || !open {
		t.Fatalf("quadro: %q %d %v %v", f, seq, open, err)
	}
	if _, _, _, err := h.Frame(ctx, s.ID, "bia", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("quadro para outro admin: %v", err)
	}

	// O admin encerra: o agente recebe o fim; a auditoria recebe uma vez.
	if err := h.End(s.ID, "ana", "admin", "encerrada pelo admin"); err != nil {
		t.Fatal(err)
	}
	_ = h.End(s.ID, "ana", "admin", "de novo")
	rep, _ = h.Agent(ctx, s.ID, "m1", Update{State: protocol.ScreenStateActive}, time.Second)
	if !rep.End {
		t.Fatalf("o agente não soube do fim: %+v", rep)
	}
	n := 0
	for _, i := range *fim {
		if i.ID == s.ID {
			n++
			if i.EndedBy != "admin" || i.Clicks != 2 {
				t.Fatalf("fim: %+v", i)
			}
		}
	}
	if n != 1 {
		t.Fatalf("OnEnd %d vezes", n)
	}
	// Agora a máquina pode ter outra.
	if _, err := h.Create(Request{MachineID: "m1", Admin: "bia", Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	r.passa(keepEnded + time.Minute)
	h.Sweep()
	if _, ok := h.Get(s.ID); ok {
		t.Fatal("a encerrada ficou para sempre")
	}
}

func TestSessaoDaTelaSoVer(t *testing.T) {
	h, _, _ := novo()
	s, _ := h.Create(Request{MachineID: "m1", Admin: "ana", Duration: time.Minute})
	ativa(t, h, s.ID, "m1")
	if err := h.Click(s.ID, "ana", 1, 1, protocol.ScreenLeft); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("clique no modo ver: %v", err)
	}
}

func TestFilaDaTelaTemLimite(t *testing.T) {
	h, _, _ := novo()
	s, _ := h.Create(Request{MachineID: "m1", Admin: "ana", Control: true, Duration: time.Minute})
	ativa(t, h, s.ID, "m1")
	for range maxInputs {
		if err := h.Key(s.ID, "ana", "tab"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Key(s.ID, "ana", "tab"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("fila cheia: %v", err)
	}
	if i, _ := h.Get(s.ID); i.Keys != maxInputs {
		t.Fatalf("contou o que não entrou: %d", i.Keys)
	}
}

func TestFimDaSessaoDaTela(t *testing.T) {
	ctx := context.Background()
	for nome, c := range map[string]struct {
		passo func(t *testing.T, h *Hub, r *relogio, id string)
		state string
		by    string
	}{
		"recusada": {func(t *testing.T, h *Hub, r *relogio, id string) {
			_, _ = h.Agent(ctx, id, "m1", Update{State: protocol.ScreenStateRefused}, 0)
		}, StateRefused, "pessoa"},
		"a pessoa encerrou": {func(t *testing.T, h *Hub, r *relogio, id string) {
			ativa(t, h, id, "m1")
			_, _ = h.Agent(ctx, id, "m1", Update{State: protocol.ScreenStateEnded}, 0)
		}, StateEnded, "pessoa"},
		"erro no agente": {func(t *testing.T, h *Hub, r *relogio, id string) {
			_, _ = h.Agent(ctx, id, "m1", Update{State: protocol.ScreenStateError, Detail: "ninguém logado"}, 0)
		}, StateError, "maquina"},
		"máquina não respondeu": {func(t *testing.T, h *Hub, r *relogio, id string) {
			r.passa(WaitFor + time.Second)
			h.Touch(id, "ana")
			h.Sweep()
		}, StateError, "maquina"},
		"agente sumiu": {func(t *testing.T, h *Hub, r *relogio, id string) {
			ativa(t, h, id, "m1")
			r.passa(AgentSilence + time.Second)
			h.Sweep()
		}, StateError, "agente"},
		"ninguém olhando": {func(t *testing.T, h *Hub, r *relogio, id string) {
			ativa(t, h, id, "m1")
			for range 5 {
				r.passa(25 * time.Second)
				_, _ = h.Agent(ctx, id, "m1", Update{State: protocol.ScreenStateActive}, 0)
			}
			h.Sweep()
		}, StateEnded, "visualizador"},
		"prazo": {func(t *testing.T, h *Hub, r *relogio, id string) {
			ativa(t, h, id, "m1")
			for range 3 {
				r.passa(25 * time.Second)
				h.Touch(id, "ana")
				_, _ = h.Agent(ctx, id, "m1", Update{State: protocol.ScreenStateActive}, 0)
			}
			h.Sweep()
		}, StateEnded, "prazo"},
	} {
		h, r, fim := novo()
		dur := 30 * time.Minute
		if c.by == "prazo" {
			dur = time.Minute
		}
		s, _ := h.Create(Request{MachineID: "m1", Admin: "ana", Duration: dur})
		c.passo(t, h, r, s.ID)
		i, _ := h.Get(s.ID)
		if i.State != c.state || i.EndedBy != c.by || len(*fim) != 1 || i.Detail == "" {
			t.Errorf("%s: %+v (%d fins)", nome, i, len(*fim))
		}
		// O visualizador que espera um quadro recebe o fim.
		if _, _, open, err := h.Frame(ctx, s.ID, "ana", 99); open || err != nil {
			t.Errorf("%s: vídeo não acabou: %v %v", nome, open, err)
		}
	}
}

func TestServidorParandoEncerraAsSessoes(t *testing.T) {
	h, _, fim := novo()
	_, _ = h.Create(Request{MachineID: "m1", Admin: "ana", Duration: time.Minute})
	ctx, cancel := context.WithCancel(context.Background())
	feito := make(chan struct{})
	go func() { h.Run(ctx); close(feito) }()
	cancel()
	<-feito
	if len(*fim) != 1 || (*fim)[0].EndedBy != "servidor" {
		t.Fatalf("%+v", *fim)
	}
}

// A sessão pedida com exceção: abriu sem a pergunta só quando o agente diz com que conta. Sem exceção no pedido, o que o agente disser não vale.
func TestSessaoSemPergunta(t *testing.T) {
	for nome, c := range map[string]struct {
		excecao int64
		detalhe string
		quer    string
	}{
		"abriu sem perguntar":    {7, protocol.ScreenUnasked + `EXEMPLO\painel`, `EXEMPLO\painel`},
		"a pessoa aceitou":       {7, "", ""},
		"o pedido não autorizou": {0, protocol.ScreenUnasked + `EXEMPLO\painel`, ""},
	} {
		h, _, _ := novo()
		s, err := h.Create(Request{MachineID: "m1", Admin: "ana", Duration: time.Minute, Exception: c.excecao})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Agent(context.Background(), s.ID, "m1", Update{State: protocol.ScreenStateActive, Detail: c.detalhe}, 0); err != nil {
			t.Fatal(err)
		}
		if i, ok := h.Get(s.ID); !ok || i.Unasked != c.quer || i.Exception != c.excecao {
			t.Errorf("%s: %+v", nome, i)
		}
	}
}
