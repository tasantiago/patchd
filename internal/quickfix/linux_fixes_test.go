package quickfix

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
)

// sessaoDaAna: a ana (1000) na tela, com a sessão no arquivo do logind.
func sessaoDaAna(t *testing.T, tipo string) func() (*askscreen.Session, error) {
	dir := t.TempDir()
	if tipo != "" {
		if err := os.WriteFile(filepath.Join(dir, "2"), []byte("UID=1000\nUSER=ana\nACTIVE=1\nSTATE=active\nREMOTE=0\nTYPE="+tipo+"\nCLASS=user\nDISPLAY=:0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := &askscreen.Asker{SessionsDir: dir, RuntimeDir: "/run/user", Runuser: []string{"/usr/sbin/runuser"}, Exists: func(p string) bool { return p == "/usr/sbin/runuser" }, HomeOf: func(string) string { return "" }}
	return a.Session
}

const daAna = "/usr/sbin/runuser -u ana -- /usr/bin/env LC_ALL=C.UTF-8 LANG=C.UTF-8 XDG_RUNTIME_DIR=/run/user/1000 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus DISPLAY=:0 /usr/bin/systemctl --user "

func TestLinuxSom(t *testing.T) {
	c := &comandos{resp: map[string]string{daAna + "is-active pipewire.service": "active\n", daAna + "is-active pipewire-pulse.service": "failed\n", daAna + "is-active wireplumber.service": "active\n", daAna + "is-active pulseaudio.service": "inactive\n"}}
	c.depois = map[string]func(*comandos){daAna + "restart pipewire.service wireplumber.service pipewire-pulse.service": func(c *comandos) {
		c.resp[daAna+"is-active pipewire-pulse.service"] = "active\n"
	}}
	d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxSound)
	if err != nil || d != "som reiniciado na sessão de ana (pipewire, wireplumber, pipewire-pulse)" {
		t.Errorf("%q %v\n%q", d, err, c.fez)
	}
	c.depois = nil
	c.resp[daAna+"is-active pipewire-pulse.service"] = "failed\n"
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxSound); err == nil || !strings.Contains(err.Error(), "o som não voltou: pipewire-pulse") {
		t.Errorf("não voltou: %v", err)
	}
	if _, err := pede(t, linuxSystem{}, &comandos{}, jobs.QuickFixLinuxSound); err == nil || !strings.Contains(err.Error(), "não tem o PipeWire nem o PulseAudio") {
		t.Errorf("sem serviço de som: %v", err)
	}
	f := &Fixer{Run: c, Exists: tudoExiste, Session: sessaoDaAna(t, ""), sys: linuxSystem{}}
	if _, err := f.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixLinuxSound}); !errors.Is(err, errNobody) {
		t.Errorf("ninguém na tela: %v", err)
	}
}

func TestLinuxBluetooth(t *testing.T) {
	const lista, religa, reinicia, ativo = "/usr/sbin/rfkill list bluetooth", "/usr/sbin/rfkill unblock bluetooth", "/usr/bin/systemctl restart bluetooth.service", "/usr/bin/systemctl is-active bluetooth.service"
	c := &comandos{resp: map[string]string{lista: "1: hci0: Bluetooth\n\tSoft blocked: yes\n\tHard blocked: no\n", ativo: "active\n"}}
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxBluetooth); err != nil || !strings.Contains(d, "o rádio estava desligado e foi religado") || !c.rodou(religa) || !c.rodou(reinicia) || !c.rodou("bluetoothctl --timeout 5 power on") {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
	c = &comandos{resp: map[string]string{lista: "1: hci0: Bluetooth\n\tSoft blocked: no\n\tHard blocked: yes\n", ativo: "active\n"}}
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxBluetooth); err == nil || !strings.Contains(err.Error(), "só dá para ligar nele") || c.rodou(reinicia) {
		t.Errorf("pela tecla: %v", err)
	}
	c = &comandos{resp: map[string]string{ativo: "failed\n"}}
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxBluetooth); err == nil || !strings.Contains(err.Error(), "parou de novo") {
		t.Errorf("não ficou de pé: %v", err)
	}
	semRadio := &Fixer{Run: c, Exists: func(p string) bool { return p != "/sys/class/bluetooth" }, sys: linuxSystem{}}
	if _, err := semRadio.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixLinuxBluetooth}); err == nil || !strings.Contains(err.Error(), "não vê nenhum adaptador") {
		t.Errorf("sem adaptador: %v", err)
	}
}

