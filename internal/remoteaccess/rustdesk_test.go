package remoteaccess

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/protocol"
)

const exe = `C:\Program Files\RustDesk\rustdesk.exe`

// falso: um RustDesk com as opções em memória.
type falso struct {
	opts       map[string]string
	id         string
	parado     bool   // o serviço não aplica o que se pede
	recusa     string // a resposta a todo comando
	chamado    []string
	senha      string
	falhaSenha bool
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
	case len(args) == 2 && args[0] == "--password":
		if f.falhaSenha {
			return "", errors.New("falhou ao gravar " + args[1])
		}
		f.senha = args[1]
		return "Done!\n", nil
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

// Fora da rede (o agente fala pelo relé), o RustDesk usa o servidor pelo relé, o hbbr pelo relé
// e só TCP; de volta à rede, o servidor de dentro.
func TestRustDeskPeloRele(t *testing.T) {
	cfg := &protocol.RemoteAccess{Server: "rd.exemplo.local", Key: "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA=", Relay: "203.0.113.10"}
	f := &falso{opts: map[string]string{}, id: "123456789"}
	fora := false
	r := &RustDesk{Find: func() (string, error) { return exe, nil }, Run: f.run, ViaRelay: func() bool { return fora }}
	ctx := context.Background()
	r.Apply(ctx, cfg)
	if st := r.State(); f.opts[optServer] != "rd.exemplo.local" || f.opts[optRelay] != "" || f.opts[optNoUDP] != "" || st.ViaRelay {
		t.Fatalf("dentro: %+v %+v", f.opts, st)
	}
	fora = true
	r.Apply(ctx, cfg) // o caminho mudou: confere na hora
	st := r.State()
	if f.opts[optServer] != "203.0.113.10" || f.opts[optRelay] != "203.0.113.10:21117" || f.opts[optNoUDP] != "Y" || !st.ViaRelay ||
		!st.Configured || st.Server != "203.0.113.10" || st.Check() != nil {
		t.Fatalf("fora: %+v %+v", f.opts, st)
	}
	// Porta própria no relé: o hbbr é a seguinte.
	cfg2 := *cfg
	cfg2.Relay = "rele.exemplo.org:31116"
	r.Apply(ctx, &cfg2)
	if f.opts[optRelay] != "rele.exemplo.org:31117" {
		t.Fatalf("porta do relé: %+v", f.opts)
	}
	fora = false
	r.Apply(ctx, cfg)
	if f.opts[optServer] != "rd.exemplo.local" || f.opts[optRelay] != "" || f.opts[optNoUDP] != "" || r.State().ViaRelay {
		t.Fatalf("de volta: %+v", f.opts)
	}
	// Fora da rede sem relé configurado: fica o servidor de dentro (não alcança, mas não inventa).
	fora = true
	semRele := &protocol.RemoteAccess{Server: cfg.Server, Key: cfg.Key}
	r.Apply(ctx, semRele)
	if f.opts[optServer] != "rd.exemplo.local" || r.State().ViaRelay {
		t.Fatalf("sem relé: %+v", f.opts)
	}
}

// A senha temporária (job acesso_remoto): abre a janela, a conferência não a desfaz, ela
// sobrevive ao reinício do agente e fecha no fim (ou antes, pelo encerrar), com uma senha que
// ninguém conhece e a aprovação na tela de volta. A senha nunca aparece em erro.
func TestSenhaTemporariaDoRustDesk(t *testing.T) {
	cfg := &protocol.RemoteAccess{Server: "rd.exemplo.local", Key: "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA="}
	agora := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	f := &falso{opts: map[string]string{}, id: "123456789"}
	n := 0
	novo := func() *RustDesk {
		return &RustDesk{Find: func() (string, error) { return exe, nil }, Run: f.run, Now: func() time.Time { return agora }, Dir: dir,
			NewSecret: func() (string, error) { n++; return "segredo-aleatorio-" + string(rune('0'+n)), nil }}
	}
	r := novo()
	ctx := context.Background()
	r.Apply(ctx, cfg)

	// Fora do prazo ou fora do formato: nada roda.
	antes := len(f.chamado)
	for _, c := range []struct {
		pw    string
		until time.Time
	}{{"Abc12345xyz", agora.Add(-time.Minute)}, {"Abc12345xyz", agora.Add(5 * time.Hour)}, {"curta", agora.Add(time.Hour)}, {"com espaco 123", agora.Add(time.Hour)}} {
		if _, err := r.Unattended(ctx, c.pw, c.until); err == nil {
			t.Errorf("aceitou %q até %s", c.pw, c.until)
		}
	}
	if len(f.chamado) != antes {
		t.Fatalf("rodou com pedido inválido: %v", f.chamado[antes:])
	}

	fim := agora.Add(30 * time.Minute)
	det, err := r.Unattended(ctx, "Abc12345xyz", fim)
	if err != nil || f.senha != "Abc12345xyz" || f.opts[optApprove] != "" || f.opts[optVerify] != verifyPermanent || !strings.Contains(det, "14:30 UTC") ||
		strings.Contains(det, "Abc12345xyz") {
		t.Fatalf("liberar: %q %v %+v", det, err, f.opts)
	}
	// A conferência (mesmo com a configuração igual) mostra a janela e não volta ao aceite na tela.
	r.Apply(ctx, cfg)
	st := r.State()
	if st.UnattendedUntil == nil || !st.UnattendedUntil.Equal(fim) || f.opts[optApprove] != "" || !st.Configured {
		t.Fatalf("janela no estado: %+v %+v", st, f.opts)
	}
	// O agente reiniciou: a janela vem do disco.
	r = novo()
	r.Apply(ctx, cfg)
	if st := r.State(); st.UnattendedUntil == nil || f.opts[optApprove] != "" {
		t.Fatalf("depois de reiniciar: %+v", st)
	}
	// Antes do fim, o Tick não mexe; no fim, fecha: senha nova, aceite na tela, arquivo apagado.
	if r.Tick(ctx) || f.senha != "Abc12345xyz" {
		t.Fatal("o Tick fechou antes da hora")
	}
	agora = fim
	if !r.Tick(ctx) || f.senha == "Abc12345xyz" || !strings.HasPrefix(f.senha, "segredo-aleatorio-") || f.opts[optApprove] != approveClick {
		t.Fatalf("fim: %q %+v", f.senha, f.opts)
	}
	if _, err := os.Stat(filepath.Join(dir, windowFile)); !os.IsNotExist(err) {
		t.Fatalf("a janela ficou no disco: %v", err)
	}
	r.Apply(ctx, cfg)
	if st := r.State(); st.UnattendedUntil != nil {
		t.Fatalf("janela depois do fim: %+v", st)
	}

	// Encerrar antes do fim.
	if _, err := r.Unattended(ctx, "Outra12345", agora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if det, err := r.End(ctx); err != nil || !strings.Contains(det, "encerrado") || f.opts[optApprove] != approveClick || f.senha == "Outra12345" {
		t.Fatalf("encerrar: %q %v %+v", det, err, f.opts)
	}
	// O servidor desligou o acesso remoto com a janela aberta: fecha.
	if _, err := r.Unattended(ctx, "Mais12345x", agora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.Apply(ctx, nil)
	if f.senha == "Mais12345x" || f.opts[optApprove] != approveClick || r.State() != nil {
		t.Fatalf("desligado com a janela aberta: %q %+v", f.senha, f.opts)
	}

	// A falha ao gravar a senha não leva a senha para o erro.
	f.falhaSenha = true
	if _, err := r.Unattended(ctx, "Segredo987", agora.Add(time.Hour)); err == nil || strings.Contains(err.Error(), "Segredo987") {
		t.Fatalf("erro com a senha: %v", err)
	}
	// ...e deixa a janela vencida: assim que o RustDesk voltar, o Tick troca a senha.
	if _, err := os.Stat(filepath.Join(dir, windowFile)); err != nil {
		t.Fatalf("sem janela vencida no disco: %v", err)
	}
	f.falhaSenha = false
	agora = agora.Add(time.Minute)
	if !r.Tick(ctx) || !strings.HasPrefix(f.senha, "segredo-aleatorio-") || f.opts[optApprove] != approveClick {
		t.Fatalf("depois da falha: %q %+v", f.senha, f.opts)
	}
}

func TestRustDeskSemConfirmarASenha(t *testing.T) {
	agora := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	f := &falso{opts: map[string]string{optApprove: approveClick}, id: "123456789"}
	confirma := false
	run := func(ctx context.Context, e string, args ...string) (string, error) {
		if len(args) == 2 && args[0] == "--password" && !confirma {
			f.senha = args[1] // gravou, mas respondeu outra coisa
			confirma = true
			return "algo deu errado\n", nil
		}
		return f.run(ctx, e, args...)
	}
	r := &RustDesk{Find: func() (string, error) { return exe, nil }, Run: run, Now: func() time.Time { return agora },
		NewSecret: func() (string, error) { return "segredo-aleatorio-x", nil }}
	if _, err := r.Unattended(context.Background(), "Abc12345xyz", agora.Add(time.Hour)); err == nil {
		t.Fatal("aceitou sem o Done!")
	}
	if f.senha != "segredo-aleatorio-x" || f.opts[optApprove] != approveClick || !r.until.IsZero() {
		t.Fatalf("a senha sem confirmação ficou valendo: %q %+v %v", f.senha, f.opts, r.until)
	}
}

// O erro cortado cabe no limite do servidor em bytes (256), mesmo com acentos, e não parte
// um caractere.
func TestErroCortadoCabeNoServidor(t *testing.T) {
	longo := strings.Repeat("çã", 300) // só letras de 2 bytes: 200 letras seriam 400 bytes
	c := clip(longo)
	if len(c) > 200 || !utf8.ValidString(c) || !strings.HasSuffix(c, "…") {
		t.Fatalf("%d bytes, válido %v: %q", len(c), utf8.ValidString(c), c)
	}
	st := protocol.RemoteAccessState{Error: c, CheckedAt: time.Now()}
	if err := st.Check(); err != nil {
		t.Fatalf("o servidor recusaria: %v", err)
	}
	if clip("curto") != "curto" {
		t.Error("o curto mudou")
	}
}
