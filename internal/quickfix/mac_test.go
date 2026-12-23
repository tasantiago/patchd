package quickfix

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// macVazio é um Mac sem ninguém com a sessão aberta.
var macVazio = macSystem{users: func(context.Context) ([]protocol.LoggedUser, error) { return nil, nil }}

func macCom(contas ...string) macSystem {
	return macSystem{users: func(context.Context) (l []protocol.LoggedUser, err error) {
		for i, c := range contas {
			l = append(l, protocol.LoggedUser{Account: c, Session: protocol.SessionConsole, Active: i == 0})
		}
		return l, nil
	}}
}

// responde é um Mac de mentira: uma função que responde a cada comando.
type responde struct {
	f   func(line string) (string, error)
	fez []string
}

func (r *responde) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	l := strings.Join(append([]string{name}, args...), " ")
	r.fez = append(r.fez, l)
	out, err := r.f(l)
	return []byte(out), err
}

func rapido(t *testing.T) {
	antes := macWait
	macWait = 10 * time.Millisecond
	t.Cleanup(func() { macWait = antes })
}

func corrige(t *testing.T, sys macSystem, r *responde, fix string) (string, error) {
	t.Helper()
	return (&Fixer{Run: r, Exists: tudoExiste, sys: sys}).Fix(t.Context(), jobs.QuickFixParams{Fix: fix})
}

// O macOS novo recusa o kickstart de parte dos serviços da Apple: aí o processo é encerrado, e ele volta sozinho.
func TestReiniciarServicoDoMac(t *testing.T) {
	recusa := errors.New("launchctl: exit status 150 (stderr: Could not kickstart service: 1: Operation not permitted)")
	for nome, c := range map[string]struct {
		kick, kill error
		ok         bool
		matou      bool
	}{
		"kickstart aceito":               {nil, nil, true, false},
		"recusado, e o processo encerra": {recusa, nil, true, true},
		"recusado, e nem estava de pé":   {recusa, errors.New("killall: exit status 1 (stderr: No matching processes were found)"), true, true},
		"nem um nem outro":               {recusa, errors.New("killall: exit status 1 (stderr: Operation not permitted)"), false, true},
	} {
		r := &responde{f: func(l string) (string, error) {
			switch {
			case strings.HasPrefix(l, "/bin/launchctl kickstart -k system/com.apple.audio.coreaudiod"):
				return "", c.kick
			case l == "/usr/bin/killall coreaudiod":
				return "", c.kill
			}
			t.Errorf("%s: comando %q", nome, l)
			return "", nil
		}}
		d, err := corrige(t, macVazio, r, jobs.QuickFixMacSound)
		if (err == nil) != c.ok || c.ok && d != "serviço de som reiniciado" || slices.Contains(r.fez, "/usr/bin/killall coreaudiod") != c.matou {
			t.Errorf("%s: %q %v %q", nome, d, err, r.fez)
		}
	}
}

