package localadmin

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/adminpw"
)

// pergunta roda as regras como o polkit as roda (o init.js dele), e diz quem a janela aceita para uma pessoa e os grupos dela.
func pergunta(t *testing.T, regras []string, interna bool, pessoa string, grupos ...string) []string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem o node, que roda a regra")
	}
	lista := "_adminRuleFuncs"
	if !interna {
		lista = "_outroNome"
	}
	g, _ := json.Marshal(append([]string{}, grupos...))
	js := `var polkit = {}; polkit.` + lista + ` = []; polkit.addAdminRule = function(f) { polkit.` + lista + `.push(f); };
` + strings.Join(regras, "\n") + `
var pessoa = {user: "` + pessoa + `", isInGroup: function(g) { return ` + string(g) + `.indexOf(g) >= 0; }}, r = null, l = polkit.` + lista + `;
for (var i = 0; i < l.length && !r; i++) { r = l[i]({}, pessoa); }
console.log(JSON.stringify(r));`
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	var quem []string
	if err := json.Unmarshal(out, &quem); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return quem
}

// A conta de suporte vem primeiro para quem não é administrador; o que o computador já aceitava continua.
func TestQuemAJanelaDoAdministradorAceita(t *testing.T) {
	const ubuntu, fedora = `polkit.addAdminRule(function(a, s) { return ["unix-group:sudo", "unix-group:admin"]; });`, `polkit.addAdminRule(function(a, s) { return ["unix-group:wheel"]; });`
	const daCasa = `polkit.addAdminRule(function(a, s) { if (s.user == "bia") { return ["unix-user:bia"]; } });`
	for _, c := range []struct {
		nome, pessoa string
		regras       []string
		semLista     bool
		grupos, quer []string
	}{
		{nome: "Ubuntu", pessoa: "ana", regras: []string{askedJS("suporte"), ubuntu}, quer: []string{"unix-user:suporte", "unix-group:sudo", "unix-group:admin"}},
		{nome: "Fedora", pessoa: "ana", regras: []string{askedJS("suporte"), fedora}, quer: []string{"unix-user:suporte", "unix-group:wheel"}},
		{nome: "quem já é administrador", pessoa: "rui", regras: []string{askedJS("suporte"), ubuntu}, grupos: []string{"rui", "sudo"}, quer: []string{"unix-group:sudo", "unix-group:admin"}},
		{nome: "uma regra da casa", pessoa: "bia", regras: []string{askedJS("root"), daCasa, ubuntu}, quer: []string{"unix-user:root", "unix-user:bia"}},
		{nome: "sem regra nenhuma", pessoa: "ana", regras: []string{askedJS("root")}, quer: []string{"unix-user:root", "unix-group:sudo", "unix-group:wheel"}},
		{nome: "um polkit que mude por dentro", pessoa: "ana", regras: []string{askedJS("suporte"), ubuntu}, semLista: true, quer: []string{"unix-user:suporte", "unix-group:sudo", "unix-group:wheel"}},
	} {
		if quem := pergunta(t, c.regras, !c.semLista, c.pessoa, c.grupos...); !slices.Equal(quem, c.quer) {
			t.Errorf("%s: %q; quero %q", c.nome, quem, c.quer)
		}
	}
}

