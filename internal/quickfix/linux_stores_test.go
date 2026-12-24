package quickfix

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/linuxapps/lojasfalsas"
)

const (
	flatpakLista   = "/usr/bin/flatpak list --system --app --columns=application,name,version,branch,arch,origin"
	flatpakRenova  = "/usr/bin/flatpak update --system -y --noninteractive"
	calculadora510 = "org.gnome.Calculator\tCalculator\t51.0\tstable\tx86_64\tflathub\n"
	calculadora511 = "org.gnome.Calculator\tCalculator\t51.1\tstable\tx86_64\tflathub\n"
)

func atualizaLojas(t *testing.T, c *comandos, socket string, comFlatpak bool) (string, error) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "flatpak")
	if comFlatpak {
		if err := os.WriteFile(bin, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := &Fixer{Run: c, Outside: c, Exists: tudoExiste, sys: linuxSystem{}, Stores: linuxapps.Stores{Run: c, Snapd: linuxapps.Snapd{Socket: socket}, Flatpak: bin, Menu: t.TempDir()}}
	return f.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixStores})
}

func TestLojasAtualizaOsDois(t *testing.T) {
	s := lojasfalsas.Novo(t, lojasfalsas.Programa("firefox", "Firefox", "146.0-1"), lojasfalsas.Programa("code", "VSCode", "1.100"), lojasfalsas.Peca("core24"))
	s.TemNova("firefox", "code", "core24")
	c := &comandos{resp: map[string]string{flatpakLista: calculadora510}, depois: map[string]func(*comandos){
		"/usr/bin/snap refresh": func(*comandos) { s.Versao("firefox", "147.0-1") }, // o code está aberto, e fica
		flatpakRenova:           func(c *comandos) { c.resp[flatpakLista] = calculadora511 },
	}}
	d, err := atualizaLojas(t, c, s.Socket, true)
	if err != nil || d != "2 programas atualizados: Firefox (146.0-1 → 147.0-1), Calculator (51.0 → 51.1); ficou para quando fechar, porque está aberto: VSCode" {
		t.Errorf("%q %v", d, err)
	}
	s.TemNova()
	if d, err := atualizaLojas(t, &comandos{resp: map[string]string{flatpakLista: calculadora511}}, s.Socket, true); err != nil || d != "3 programas, todos na versão mais nova" {
		t.Errorf("nada novo: %q %v", d, err)
	}
}

// A falha de uma loja não impede a outra, e conta o que a outra fez.
func TestLojasUmaFalhaEAOutraNao(t *testing.T) {
	s := lojasfalsas.Novo(t, lojasfalsas.Programa("firefox", "Firefox", "146.0-1"))
	c := &comandos{resp: map[string]string{flatpakLista: calculadora510}, erro: map[string]error{"/usr/bin/snap refresh": errors.New("unable to contact snap store")},
		depois: map[string]func(*comandos){flatpakRenova: func(c *comandos) { c.resp[flatpakLista] = calculadora511 }}}
	d, err := atualizaLojas(t, c, s.Socket, true)
	if err == nil || !strings.Contains(err.Error(), "Snap: unable to contact snap store") || d != "1 programa atualizado: Calculator (51.0 → 51.1)" {
		t.Errorf("%q %v", d, err)
	}
}

func TestLojasSemLoja(t *testing.T) {
	c := &comandos{}
	if _, err := atualizaLojas(t, c, filepath.Join(t.TempDir(), "nao-ha"), false); err == nil || !strings.Contains(err.Error(), "não tem o Snap nem o Flatpak") || len(c.fez) != 0 {
		t.Errorf("sem loja: %v %q", err, c.fez)
	}
	s := lojasfalsas.Novo(t, lojasfalsas.Peca("core24")) // o Ubuntu recém-instalado de servidor: o serviço existe, e nenhum programa
	if d, err := atualizaLojas(t, c, s.Socket, false); err != nil || !strings.Contains(d, "não há programa do Snap nem do Flatpak") || len(c.fez) != 0 {
		t.Errorf("sem programa: %q %v %q", d, err, c.fez)
	}
}