func TestLinuxLoginDoDominio(t *testing.T) {
	const sssd, winbind = "/usr/bin/systemctl is-active sssd.service", "/usr/bin/systemctl is-active winbind.service"
	c := &comandos{resp: map[string]string{sssd: "active\n"}, erro: map[string]error{"/usr/sbin/sss_cache -E": errors.New("exit status 2")}}
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixDomainLogin); err != nil || !strings.Contains(d, "SSSD reiniciado") || !c.rodou("/usr/bin/systemctl restart sssd.service") || c.rodou("winbind") {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
	c = &comandos{resp: map[string]string{winbind: "active\n"}}
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixDomainLogin); err != nil || !strings.Contains(d, "Winbind reiniciado") || !c.rodou("/usr/bin/net cache flush") {
		t.Errorf("%q %v", d, err)
	}
	// O SSSD parado por falha, mas habilitado: é o caso em que ninguém entra.
	c = &comandos{resp: map[string]string{sssd: "failed\n", "/usr/bin/systemctl is-enabled sssd.service": "enabled\n"}}
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixDomainLogin); err == nil || !strings.Contains(err.Error(), "journalctl -u sssd.service") || !c.rodou("reset-failed sssd.service") {
		t.Errorf("não sobe: %v %q", err, c.fez)
	}
	// O RHEL e o Fedora deixam o SSSD habilitado mesmo fora de domínio: ele não sobe por falta de configuração, e não por defeito.
	c.resp["/usr/bin/systemctl show -p ConditionResult --value sssd.service"] = "no\n"
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixDomainLogin); err == nil || !strings.Contains(err.Error(), "não entra pelo domínio") {
		t.Errorf("SSSD sem configuração: %v", err)
	}
	if _, err := pede(t, linuxSystem{}, &comandos{}, jobs.QuickFixDomainLogin); err == nil || !strings.Contains(err.Error(), "não entra pelo domínio") {
		t.Errorf("fora de domínio: %v", err)
	}
}

func TestLinuxContaTravada(t *testing.T) {
	const texto = "ana:\nWhen                Type  Source                                           Valid\n2026-12-24 01:20:31 TTY   pts/0                                                V\n2026-12-24 01:20:40 TTY   pts/0                                                V\n2026-12-24 01:20:52 SVC   sshd                                                 I\nrui:\nWhen                Type  Source                                           Valid\nana.souza@exemplo.local:\nWhen                Type  Source                                           Valid\n2026-12-24 01:22:00 RHOST 192.0.2.7                                            V\n"
	c := &comandos{resp: map[string]string{"/usr/sbin/faillock": texto}}
	d, err := pede(t, linuxSystem{}, c, jobs.QuickFixUnlockAccount)
	if err != nil || d != "contagem zerada: ana (2 senhas erradas), ana.souza@exemplo.local (1 senha errada)" || !c.rodou("/usr/sbin/faillock --user ana --reset") || c.rodou("--user rui") {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
	if d, err := pede(t, linuxSystem{}, &comandos{}, jobs.QuickFixUnlockAccount); err != nil || !strings.Contains(d, "nenhuma conta com senha errada") {
		t.Errorf("nada travado: %q %v", d, err)
	}
	sem := &Fixer{Run: c, Exists: func(string) bool { return false }, sys: linuxSystem{}}
	if _, err := sem.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixUnlockAccount}); err == nil || !strings.Contains(err.Error(), "não conta senhas erradas") {
		t.Errorf("sem o faillock: %v", err)
	}
	semUso := &Fixer{Run: c, Exists: func(p string) bool { return p == "/usr/sbin/faillock" }, sys: linuxSystem{}}
	if _, err := semUso.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixUnlockAccount}); err == nil || !strings.Contains(err.Error(), "não está em uso") {
		t.Errorf("sem uso: %v", err)
	}
	// Um nome que viraria opção do comando não passa.
	if l := failedLogins("--reset:\n x V\nana -x:\n x V\n"); len(l) != 0 {
		t.Errorf("nome aceito: %+v", l)
	}
}

