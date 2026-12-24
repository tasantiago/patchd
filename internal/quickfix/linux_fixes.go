package quickfix

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
)

// As correções que só o Linux tem (jobs.LinuxFixes, docs/correcoes-rapidas.md).

func (f *Fixer) linuxOnly(ctx context.Context, id string) (string, error) {
	switch id {
	case jobs.QuickFixPackages:
		return f.repairPackages(ctx)
	case jobs.QuickFixStores:
		return f.updateStores(ctx)
	case jobs.QuickFixLinuxSound:
		return f.soundLinux(ctx)
	case jobs.QuickFixLinuxBluetooth:
		return f.bluetoothLinux(ctx)
	case jobs.QuickFixLinuxDesk:
		return f.deskLinux(ctx)
	case jobs.QuickFixDomainLogin:
		return f.domainLogin(ctx)
	case jobs.QuickFixUnlockAccount:
		return f.unlockAccounts(ctx)
	}
	return "", ErrNotHere
}

// session: a sessão de quem está na tela. O som e a área de trabalho são de cada pessoa.
func (f *Fixer) session() (*askscreen.Session, error) {
	if f.Session == nil {
		return nil, ErrNotHere
	}
	s, err := f.Session()
	if errors.Is(err, askscreen.ErrNoUser) {
		return nil, errNobody
	}
	return s, err
}

// soundUnits: os serviços de som da sessão, na ordem em que voltam. O PulseAudio, nas distribuições mais antigas.
var soundUnits = []string{"pipewire.service", "wireplumber.service", "pipewire-media-session.service", "pipewire-pulse.service", "pulseaudio.service"}

