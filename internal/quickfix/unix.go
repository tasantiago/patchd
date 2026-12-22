package quickfix

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// As correções do Linux e do macOS: só comandos do próprio sistema, por caminho absoluto. O
// código não depende do sistema em que compila, para ser testado em qualquer um.

type linuxSystem struct{}

func (linuxSystem) fix(ctx context.Context, f *Fixer, id string) (string, error) {
	ctl := f.first("/usr/bin/systemctl", "/bin/systemctl")
	switch id {
	case jobs.QuickFixDNS:
		if r := f.first("/usr/bin/resolvectl"); r != "" {
			if _, err := f.Run.Run(ctx, r, "flush-caches"); err == nil {
				return "cache do systemd-resolved limpo", nil
			}
		}
		for _, unit := range []string{"nscd.service", "dnsmasq.service"} {
			if ctl != "" && f.active(ctx, ctl, unit) {
				if _, err := f.Run.Run(ctx, ctl, "restart", unit); err != nil {
					return "", err
				}
				return unit + " reiniciado (cache limpo)", nil
			}
		}
		return "esta máquina não guarda cache de DNS: nada a limpar", nil
	case jobs.QuickFixPrint:
		return f.cupsFix(ctx, func() error {
			if ctl == "" {
				return errors.New("sem systemctl")
			}
			_, err := f.Run.Run(ctx, ctl, "restart", "cups.service")
			return err
		})
	case jobs.QuickFixClock:
		if c := f.first("/usr/bin/chronyc"); c != "" {
			if out, err := f.Run.Run(ctx, c, "-a", "makestep"); err == nil {
				return "relógio acertado pelo chrony (" + oneLine(out) + ")", nil
			}
		}
		for _, unit := range []string{"systemd-timesyncd.service", "chronyd.service", "chrony.service", "ntpd.service"} {
			if ctl != "" && f.enabled(ctx, ctl, unit) {
				if _, err := f.Run.Run(ctx, ctl, "restart", unit); err != nil {
					return "", err
				}
				return unit + " reiniciado: o relógio sincroniza em instantes", nil
			}
		}
		return "", errors.New("nenhum serviço de hora configurado (chrony, systemd-timesyncd ou ntpd)")
	case jobs.QuickFixLock:
		return f.lockLinux(ctx)
	case jobs.QuickFixServices:
		if ctl == "" {
			return "", errors.New("sem systemctl")
		}
		return startStopped(linuxEssential, func(unit string) (bool, error) {
			if !f.enabled(ctx, ctl, unit) || f.active(ctx, ctl, unit) {
				return false, nil
			}
			_, _ = f.Run.Run(ctx, ctl, "reset-failed", unit)
			if _, err := f.Run.Run(ctx, ctl, "start", unit); err != nil {
				return false, err
			}
			if !f.active(ctx, ctl, unit) {
				return false, errors.New("iniciou e parou de novo")
			}
			return true, nil
		})
	}
	return "", ErrNotHere
}

// linuxEssential: os serviços que o atendimento espera de pé; só os que a máquina tem habilitados.
var linuxEssential = []string{"NetworkManager.service", "systemd-networkd.service", "systemd-resolved.service", "systemd-timesyncd.service",
	"chronyd.service", "chrony.service", "cups.service", "firewalld.service", "ufw.service", "sssd.service", "winbind.service", "rsyslog.service"}

func (f *Fixer) active(ctx context.Context, ctl, unit string) bool {
	out, _ := f.Run.Run(ctx, ctl, "is-active", unit) // sai com código quando não está
	return strings.TrimSpace(string(out)) == "active"
}

func (f *Fixer) enabled(ctx context.Context, ctl, unit string) bool {
	out, _ := f.Run.Run(ctx, ctl, "is-enabled", unit)
	return strings.TrimSpace(string(out)) == "enabled"
}

// startStopped tenta cada serviço da lista fechada. Um que não sobe não impede os outros, mas
// a correção volta como falha.
func startStopped(names []string, start func(name string) (started bool, err error)) (string, error) {
	var ok, bad []string
	for _, n := range names {
		started, err := start(n)
		switch {
		case err != nil:
			bad = append(bad, fmt.Sprintf("%s: %v", n, err))
		case started:
			ok = append(ok, strings.TrimSuffix(n, ".service"))
		}
	}
	detail := "nenhum serviço essencial estava parado"
	if len(ok) > 0 {
		detail = plural(len(ok), "serviço iniciado", "serviços iniciados") + ": " + strings.Join(ok, ", ")
	}
	if len(bad) > 0 {
		if len(ok) == 0 {
			detail = ""
		}
		return detail, fmt.Errorf("não iniciou: %s", strings.Join(bad, "; "))
	}
	return detail, nil
}

type macSystem struct{}

