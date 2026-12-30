package localadmin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// guardado: um Linux com a conta de suporte já posta pelo patchd, e quem a confere.
func guardado(t *testing.T, conta string) (*linuxDeMentira, *Watch, string) {
	t.Helper()
	l, s := novoLinux(t, "sudo")
	dir := t.TempDir()
	w := newWatch(dir, s, func(m string, a ...any) { t.Logf("%s %v", m, a) })
	if w.Report(t.Context()) != nil {
		t.Fatal("sem nenhuma troca, não há com que comparar")
	}
	if _, err := w.Set(t.Context(), conta, adminpw.Generate(), nil); err != nil {
		t.Fatal(err)
	}
	return l, w, dir
}

func problemas(t *testing.T, w *Watch) []string {
	t.Helper()
	r := w.Report(t.Context())
	if r == nil {
		t.Fatal("não conferiu")
	}
	return r.Problems
}

// Cada jeito de tirar o acesso da TI é percebido, e a troca de senha seguinte devolve tudo.
func TestMexeramNaContaDeSuporte(t *testing.T) {
	semSudo := func(l *linuxDeMentira) { l.grava("group", strings.ReplaceAll(l.le("group"), ",suporte", "")) }
	for _, c := range []struct {
		nome    string
		muda    func(*linuxDeMentira)
		quer    []string
		detalhe string
	}{
		{"a senha", func(l *linuxDeMentira) { l.campo("shadow", "suporte", 1, "$y$outra") }, []string{protocol.SupportPassword}, "senha de suporte trocada"},
		{"sem senha", func(l *linuxDeMentira) { l.campo("shadow", "suporte", 1, "") }, []string{protocol.SupportPassword}, "senha de suporte trocada"},
		{"passwd -l", func(l *linuxDeMentira) {
			for linha := range strings.Lines(l.le("shadow")) {
				if f := strings.Split(linha, ":"); f[0] == "suporte" {
					l.campo("shadow", "suporte", 1, "!!"+f[1])
				}
			}
		}, []string{protocol.SupportLocked}, "senha de suporte trocada"},
		{"vencida", func(l *linuxDeMentira) { l.campo("shadow", "suporte", 7, "1") }, []string{protocol.SupportLocked}, "senha de suporte trocada, e a validade tirada"},
		{"sem terminal", func(l *linuxDeMentira) { l.campo("passwd", "suporte", 6, "/usr/sbin/nologin") }, []string{protocol.SupportLocked}, "senha de suporte trocada, e o terminal devolvido"},
		{"sem o sudo", semSudo, []string{protocol.SupportNoSudo}, "senha de suporte trocada, e o sudo devolvido"},
		{"tudo junto", func(l *linuxDeMentira) {
			semSudo(l)
			l.campo("shadow", "suporte", 1, "$y$outra")
			l.campo("passwd", "suporte", 6, "/bin/false")
		}, []string{protocol.SupportPassword, protocol.SupportLocked, protocol.SupportNoSudo}, "senha de suporte trocada, e o sudo devolvido, e o terminal devolvido"},
		{"apagada", func(l *linuxDeMentira) {
			_, _ = l.Run(context.Background(), userdelPath, "-r", "suporte")
			semSudo(l)
		}, []string{protocol.SupportGone}, "conta suporte criada, administradora"},
	} {
		t.Run(c.nome, func(t *testing.T) {
			l, w, dir := guardado(t, "suporte")
			if p := problemas(t, w); len(p) != 0 {
				t.Fatalf("logo depois da troca: %q", p)
			}
			c.muda(l)
			if p := problemas(t, w); !slices.Equal(p, c.quer) {
				t.Fatalf("achou %q, e era %q", p, c.quer)
			}
			// Vale também depois de o agente reiniciar: a comparação está em disco.
			de := newWatch(dir, w.sys, w.warn)
			if p := problemas(t, de); !slices.Equal(p, c.quer) {
				t.Errorf("depois de reiniciar: %q", p)
			}
			pw := adminpw.Generate()
			d, err := de.Set(t.Context(), "suporte", pw, nil)
			if err != nil || d != c.detalhe || l.senhas["suporte"] != pw || !l.manda("suporte") {
				t.Fatalf("consertar: %q %v", d, err)
			}
			if p := problemas(t, de); len(p) != 0 {
				t.Errorf("depois do conserto: %q", p)
			}
			if raw, _ := os.ReadFile(filepath.Join(dir, watchFile)); strings.Contains(string(raw), pw) || strings.Contains(string(raw), "$y$") {
				t.Errorf("a senha, ou o resumo do sistema, está no arquivo: %s", raw)
			}
		})
	}
}