func (f *Fixer) soundLinux(ctx context.Context) (string, error) {
	s, err := f.session()
	if err != nil {
		return "", err
	}
	ctl := f.first("/usr/bin/systemctl", "/bin/systemctl")
	if ctl == "" {
		return "", errors.New("sem systemctl")
	}
	user := func(args ...string) (string, error) {
		name, argv := s.Command(append([]string{ctl, "--user"}, args...)...)
		out, err := f.Run.Run(ctx, name, argv...)
		return strings.TrimSpace(string(out)), err
	}
	var units []string
	for _, u := range soundUnits {
		switch st, _ := user("is-active", u); st { // sai com código quando não está
		case "active", "activating", "failed":
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return "", fmt.Errorf("a sessão de %s não tem o PipeWire nem o PulseAudio de pé", s.User)
	}
	_, _ = user(append([]string{"reset-failed"}, units...)...)
	if _, err := user(append([]string{"restart"}, units...)...); err != nil {
		return "", fmt.Errorf("reiniciar o som: %w", err)
	}
	var down []string
	for _, u := range units {
		if st, _ := user("is-active", u); st != "active" {
			down = append(down, strings.TrimSuffix(u, ".service"))
		}
	}
	if len(down) > 0 {
		return "", errors.New("o som não voltou: " + strings.Join(down, ", "))
	}
	for i := range units {
		units[i] = strings.TrimSuffix(units[i], ".service")
	}
	return "som reiniciado na sessão de " + s.User + " (" + strings.Join(units, ", ") + ")", nil
}

func (f *Fixer) bluetoothLinux(ctx context.Context) (string, error) {
	ctl := f.first("/usr/bin/systemctl", "/bin/systemctl")
	if ctl == "" {
		return "", errors.New("sem systemctl")
	}
	if f.first("/sys/class/bluetooth") == "" {
		return "", errors.New("o sistema não vê nenhum adaptador Bluetooth: este computador não tem, ou ele está desligado na BIOS")
	}
	var did []string
	if rf := f.first("/usr/sbin/rfkill", "/sbin/rfkill", "/usr/bin/rfkill"); rf != "" {
		before, _ := f.Run.Run(ctx, rf, "list", "bluetooth")
		if strings.Contains(string(before), "Hard blocked: yes") {
			return "", errors.New("o Bluetooth está desligado pela chave ou pela tecla do próprio computador (ou pelo modo avião): só dá para ligar nele")
		}
		if strings.Contains(string(before), "Soft blocked: yes") {
			if _, err := f.Run.Run(ctx, rf, "unblock", "bluetooth"); err != nil {
				return "", fmt.Errorf("desbloquear o rádio: %w", err)
			}
			did = append(did, "o rádio estava desligado e foi religado")
		}
	}
	const unit = "bluetooth.service"
	if _, err := f.Run.Run(ctx, ctl, "restart", unit); err != nil {
		return "", err
	}
	if !f.active(ctx, ctl, unit) {
		return "", errors.New("o serviço de Bluetooth iniciou e parou de novo")
	}
	if bt := f.first("/usr/bin/bluetoothctl"); bt != "" {
		_, _ = f.Run.Run(ctx, bt, "--timeout", "5", "power", "on")
	}
	return strings.Join(append(did, "serviço de Bluetooth reiniciado"), "; "), nil
}

// domainLogin faz o computador perguntar de novo ao domínio quem é quem: a senha trocada, o grupo novo, a conta desbloqueada. O que ele
// guarda é marcado como vencido, e não apagado: sem o controlador por perto, a pessoa continua entrando.
func (f *Fixer) domainLogin(ctx context.Context) (string, error) {
	ctl := f.first("/usr/bin/systemctl", "/bin/systemctl")
	if ctl == "" {
		return "", errors.New("sem systemctl")
	}
	for _, d := range []struct {
		unit, name string
		tools      []string
		args       []string
	}{
		{"sssd.service", "SSSD", []string{"/usr/sbin/sss_cache", "/usr/bin/sss_cache"}, []string{"-E"}},
		{"winbind.service", "Winbind", []string{"/usr/bin/net"}, []string{"cache", "flush"}},
	} {
		if !f.active(ctx, ctl, d.unit) && !f.enabled(ctx, ctl, d.unit) {
			continue
		}
		if tool := f.first(d.tools...); tool != "" {
			_, _ = f.Run.Run(ctx, tool, d.args...) // sem nada guardado, sai com erro
		}
		_, _ = f.Run.Run(ctx, ctl, "reset-failed", d.unit)
		if _, err := f.Run.Run(ctx, ctl, "restart", d.unit); err != nil {
			return "", fmt.Errorf("reiniciar o %s: %w", d.name, err)
		}
		if !f.active(ctx, ctl, d.unit) {
			if f.notForHere(ctx, ctl, d.unit) {
				continue
			}
			return "", fmt.Errorf("o %s iniciou e parou de novo: veja o que ele diz no terminal (journalctl -u %s -n 30)", d.name, d.unit)
		}
		return "o computador vai perguntar de novo ao domínio (" + d.name + " reiniciado, com o que ele guardava vencido)", nil
	}
	return "", errors.New("este computador não entra pelo domínio (sem o SSSD nem o Winbind)")
}

// unlockAccounts zera a contagem de senhas erradas deste computador (pam_faillock). A conta do domínio trava no controlador, e não aqui.
func (f *Fixer) unlockAccounts(ctx context.Context) (string, error) {
	tool := f.first("/usr/sbin/faillock", "/sbin/faillock", "/usr/bin/faillock")
	if tool == "" {
		return "", errors.New("este computador não conta senhas erradas (sem o pam_faillock)")
	}
	if f.first("/run/faillock", "/var/run/faillock") == "" { // a contagem só existe onde o PAM foi configurado para contar
		return "", errors.New("este computador não conta senhas erradas (o pam_faillock não está em uso)")
	}
	out, err := f.Run.Run(ctx, tool)
	if err != nil {
		return "", err
	}
	users := failedLogins(string(out))
	if len(users) == 0 {
		return "nenhuma conta com senha errada na contagem deste computador (a conta do domínio trava no controlador)", nil
	}
	var did []string
	for _, u := range users {
		if _, err := f.Run.Run(ctx, tool, "--user", u.name, "--reset"); err != nil {
			return "", fmt.Errorf("destravar %s: %w", u.name, err)
		}
		did = append(did, fmt.Sprintf("%s (%s)", u.name, plural(u.fails, "senha errada", "senhas erradas")))
	}
	return "contagem zerada: " + joinSome(did, 10), nil
}

type failedUser struct {
	name  string
	fails int
}

var accountName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@\\-]{0,63}\$?$`)

// failedLogins lê o faillock: o nome da conta com dois-pontos, o cabeçalho e uma linha por senha errada; o V no fim diz que ela conta.
func failedLogins(text string) (out []failedUser) {
	i := -1
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutSuffix(line, ":"); ok && accountName.MatchString(name) {
			out = append(out, failedUser{name: name})
			i = len(out) - 1
			continue
		}
		if i >= 0 && strings.HasSuffix(line, " V") {
			out[i].fails++
		}
	}
	return slices.DeleteFunc(out, func(u failedUser) bool { return u.fails == 0 })
}

// desk é uma peça da área de trabalho que se reinicia sem fechar os programas da pessoa: quem cuida da sessão a sobe de novo.
type desk struct {
	process string // o nome no /proc/<pid>/comm, que corta em 15
	label   string
	signal  string
	// x11: só no X11. No Wayland, as janelas de todos os programas são deste processo: reiniciá-lo encerraria a sessão.
	x11 bool
}

// desks: a barra e os ícones de cada ambiente. KILL, porque a peça travada não atende a pedido. O GNOME é a exceção: a barra que termina com
// falha faz a sessão mostrar a tela "Algo deu errado", que cobre tudo e só deixa sair da conta. KILL conta como falha, e com TERM a barra
// pode abortar ao fechar (as extensões do Zorin). HUP a encerra na hora, travada ou não, e conta como fim normal: a sessão abre outra.
var desks = []desk{
	{"plasmashell", "a barra do KDE", "KILL", false},
	{gnomeShell, "a barra do GNOME", "HUP", true},
	{"cinnamon", "a barra do Cinnamon", "KILL", true},
	{"nemo-desktop", "os ícones da área de trabalho", "KILL", false},
	{"xfce4-panel", "a barra do XFCE", "KILL", false},
	{"xfdesktop", "os ícones da área de trabalho", "KILL", false},
	{"mate-panel", "a barra do MATE", "KILL", false},
	{"budgie-panel", "a barra do Budgie", "KILL", false},
	{"lxqt-panel", "a barra do LXQt", "KILL", false},
}

const (
	gnomeShell = "gnome-shell"
	gnomeFail  = "gnome-session-f" // gnome-session-failed: a tela "Algo deu errado"
)

// deskWait: quanto a peça tem para voltar. deskStay: quanto ela fica de pé para contar como de volta. deskLook: de quanto em quanto se olha.
var deskWait, deskStay, deskLook = 15 * time.Second, 3 * time.Second, 500 * time.Millisecond

func (f *Fixer) deskLinux(ctx context.Context) (string, error) {
	s, err := f.session()
	if err != nil {
		return "", err
	}
	pgrep, pkill := f.first("/usr/bin/pgrep", "/bin/pgrep"), f.first("/usr/bin/pkill", "/bin/pkill")
	if pgrep == "" || pkill == "" {
		return "", errors.New("sem o pgrep e o pkill (procps)")
	}
	pids := func(name string) []string {
		out, _ := f.Run.Run(ctx, pgrep, "-u", s.UID, "-x", name) // sem nenhum, sai com erro
		return strings.Fields(string(out))
	}
	var did, stuck []string
	wayland := ""
	for _, d := range desks {
		before := pids(d.process)
		if len(before) == 0 {
			continue
		}
		if d.x11 && s.Wayland {
			wayland = d.label
			continue
		}
		if d.process == "cinnamon" {
			// O lançador vai antes: vendo o Cinnamon morrer, ele abriria o modo de emergência, com uma pergunta na tela.
			_, _ = f.Run.Run(ctx, pkill, "-KILL", "-u", s.UID, "-x", "cinnamon-launch")
		}
		_, _ = f.Run.Run(ctx, pkill, "-"+d.signal, "-u", s.UID, "-x", d.process)
		if d.process == "cinnamon" {
			f.startIn(ctx, s, "/usr/bin/cinnamon-launcher")
		}
		back := func() bool {
			var since time.Time // desde quando a nova está de pé
			var up []string
			for start := time.Now(); ; {
				now := pids(d.process)
				if len(now) == 0 || slices.ContainsFunc(now, func(p string) bool { return slices.Contains(before, p) }) {
					up = nil
				} else if !slices.Equal(now, up) {
					up, since = now, time.Now()
				}
				if up != nil && time.Since(since) >= deskStay {
					return true
				}
				if ctx.Err() != nil || up == nil && time.Since(start) >= deskWait || time.Since(start) >= 2*deskWait {
					return false
				}
				time.Sleep(deskLook)
			}
		}
		ok := back()
		if !ok && d.process != gnomeShell { // a do GNOME só a sessão abre: outra, por fora, tomaria o lugar da que ela está abrindo
			f.startIn(ctx, s, "/usr/bin/"+d.process)
			ok = back()
		}
		if d.process == gnomeShell && len(pids(gnomeFail)) > 0 {
			return strings.Join(did, "; "), fmt.Errorf("a barra do GNOME falhou ao voltar, e a tela mostra \"Algo deu errado\", que só deixa sair da conta. Avise %s: o que não foi salvo se perde. Depois, é entrar de novo", s.User)
		}
		if !ok {
			stuck = append(stuck, d.label)
			continue
		}
		did = append(did, d.label)
	}
	switch {
	case len(stuck) > 0:
		return strings.Join(did, "; "), fmt.Errorf("não voltou: %s. Peça para %s salvar o que está aberto, sair da sessão e entrar de novo", strings.Join(stuck, ", "), s.User)
	case len(did) > 0:
		return "reiniciado na sessão de " + s.User + ": " + strings.Join(did, ", "), nil
	case wayland != "":
		return "", fmt.Errorf("nesta sessão (Wayland), %s e as janelas dos programas são o mesmo processo: reiniciar fecharia tudo. Peça para %s salvar o que está aberto, sair da sessão e entrar de novo", wayland, s.User)
	}
	return "", errors.New("não reconheço o ambiente gráfico desta sessão")
}

// startIn abre um programa na sessão da pessoa, solto do agente: é o systemd dela que o guarda.
func (f *Fixer) startIn(ctx context.Context, s *askscreen.Session, program string) {
	run := f.first("/usr/bin/systemd-run")
	if run == "" {
		return
	}
	argv := []string{run, "--user", "--quiet", "--collect"}
	for _, e := range s.Env {
		argv = append(argv, "--setenv="+e)
	}
	name, args := s.Command(append(argv, program)...)
	_, _ = f.Run.Run(ctx, name, args...)
}