func TestBloquearATelaDoMac(t *testing.T) {
	rapido(t)
	const sim, nao = "<key>IOConsoleLocked</key>\n\t<true/>", "<key>IOConsoleLocked</key>\n\t<false/>"
	mac := func(antes, depois string) (*responde, *bool) {
		pediu := false
		return &responde{f: func(l string) (string, error) {
			switch {
			case l == "/usr/bin/id -u ana.souza":
				return "501", nil
			case strings.HasPrefix(l, "/usr/sbin/ioreg"):
				if pediu {
					return depois, nil
				}
				return antes, nil
			case strings.HasPrefix(l, "/bin/launchctl asuser 501") && strings.Contains(l, "SACLockScreenImmediate"):
				pediu = true
				return "0", nil
			}
			return "", errors.New("comando que não conheço: " + l)
		}}, &pediu
	}
	r, pediu := mac(nao, sim)
	if d, err := corrige(t, macCom("ana.souza"), r, jobs.QuickFixLock); err != nil || d != "tela bloqueada na sessão de ana.souza" || !*pediu {
		t.Errorf("bloquear: %q %v", d, err)
	}
	r, pediu = mac(sim, sim)
	if d, err := corrige(t, macCom("ana.souza"), r, jobs.QuickFixLock); err != nil || d != "a tela já estava bloqueada" || *pediu {
		t.Errorf("já bloqueada: %q %v", d, err)
	}
	// O macOS aceitou e nada mudou: não se diz que bloqueou.
	r, _ = mac(nao, nao)
	if d, err := corrige(t, macCom("ana.souza"), r, jobs.QuickFixLock); err == nil || d != "" {
		t.Errorf("não bloqueou: %q %v", d, err)
	}
	r, pediu = mac(nao, sim)
	if d, err := corrige(t, macVazio, r, jobs.QuickFixLock); !errors.Is(err, errNobody) || d != "" || *pediu {
		t.Errorf("ninguém: %q %v", d, err)
	}
	// A conta que ficou aberta por baixo, na troca rápida, não é a da tela.
	sys := macCom("ana.souza")
	users := sys.users
	sys.users = func(ctx context.Context) ([]protocol.LoggedUser, error) {
		l, _ := users(ctx)
		l[0].Active = false
		return l, nil
	}
	if d, err := corrige(t, sys, r, jobs.QuickFixLock); !errors.Is(err, errNobody) || *pediu {
		t.Errorf("sessão de fundo: %q %v", d, err)
	}
	if !(&Fixer{}).CanLock("darwin") {
		t.Error("o Mac sabe bloquear, e não anuncia")
	}
}

func TestDestravarAMesaDoMac(t *testing.T) {
	rapido(t)
	const certo = "Finder, Dock e barra de menus reiniciados na sessão de ana.souza"
	for nome, c := range map[string]struct {
		antes        map[string]string // o SystemUIServer nunca está de pé
		morre, volta bool              // com o killall
		forca        bool              // o launchctl resolve
		erro         string
		usou         []string // o que passou pelo launchctl
	}{
		"volta sozinho":            {map[string]string{"Dock": "10", "Finder": "11", "ControlCenter": "13"}, true, true, false, "", nil},
		"não sai com educação":     {map[string]string{"Dock": "10", "Finder": "11"}, false, true, true, "", []string{"Dock.agent", "Finder"}},
		"sai e não volta":          {map[string]string{"Dock": "10", "Finder": "11"}, true, false, true, "", []string{"Dock.agent", "Finder"}},
		"o Finder nem estava lá":   {map[string]string{"Dock": "10"}, true, true, true, "", []string{"Finder"}},
		"nem à força":              {map[string]string{"Dock": "10", "Finder": "11"}, false, true, false, `o Dock não reiniciou (antes "10", agora "10")`, []string{"Dock.agent"}},
		"nem à força, e não volta": {map[string]string{"Dock": "10", "Finder": "11"}, true, false, false, `o Dock não reiniciou (antes "10", agora "")`, []string{"Dock.agent"}},
	} {
		pid := c.antes
		var usou []string
		r := &responde{f: func(l string) (string, error) {
			switch {
			case l == "/usr/bin/id -u ana.souza":
				return "501", nil
			case strings.HasPrefix(l, "/usr/bin/pgrep -x "):
				if p := pid[strings.TrimPrefix(l, "/usr/bin/pgrep -x ")]; p != "" {
					return p + "\n", nil
				}
				return "", errors.New("exit status 1")
			case strings.HasPrefix(l, "/usr/bin/killall -u ana.souza "):
				p := strings.TrimPrefix(l, "/usr/bin/killall -u ana.souza ")
				if pid[p] == "" {
					t.Errorf("%s: encerrou o que não estava de pé: %s", nome, p)
				}
				if c.morre {
					if pid[p] += "0"; !c.volta {
						pid[p] = ""
					}
				}
				return "", nil
			case strings.HasPrefix(l, "/bin/launchctl kickstart -k gui/501/com.apple."):
				s := strings.TrimPrefix(l, "/bin/launchctl kickstart -k gui/501/com.apple.")
				usou = append(usou, s)
				if !c.forca {
					return "", errors.New("Operation not permitted")
				}
				pid[strings.TrimSuffix(s, ".agent")] = "99"
				return "", nil
			}
			return "", errors.New("comando que não conheço: " + l)
		}}
		d, err := corrige(t, macCom("ana.souza"), r, jobs.QuickFixMacDesk)
		if (err == nil) != (c.erro == "") || err == nil && d != certo || err != nil && (!strings.Contains(err.Error(), c.erro) || !strings.Contains(err.Error(), "not permitted")) || !slices.Equal(usou, c.usou) {
			t.Errorf("%s: %q %v; pela força: %q", nome, d, err, usou)
		}
	}
	r := &responde{f: func(string) (string, error) { return "", errors.New("não devia pedir nada") }}
	if d, err := corrige(t, macVazio, r, jobs.QuickFixMacDesk); !errors.Is(err, errNobody) || d != "" || len(r.fez) > 0 {
		t.Errorf("ninguém: %q %v %q", d, err, r.fez)
	}
}