func (macSystem) fix(ctx context.Context, f *Fixer, id string) (string, error) {
	kick := func(service string) error {
		_, err := f.Run.Run(ctx, "/bin/launchctl", "kickstart", "-k", "system/"+service)
		return err
	}
	switch id {
	case jobs.QuickFixDNS:
		if _, err := f.Run.Run(ctx, "/usr/bin/dscacheutil", "-flushcache"); err != nil {
			return "", err
		}
		if _, err := f.Run.Run(ctx, "/usr/bin/killall", "-HUP", "mDNSResponder"); err != nil {
			return "", err
		}
		return "cache de DNS limpo", nil
	case jobs.QuickFixPrint:
		return f.cupsFix(ctx, func() error { return kick("org.cups.cupsd") })
	case jobs.QuickFixClock:
		if err := kick("com.apple.timed"); err != nil {
			return "", err
		}
		return "serviço de hora reiniciado: o relógio sincroniza em instantes", nil
	case jobs.SecurityFixFirewall:
		if _, err := f.Run.Run(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--setglobalstate", "on"); err != nil {
			return "", err
		}
		return "firewall do macOS ligado", nil
	case jobs.SecurityFixGuest:
		if _, err := f.Run.Run(ctx, "/usr/sbin/sysadminctl", "-guestAccount", "off"); err != nil {
			return "", err
		}
		return "conta convidado desativada", nil
	case jobs.SecurityFixLogon:
		if _, err := f.Run.Run(ctx, "/usr/sbin/sysadminctl", "-autologin", "off"); err != nil {
			return "", err
		}
		return "logon automático desligado; troque a senha dessa conta", nil
	}
	return "", ErrNotHere
}

// cupsFix: esvazia a fila, reinicia o CUPS e religa as impressoras que ele tinha desativado.
func (f *Fixer) cupsFix(ctx context.Context, restart func() error) (string, error) {
	lpstat, cancel := f.first("/usr/bin/lpstat"), f.first("/usr/bin/cancel")
	if lpstat == "" || cancel == "" {
		return "", errors.New("esta máquina não tem o CUPS (o serviço de impressão)")
	}
	queued := func() int {
		out, _ := f.Run.Run(ctx, lpstat, "-o")
		return len(strings.Fields(strings.ReplaceAll(firstColumn(string(out)), "\n", " ")))
	}
	before := queued()
	if before > 0 {
		if _, err := f.Run.Run(ctx, cancel, "-a", "-x"); err != nil {
			if _, err := f.Run.Run(ctx, cancel, "-a"); err != nil {
				return "", fmt.Errorf("esvaziar a fila: %w", err)
			}
		}
	}
	if err := restart(); err != nil {
		return "", fmt.Errorf("reiniciar a impressão: %w", err)
	}
	var on []string
	out, _ := f.Run.Run(ctx, lpstat, "-p")
	if enable := f.first("/usr/sbin/cupsenable", "/usr/bin/cupsenable"); enable != "" {
		for _, name := range disabledPrinters(string(out)) {
			if _, err := f.Run.Run(ctx, enable, "--", name); err == nil {
				on = append(on, name)
			}
		}
	}
	detail := "serviço de impressão reiniciado; "
	if left := queued(); left > 0 {
		return "", fmt.Errorf("a fila ainda tem %s", plural(left, "trabalho", "trabalhos"))
	}
	detail += "fila vazia"
	if before > 0 {
		detail += " (" + plural(before, "trabalho descartado", "trabalhos descartados") + ")"
	}
	if len(on) > 0 {
		detail += "; religada(s): " + strings.Join(on, ", ")
	}
	return detail, nil
}

// firstColumn: a primeira palavra de cada linha.
func firstColumn(text string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if fs := strings.Fields(l); len(fs) > 0 {
			out = append(out, fs[0])
		}
	}
	return strings.Join(out, "\n")
}

// disabledPrinters: "printer NOME disabled since ..." (lpstat -p com LC_ALL=C). O nome vai
// como argumento: só o que o CUPS aceita num nome.
func disabledPrinters(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		fs := strings.Fields(l)
		if len(fs) >= 3 && fs[0] == "printer" && fs[2] == "disabled" && !strings.HasPrefix(fs[1], "-") {
			out = append(out, fs[1])
		}
	}
	return out
}

// lockWait: quanto o ambiente gráfico tem para bloquear (a conferência é a cada quarto disso).
var lockWait = 4 * time.Second

// lockLinux pede ao logind que bloqueie as sessões gráficas e confere uma a uma: o ambiente que não
// tem protetor de tela ignora o pedido, e aí não se diz que bloqueou.
func (f *Fixer) lockLinux(ctx context.Context) (string, error) {
	ctl := f.first("/usr/bin/loginctl", "/bin/loginctl")
	if ctl == "" {
		return "", errors.New("sem loginctl")
	}
	out, err := f.Run.Run(ctx, ctl, "list-sessions", "--no-legend")
	if err != nil {
		return "", fmt.Errorf("o serviço de sessões do sistema (logind) não respondeu: %w", err)
	}
	prop := func(id, name string) string {
		b, _ := f.Run.Run(ctx, ctl, "show-session", id, "--value", "-p", name)
		return strings.TrimSpace(string(b))
	}
	var ids []string
	for line := range strings.Lines(string(out)) {
		c := strings.Fields(line)
		if len(c) == 0 || !sessionID.MatchString(c[0]) {
			continue
		}
		if t := prop(c[0], "Type"); (t == "x11" || t == "wayland" || t == "mir") && prop(c[0], "Class") == "user" {
			ids = append(ids, c[0])
		}
	}
	if len(ids) == 0 {
		return "", errors.New("ninguém com a tela aberta neste computador")
	}
	for _, id := range ids {
		if _, err := f.Run.Run(ctx, ctl, "lock-session", id); err != nil {
			return "", err
		}
	}
	for try := 0; ; try++ {
		ids = slices.DeleteFunc(ids, func(id string) bool { return prop(id, "LockedHint") == "yes" })
		if len(ids) == 0 {
			return "tela bloqueada", nil
		}
		if try == 4 {
			return "", errors.New("o ambiente gráfico não atendeu ao pedido de bloqueio (sem protetor de tela?)")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(lockWait / 4):
		}
	}
}

var sessionID = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)
