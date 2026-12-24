package patch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/linuxapps/lojasfalsas"
	"github.com/tasantiago/patchd/internal/protocol"
)

// loja: o runner que muda a loja quando o comando dela roda.
type loja struct {
	resp map[string]string
	erro map[string]error
	faz  map[string]func()
	fez  []string
}

func (l *loja) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	linha := strings.Join(append([]string{name}, args...), " ")
	if _, dentro, ok := strings.Cut(linha, " --setenv=DEBIAN_FRONTEND=noninteractive -- "); ok && name == systemdRunPath {
		linha = dentro
	}
	l.fez = append(l.fez, linha)
	out, err := l.resp[linha], l.erro[linha]
	if f := l.faz[linha]; f != nil {
		f()
	}
	return []byte(out), err
}

func daLoja(nome, chave, metodo string) jobs.UninstallParams {
	return jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: nome, Version: "1.0", Key: chave, Method: metodo}}
}

func TestRemoverDoSnap(t *testing.T) {
	s := lojasfalsas.Novo(t, lojasfalsas.Programa("firefox", "Firefox", "147.0-1"), lojasfalsas.Peca("core24"))
	l := &loja{resp: map[string]string{"/usr/bin/snap remove firefox": "firefox removed (snap data snapshot saved)\n"},
		faz: map[string]func(){"/usr/bin/snap remove firefox": func() { s.Tira("firefox", "") }}}
	// Sem os-release: numa distribuição que o patchd não conhece, a loja é a mesma.
	r := &PackageRemover{Run: l, ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }, Stores: linuxapps.Stores{Run: l, Snapd: linuxapps.Snapd{Socket: s.Socket}}}
	p := daLoja("firefox", "snap:firefox", protocol.UninstallSnap)
	d, err := r.Remove(t.Context(), 9, p)
	if err != nil || d != "Snap: Firefox 147.0-1 removido; o Snap guardou os dados dele por 31 dias (snap saved mostra)" {
		t.Errorf("%q %v", d, err)
	}
	// Já saiu: o snap remove terminaria bem, e o patchd diz a verdade.
	if _, err := r.Remove(t.Context(), 9, p); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "não está instalado pelo Snap") || len(l.fez) != 1 {
		t.Errorf("segunda vez: %v %q", err, l.fez)
	}
	// As peças dos outros programas não saem.
	for _, chave := range []string{"snap:core24", "snap:snapd", "snap:bare", "snap:core"} {
		if _, err := r.Remove(t.Context(), 9, daLoja("x", chave, protocol.UninstallSnap)); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "sustenta os outros programas") {
			t.Errorf("%s: %v", chave, err)
		}
	}
	// O serviço que não responde não vira "não está instalado".
	s.Recusa("snapd fora do ar")
	if _, err := r.Remove(t.Context(), 9, p); err == nil || errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "snapd fora do ar") {
		t.Errorf("sem resposta: %v", err)
	}
	if len(l.fez) != 1 {
		t.Errorf("rodou mais do que devia: %q", l.fez)
	}
}

func TestRemoverDoFlatpak(t *testing.T) {
	const lista, tira = "/usr/bin/flatpak list --system --app --columns=application,name,version,branch,arch,origin", "/usr/bin/flatpak uninstall --system -y --noninteractive org.gnome.Calculator"
	bin := filepath.Join(t.TempDir(), "flatpak")
	if err := os.WriteFile(bin, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := &loja{resp: map[string]string{lista: "org.gnome.Calculator\tCalculator\t51.1\tstable\tx86_64\tflathub\n"}}
	l.faz = map[string]func(){tira: func() { l.resp[lista] = "" }}
	r := &PackageRemover{Run: l, ReadFile: os.ReadFile, Stores: linuxapps.Stores{Run: l, Flatpak: bin}}
	p := daLoja("Calculator", "flatpak:org.gnome.Calculator", protocol.UninstallFlatpak)
	d, err := r.Remove(t.Context(), 9, p)
	if err != nil || d != "Flatpak: Calculator 51.1 removido; os arquivos dele ficam na pasta de cada pessoa, em .var/app/org.gnome.Calculator" {
		t.Errorf("%q %v", d, err)
	}
	// O comando terminou bem e o programa continua lá: não é sucesso.
	l.resp[lista], l.faz = "org.gnome.Calculator\tCalculator\t51.1\tstable\tx86_64\tflathub\n", nil
	if _, err := r.Remove(t.Context(), 9, p); err == nil || !strings.Contains(err.Error(), "Calculator continua instalado") {
		t.Errorf("continua: %v", err)
	}
	l.erro = map[string]error{tira: errors.New("disco cheio")}
	if _, err := r.Remove(t.Context(), 9, p); err == nil || !strings.Contains(err.Error(), "Flatpak: disco cheio") {
		t.Errorf("falha: %v", err)
	}
	for _, chave := range []string{"flatpak:nome-sem-pontos", "flatpak:org.a.b --all", "snap:firefox", "flatpak:"} {
		if _, err := r.Remove(t.Context(), 9, daLoja("x", chave, protocol.UninstallFlatpak)); !errors.Is(err, jobs.ErrRefused) {
			t.Errorf("%q: %v", chave, err)
		}
	}
	if slices.ContainsFunc(l.fez, func(s string) bool { return strings.Contains(s, "--all") }) {
		t.Errorf("rodou: %q", l.fez)
	}
}