func TestJanelaDoAdministradorNaTroca(t *testing.T) {
	pw := adminpw.Generate()
	troca := func(l *linuxDeMentira, s linuxSupport, conta, quer string) {
		t.Helper()
		if d, err := s.set(t.Context(), conta, pw, nil); err != nil || d != quer {
			t.Errorf("%s: %q %v", conta, d, err)
		}
	}
	regra := func(l *linuxDeMentira, nome string) string {
		b, _ := os.ReadFile(l.arquivo(nome))
		return string(b)
	}
	const nova, velha = "polkit-1/rules.d/49-patchd-z-suporte.rules", "polkit-1/localauthority.conf.d/90-patchd-suporte.conf"

	l, s := novoLinux(t, "sudo") // um servidor, sem o polkit
	troca(l, s, "root", "senha de root trocada")
	if slices.ContainsFunc(l.pediu, func(p string) bool { return strings.HasPrefix(p, "sh ") }) {
		t.Errorf("sem o polkit: %q", l.pediu)
	}

	l, s = novoLinux(t, "sudo") // o Xfce deixa escolher a conta: só o root, que não está em lista nenhuma, precisa da regra
	l.grava("polkit-1/rules.d/50-default.rules", "")
	troca(l, s, "rui", "senha de rui trocada")
	if regra(l, nova) != "" {
		t.Error("no Xfce, com uma conta do grupo")
	}
	troca(l, s, "root", "senha de root trocada")
	if regra(l, nova) != askedJS("root") {
		t.Errorf("no Xfce, com o root: %q", regra(l, nova))
	}

	l, s = novoLinux(t, "sudo") // o GNOME de hoje
	l.grava("../usr/bin/gnome-shell", "")
	l.grava("polkit-1/rules.d/50-default.rules", "")
	troca(l, s, "rui", "senha de rui trocada")
	if regra(l, nova) != askedJS("rui") {
		t.Errorf("no GNOME: %q", regra(l, nova))
	}
	l.quebrado = "sh" // a senha já trocou: é um aviso
	troca(l, s, "rui", "senha de rui trocada (a janela que pede a senha de administrador pode pedir a de outra conta: a regra do polkit não foi escrita: sh: não deu)")

	l, s = novoLinux(t, "sudo") // o Ubuntu 22.04, com alguém administrador por tempo limitado agora
	l.grava("../usr/bin/gnome-shell", "")
	l.grava("polkit-1/localauthority.conf.d/50-localauthority.conf", "[Configuration]\nAdminIdentities=unix-user:0\n")
	l.grava("polkit-1/localauthority.conf.d/51-ubuntu-admin.conf", "[Configuration]\nAdminIdentities=unix-group:sudo;unix-group:admin\n")
	l.grava("polkit-1/localauthority.conf.d/99-patchd-tempo.conf", "[Configuration]\nAdminIdentities=unix-group:sudo;unix-group:admin;unix-user:1000\n")
	for range 2 { // de novo, não cresce
		troca(l, s, "rui", "senha de rui trocada")
		if r := regra(l, velha); !strings.HasPrefix(r, "# patchd: ") || !strings.HasSuffix(r, "\n[Configuration]\nAdminIdentities=unix-user:rui;unix-group:sudo;unix-group:admin\n") || regra(l, nova) != "" {
			t.Errorf("no polkit antigo: %q", r)
		}
	}
}

// O programa que grava, de verdade: o arquivo novo, a troca por cima do que já havia, as permissões, e nada pela metade no caminho.
func TestGravarUmArquivoDoSistema(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil || os.PathSeparator == '\\' {
		t.Skip("sem o sh")
	}
	p := filepath.Join(t.TempDir(), "49 com espaço.rules")
	grava := func(texto, modo string) error {
		cmd := exec.Command(sh, "-c", writeScript, "sh", p, modo)
		cmd.Stdin = strings.NewReader(texto)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w %s", err, out)
		}
		return nil
	}
	for _, c := range []struct {
		texto, modo string
		quer        os.FileMode
	}{{"um\ndois\n", "0644", 0o644}, {"três\n", "0440", 0o440}, {"quatro\n", "0644", 0o644}} {
		if err := grava(c.texto, c.modo); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		fi, err := os.Stat(p)
		if string(b) != c.texto || err != nil || fi.Mode().Perm() != c.quer {
			t.Errorf("%q %v %v", b, fi, err)
		}
	}
	if err := os.Chmod(filepath.Dir(p), 0o500); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		if err := grava("cinco\n", "0644"); err == nil {
			t.Error("gravou sem poder")
		}
	}
	_ = os.Chmod(filepath.Dir(p), 0o700)
	if l, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*.novo")); len(l) != 0 {
		t.Errorf("sobrou %q", l)
	}
}