// O root não depende do sudo; e o que as pessoas fazem com as contas delas não é assunto do patchd.
func TestConferirSoAContaDeSuporte(t *testing.T) {
	l, w, _ := guardado(t, "root")
	l.pediu = nil
	l.campo("shadow", "ana", 1, "$y$nova")
	l.grava("group", l.le("group")+"dev:x:2000:ana\n")
	if p := problemas(t, w); len(p) != 0 || len(l.pediu) != 0 {
		t.Errorf("%q %q", p, l.pediu)
	}
	l.campo("shadow", "root", 1, "$y$outra")
	if p := problemas(t, w); !slices.Equal(p, []string{protocol.SupportPassword}) {
		t.Errorf("a do root mudou: %q", p)
	}
}

// Refeita com outro número, a conta pode ser de uma pessoa: o patchd diz, e não a transforma em administradora.
func TestContaDeSuporteRefeitaPorOutro(t *testing.T) {
	l, w, _ := guardado(t, "suporte")
	l.campo("passwd", "suporte", 2, "1500")
	l.grava("group", strings.ReplaceAll(l.le("group"), ",suporte", ""))
	if p := problemas(t, w); !slices.Equal(p, []string{protocol.SupportGone}) {
		t.Errorf("%q", p)
	}
	antes := l.senhas["suporte"]
	if _, err := w.Set(t.Context(), "suporte", adminpw.Generate(), nil); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "pode ser de uma pessoa") || l.senhas["suporte"] != antes {
		t.Errorf("mexeu na conta de outro: %v", err)
	}
	// Apagada, e com o número já de outra conta: a nova ganha outro.
	l, w, _ = guardado(t, "suporte")
	_, _ = l.Run(t.Context(), userdelPath, "-r", "suporte")
	l.grava("passwd", l.le("passwd")+"bia:x:1002:1002:Bia:/home/bia:/bin/bash\n")
	l.pediu = nil
	_, _ = w.Set(t.Context(), "suporte", adminpw.Generate(), nil)
	if slices.ContainsFunc(l.pediu, func(p string) bool { return strings.HasPrefix(p, "useradd") && strings.Contains(p, "-u 1002") }) {
		t.Errorf("pediu o número de outra conta: %q", l.pediu)
	}
}

// O sudo só é perguntado quando algo de que ele depende muda, ou de tempos em tempos; sem resposta, ninguém é acusado.
func TestPerguntaAoSudoComParcimonia(t *testing.T) {
	l, w, _ := guardado(t, "suporte")
	agora := w.sys.now()
	w.sys.now = func() time.Time { return agora }
	l.pediu = nil
	for range 5 {
		problemas(t, w)
	}
	if len(l.pediu) != 1 {
		t.Errorf("perguntou %d vezes: %q", len(l.pediu), l.pediu)
	}
	agora = agora.Add(sudoEvery)
	problemas(t, w)
	if len(l.pediu) != 2 {
		t.Errorf("não voltou a perguntar: %q", l.pediu)
	}
	l.quebrado = "sudo"
	l.grava("sudoers", "# mudou\n")
	if p := problemas(t, w); len(p) != 0 {
		t.Errorf("sem resposta, acusou: %q", p)
	}
	_ = os.Remove(l.arquivo("shadow"))
	if r := w.Report(t.Context()); r != nil {
		t.Errorf("sem ler o shadow, não há o que dizer: %+v", r)
	}
}

// O servidor é chamado quando muda, e não a cada conferência.
func TestChamaOServidorQuandoMuda(t *testing.T) {
	l, w, _ := guardado(t, "suporte")
	n := 0
	w.Changed = func() { n++ }
	w.tick(t.Context())
	if n != 0 {
		t.Fatal("chamou sem nada ter mudado")
	}
	l.campo("shadow", "suporte", 1, "$y$outra")
	w.tick(t.Context())
	w.tick(t.Context())
	if n != 1 {
		t.Errorf("chamou %d vezes", n)
	}
	if _, err := w.Set(t.Context(), "suporte", adminpw.Generate(), nil); err != nil {
		t.Fatal(err)
	}
	w.tick(t.Context())
	if n != 1 {
		t.Errorf("depois do conserto, chamou de novo: %d", n)
	}
	var nada *Watch
	if nada.Report(t.Context()) != nil {
		t.Error("fora do Linux não há o que conferir")
	}
}
