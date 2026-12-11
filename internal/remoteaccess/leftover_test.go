package remoteaccess

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Um RustDesk falso: guarda as opções e a senha, como a linha de comando do de verdade.
type rustDeskFalso struct {
	opts    map[string]string
	senha   string
	chamado []string
	recusa  string
}

func (f *rustDeskFalso) run(_ context.Context, _ string, args ...string) (string, error) {
	f.chamado = append(f.chamado, strings.Join(args, " "))
	if f.recusa != "" {
		return f.recusa + "\n", nil
	}
	switch {
	case len(args) == 2 && args[0] == "--password":
		f.senha = args[1]
		return "Done!\n", nil
	case len(args) == 2 && args[0] == "--option":
		return f.opts[args[1]] + "\n", nil
	case len(args) == 3 && args[0] == "--option":
		f.opts[args[1]] = args[2]
		return "", nil
	}
	return "", errors.New("argumentos inesperados")
}

func janela(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, windowFile), []byte(`{"until":"2026-12-11T20:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A janela deixada aberta pelo agente anterior: a senha é trocada por uma aleatória, o aceite
// na tela volta e o registro sai. Sem registro, o RustDesk nem é chamado.
func TestJanelaDeixadaPeloAgenteAnteriorFecha(t *testing.T) {
	dir := t.TempDir()
	f := &rustDeskFalso{opts: map[string]string{optApprove: "", "custom-rendezvous-server": "rd.exemplo.local"}, senha: "senha-do-admin"}
	l := &Leftover{Dir: dir, Find: func() (string, error) { return `C:\Program Files\RustDesk\rustdesk.exe`, nil }, Run: f.run,
		NewSecret: func() (string, error) { return "aleatoria-que-ninguem-sabe", nil }}

	if closed, err := l.Close(context.Background()); closed || err != nil || len(f.chamado) != 0 {
		t.Fatalf("sem registro: %v %v, chamadas %v", closed, err, f.chamado)
	}
	janela(t, dir)
	if !l.Pending() {
		t.Fatal("registro não visto")
	}
	closed, err := l.Close(context.Background())
	if !closed || err != nil {
		t.Fatalf("fechar: %v %v", closed, err)
	}
	if f.senha != "aleatoria-que-ninguem-sabe" || f.opts[optApprove] != approveClick || l.Pending() {
		t.Errorf("depois de fechar: senha %q, aceite %q, registro %v", f.senha, f.opts[optApprove], l.Pending())
	}
	if f.opts["custom-rendezvous-server"] != "rd.exemplo.local" {
		t.Error("mexeu em outra opção do RustDesk")
	}
}

// RustDesk desinstalado: só o registro sai. Recusado pelo RustDesk: o registro fica, para
// tentar de novo, e a senha nova não aparece no erro.
func TestJanelaSemRustDeskOuRecusada(t *testing.T) {
	dir := t.TempDir()
	janela(t, dir)
	l := &Leftover{Dir: dir, Find: func() (string, error) { return "", nil }}
	if closed, err := l.Close(context.Background()); closed || err != nil || l.Pending() {
		t.Fatalf("desinstalado: %v %v, registro %v", closed, err, l.Pending())
	}

	janela(t, dir)
	f := &rustDeskFalso{opts: map[string]string{}, recusa: "Installation and administrative privileges required!"}
	l = &Leftover{Dir: dir, Find: func() (string, error) { return `C:\Program Files\RustDesk\rustdesk.exe`, nil }, Run: f.run,
		NewSecret: func() (string, error) { return "segredo-novo-123", nil }}
	closed, err := l.Close(context.Background())
	if closed || err == nil || !l.Pending() || strings.Contains(err.Error(), "segredo-novo-123") {
		t.Fatalf("recusado: %v %v, registro %v", closed, err, l.Pending())
	}
	var nada *Leftover
	if nada.Pending() {
		t.Error("nil com registro")
	}
}

// Fora do Windows, New devolve nil: o agente chama Pending e Close nele ao subir, e nada pode
// quebrar (nem tocar em disco).
func TestRestoNuloNaoQuebra(t *testing.T) {
	var l *Leftover
	if l.Pending() {
		t.Error("nil pendente")
	}
	if closed, err := l.Close(context.Background()); closed || err != nil {
		t.Errorf("Close no nil: %v %v", closed, err)
	}
	if (&Leftover{}).Pending() {
		t.Error("sem pasta, pendente")
	}
}