func TestAtualizacaoDeSoftwareDoMac(t *testing.T) {
	lista, erro := "Software Update found the following new or updated software:\n* Label: Safari27.3.1TahoeAuto-27.3.1\n\tTitle: Safari\n* Label: macOS Tahoe 26.7.5-25G450\n\tTitle: macOS\n", error(nil)
	r := &responde{f: func(l string) (string, error) {
		if l == "/usr/sbin/softwareupdate --list" {
			return lista, erro
		}
		return "", nil
	}}
	if d, err := corrige(t, macVazio, r, jobs.QuickFixMacUpdate); err != nil || d != "serviço reiniciado; a busca respondeu: 2 atualizações disponíveis" || r.fez[0] != "/bin/launchctl kickstart -k system/com.apple.softwareupdated" {
		t.Errorf("%q %v %q", d, err, r.fez)
	}
	lista = "No new software available.\n"
	if d, err := corrige(t, macVazio, r, jobs.QuickFixMacUpdate); err != nil || !strings.HasSuffix(d, ": 0 atualizações disponíveis") {
		t.Errorf("em dia: %q %v", d, err)
	}
	erro = errors.New("sem resposta")
	if _, err := corrige(t, macVazio, r, jobs.QuickFixMacUpdate); err == nil || !strings.Contains(err.Error(), "a busca continua falhando") {
		t.Errorf("continua ruim: %v", err)
	}
}

// Só as proteções: baixar e instalar versão nova é da aprovação em Patch, e fica como está.
func TestProtecoesAutomaticasDoMac(t *testing.T) {
	valor := "1\n"
	r := &responde{f: func(l string) (string, error) {
		if strings.Contains(l, " read ") {
			return valor, nil
		}
		return "", nil
	}}
	if d, err := corrige(t, macVazio, r, jobs.QuickFixMacAuto); err != nil || d == "" {
		t.Errorf("%q %v", d, err)
	}
	for _, k := range []string{"AutomaticCheckEnabled", "ConfigDataInstall", "CriticalUpdateInstall"} {
		if !slices.Contains(r.fez, "/usr/bin/defaults write /Library/Preferences/com.apple.SoftwareUpdate "+k+" -bool true") {
			t.Errorf("faltou %s: %q", k, r.fez)
		}
	}
	if s := strings.Join(r.fez, "\n"); strings.Contains(s, "AutomaticDownload") || strings.Contains(s, "AutomaticallyInstall") {
		t.Errorf("mexeu no que é da aprovação:\n%s", s)
	}
	valor = "0\n"
	if _, err := corrige(t, macVazio, r, jobs.QuickFixMacAuto); err == nil || !strings.Contains(err.Error(), "perfil") {
		t.Errorf("um perfil manda, e não disse: %v", err)
	}
}