func TestLinuxAreaDeTrabalho(t *testing.T) {
	deskWait, deskStay, deskLook = 30*time.Millisecond, 5*time.Millisecond, time.Millisecond
	t.Cleanup(func() { deskWait, deskStay, deskLook = 15*time.Second, 3*time.Second, 500*time.Millisecond })
	const ve, mata = "/usr/bin/pgrep -u 1000 -x ", "/usr/bin/pkill -%s -u 1000 -x "
	morre := func(nome, sinal, novo string) *comandos {
		return &comandos{resp: map[string]string{ve + nome: "100\n"}, depois: map[string]func(*comandos){strings.Replace(mata, "%s", sinal, 1) + nome: func(c *comandos) { c.resp[ve+nome] = novo }}}
	}
	for nome, sinal := range map[string]string{"plasmashell": "KILL", "xfce4-panel": "KILL", "mate-panel": "KILL", "gnome-shell": "HUP"} {
		c := morre(nome, sinal, "200\n")
		if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxDesk); err != nil || !strings.HasPrefix(d, "reiniciado na sessão de ana: a barra do ") || c.rodou("systemd-run") {
			t.Errorf("%s: %q %v %q", nome, d, err, c.fez)
		}
	}
	// O Cinnamon: o lançador antes, e um lançador novo depois.
	c := morre("cinnamon", "KILL", "200\n")
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxDesk); err != nil || !strings.Contains(d, "Cinnamon") {
		t.Errorf("cinnamon: %q %v", d, err)
	}
	i, j, k := slices.IndexFunc(c.fez, func(l string) bool { return strings.HasSuffix(l, "-x cinnamon-launch") }), slices.IndexFunc(c.fez, func(l string) bool { return strings.HasSuffix(l, "-KILL -u 1000 -x cinnamon") }),
		slices.IndexFunc(c.fez, func(l string) bool { return strings.HasSuffix(l, "--setenv=DISPLAY=:0 /usr/bin/cinnamon-launcher") })
	if i < 0 || j < i || k < j {
		t.Errorf("ordem do Cinnamon: %q", c.fez)
	}
	// A que não volta sozinha é aberta; a que nem assim volta vira erro, com o que fazer.
	c = morre("lxqt-panel", "KILL", "")
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxDesk); err == nil || !strings.Contains(err.Error(), "não voltou: a barra do LXQt. Peça para ana salvar") || !c.rodou("/usr/bin/lxqt-panel") {
		t.Errorf("não volta: %v %q", err, c.fez)
	}
	// No Wayland, a barra do GNOME é a sessão inteira.
	c = morre("gnome-shell", "HUP", "200\n")
	f := &Fixer{Run: c, Exists: tudoExiste, Session: sessaoDaAna(t, "wayland"), sys: linuxSystem{}}
	if _, err := f.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixLinuxDesk}); err == nil || !strings.Contains(err.Error(), "reiniciar fecharia tudo") || c.rodou("pkill") {
		t.Errorf("wayland: %v %q", err, c.fez)
	}
	if _, err := pede(t, linuxSystem{}, &comandos{}, jobs.QuickFixLinuxDesk); err == nil || !strings.Contains(err.Error(), "não reconheço") {
		t.Errorf("ambiente desconhecido: %v", err)
	}
}

// Achado no Zorin OS 18: a barra do GNOME voltava, mas por baixo da tela "Algo deu errado", e o painel dizia que tinha dado certo.
func TestLinuxAreaDeTrabalhoDoGnome(t *testing.T) {
	deskWait, deskStay, deskLook = 120*time.Millisecond, 40*time.Millisecond, time.Millisecond // ficar: mais que um salto do relógio do Windows (16 ms)
	t.Cleanup(func() { deskWait, deskStay, deskLook = 15*time.Second, 3*time.Second, 500*time.Millisecond })
	const ve, encerra = "/usr/bin/pgrep -u 1000 -x ", "/usr/bin/pkill -HUP -u 1000 -x gnome-shell"
	caso := func(depois func(*comandos)) *comandos {
		return &comandos{resp: map[string]string{ve + "gnome-shell": "100\n"}, depois: map[string]func(*comandos){encerra: depois}}
	}
	c := caso(func(c *comandos) { c.resp[ve+"gnome-shell"], c.resp[ve+"gnome-session-f"] = "200\n", "199\n" })
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxDesk); err == nil || !strings.Contains(err.Error(), "Avise ana: o que não foi salvo se perde") {
		t.Errorf("com a tela de erro: %q %v", d, err)
	}
	// A que não volta não ganha outra aberta por fora.
	c = caso(func(c *comandos) { c.resp[ve+"gnome-shell"] = "" })
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxDesk); err == nil || !strings.Contains(err.Error(), "não voltou: a barra do GNOME") || c.rodou("systemd-run") {
		t.Errorf("não volta: %v %q", err, c.fez)
	}
	// A que volta e cai em seguida, várias vezes, não conta como de volta.
	c = caso(func(c *comandos) { c.resp[ve+"gnome-shell"] = "200\n" })
	n := 200
	c.depois[ve+"gnome-shell"] = func(c *comandos) {
		if c.resp[ve+"gnome-shell"] != "100\n" {
			n++
			c.resp[ve+"gnome-shell"] = strconv.Itoa(n) + "\n"
		}
	}
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLinuxDesk); err == nil {
		t.Errorf("caindo sem parar, e deu por feito: %q", d)
	}
}
