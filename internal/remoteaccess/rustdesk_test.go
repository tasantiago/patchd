package remoteaccess

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

const exe = `C:\Program Files\RustDesk\rustdesk.exe`

// falso: um RustDesk com as opções em memória.
type falso struct {
	opts    map[string]string
	id      string
	parado  bool   // o serviço não aplica o que se pede
	recusa  string // a resposta a todo comando
	chamado []string
}

func (f *falso) run(_ context.Context, e string, args ...string) (string, error) {
	if e != exe {
		return "", errors.New("exe errado")
	}
	f.chamado = append(f.chamado, strings.Join(args, " "))
	if f.recusa != "" {
		return f.recusa + "\n", nil
	}
	switch {
	case len(args) == 1 && args[0] == "--get-id":
		return f.id + "\r\n", nil
	case len(args) == 2 && args[0] == "--option":
		return f.opts[args[1]] + "\n", nil
	case len(args) == 3 && args[0] == "--option":
		if !f.parado {
			f.opts[args[1]] = args[2]
		}
		return "", nil
	}
	return "", errors.New("argumentos inesperados: " + strings.Join(args, " "))
}

func TestRustDeskConfiguradoPeloAgente(t *testing.T) {
	cfg := &protocol.RemoteAccess{Server: "rd.exemplo.local", Key: "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA="}
	agora := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	f := &falso{opts: map[string]string{optServer: "rs-antigo", optApprove: ""}, id: "123456789"}
	r := &RustDesk{Find: func() (string, error) { return exe, nil }, Run: f.run, Now: func() time.Time { return agora }}
	ctx := context.Background()

	if r.State() != nil {
		t.Fatal("estado antes da primeira conferência")
	}
	r.Apply(ctx, cfg)
	st := r.State()
	if st == nil || !st.Installed || !st.Configured || st.ID != "123456789" || st.Server != cfg.Server || st.Error != "" || st.Check() != nil {
		t.Fatalf("configurado: %+v", st)
	}
	if f.opts[optServer] != cfg.Server || f.opts[optKey] != cfg.Key || f.opts[optApprove] != "click" {
		t.Fatalf("opções: %+v", f.opts)
	}
	// Nenhuma senha, nunca.
	for _, c := range f.chamado {
		if strings.Contains(c, "--password") || strings.Contains(c, "verification") {
			t.Fatalf("o agente mexeu na senha: %v", f.chamado)
		}
	}

	// Mesma configuração antes das 6 h: nada roda.
	n := len(f.chamado)
	agora = agora.Add(time.Hour)
	r.Apply(ctx, cfg)
	if len(f.chamado) != n {
		t.Fatalf("reconferiu antes da hora: %v", f.chamado[n:])
	}
	// Depois das 6 h: confere (só leituras, nada mudou).
	agora = agora.Add(6 * time.Hour)
	r.Apply(ctx, cfg)
	for _, c := range f.chamado[n:] {
		if strings.Count(c, " ") == 2 {
			t.Fatalf("gravou sem precisar: %v", f.chamado[n:])
		}
	}
	// Alguém trocou a aprovação para senha: volta para a tela na próxima conferência.
	f.opts[optApprove] = "password"
	agora = agora.Add(7 * time.Hour)
	r.Apply(ctx, cfg)
	if f.opts[optApprove] != "click" || !r.State().Configured {
		t.Fatalf("aprovação: %+v %+v", f.opts, r.State())
	}
	// Configuração nova (outro servidor): confere na hora.
	novo := &protocol.RemoteAccess{Server: "rd2.exemplo.local:21116", Key: cfg.Key}
	r.Apply(ctx, novo)
	if f.opts[optServer] != novo.Server || r.State().Server != novo.Server {
		t.Fatalf("servidor novo: %+v", r.State())
	}

	// Serviço parado: a opção não pega; o estado diz, e o ID ainda vem.
	f.parado = true
	r.Apply(ctx, cfg)
	if st := r.State(); st.Configured || !strings.Contains(st.Error, "não aplicou a opção custom-rendezvous-server") || st.ID != "123456789" ||
		st.Server != novo.Server {
		t.Fatalf("serviço parado: %+v", st)
	}
	f.parado = false

	// Recusa (sem privilégio, ou configurações bloqueadas).
	f.recusa = "Settings are disabled!"
	agora = agora.Add(7 * time.Hour)
	r.Apply(ctx, cfg)
	if st := r.State(); st.Configured || !strings.Contains(st.Error, "Settings are disabled!") || st.ID != "" {
		t.Fatalf("recusa: %+v", st)
	}
	f.recusa = ""

	// ID estranho não passa.
	f.id = "12 34"
	agora = agora.Add(7 * time.Hour)
	r.Apply(ctx, cfg)
	if st := r.State(); st.ID != "" || !strings.Contains(st.Error, "ainda não tem ID") || st.Check() != nil {
		t.Fatalf("ID inválido: %+v", st)
	}

	// Não instalado; e fora de Program Files (o Find recusa).
	r.Find = func() (string, error) { return "", nil }
	agora = agora.Add(7 * time.Hour)
	r.Apply(ctx, cfg)
	if st := r.State(); st.Installed || st.Configured || st.Error != "" {
		t.Fatalf("não instalado: %+v", st)
	}
	r.Find = func() (string, error) { return "", errors.New("o RustDesk está fora de Program Files") }
	r.Apply(ctx, cfg)
	if st := r.State(); st.Installed || !strings.Contains(st.Error, "Program Files") {
		t.Fatalf("fora de Program Files: %+v", st)
	}

	// Configuração inválida (servidor com espaço): nada roda.
	n = len(f.chamado)
	r.Apply(ctx, &protocol.RemoteAccess{Server: "rd x", Key: cfg.Key})
	if st := r.State(); !strings.Contains(st.Error, "configuração recusada") || len(f.chamado) != n {
		t.Fatalf("configuração inválida: %+v", st)
	}

	// Desligado no servidor: o estado some.
	r.Apply(ctx, nil)
	if r.State() != nil {
		t.Fatal("estado depois de desligado")
	}
	// Sem RustDesk nesta plataforma (New devolve nil): nada quebra.
	var nada *RustDesk
	nada.Apply(ctx, cfg)
	if nada.State() != nil {
		t.Fatal("nil")
	}
}
