package quickfix

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/protocol"
)

// As correções do macOS: só comandos do próprio sistema, por caminho absoluto. O código não depende do sistema em que
// compila, para ser testado em qualquer um.

type macSystem struct {
	users func(ctx context.Context) ([]protocol.LoggedUser, error)
}

// errNobody: o mesmo que dizem o Windows e o Linux.
var errNobody = errors.New("ninguém com a tela aberta neste computador")

const softwareUpdatePlist = "/Library/Preferences/com.apple.SoftwareUpdate"

func (m macSystem) fix(ctx context.Context, f *Fixer, id string) (string, error) {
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
		return f.cupsFix(ctx, func() error { return f.restartMac(ctx, "org.cups.cupsd", "cupsd") })
	case jobs.QuickFixClock:
		if err := f.restartMac(ctx, "com.apple.timed", "timed"); err != nil {
			return "", err
		}
		return "serviço de hora reiniciado: o relógio sincroniza em instantes", nil
	case jobs.QuickFixLock:
		return m.lock(ctx, f)
	case jobs.QuickFixMacSound:
		if err := f.restartMac(ctx, "com.apple.audio.coreaudiod", "coreaudiod"); err != nil {
			return "", err
		}
		return "serviço de som reiniciado", nil
	case jobs.QuickFixMacBluetooth:
		if err := f.restartMac(ctx, "com.apple.bluetoothd", "bluetoothd"); err != nil {
			return "", err
		}
		return "serviço de Bluetooth reiniciado", nil
	case jobs.QuickFixMacDesk:
		return m.desk(ctx, f)
	case jobs.QuickFixMacUpdate:
		return f.macUpdateFix(ctx)
	case jobs.QuickFixMacAuto:
		return f.macAutoFix(ctx)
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

// macWait: quanto um processo do sistema tem para voltar, e a tela para bloquear (a conferência é a cada décimo disso).
var macWait = 10 * time.Second

// restartMac reinicia um serviço do sistema. Desde o macOS 14.4, com a proteção de integridade ligada, o kickstart é recusado
// para parte dos serviços da Apple; aí o processo é encerrado, e o launchd o sobe de novo. Parado, não há o que reiniciar: o
// macOS sobe sob demanda.
func (f *Fixer) restartMac(ctx context.Context, service, process string) error {
	_, kick := f.Run.Run(ctx, "/bin/launchctl", "kickstart", "-k", "system/"+service)
	if kick == nil {
		return nil
	}
	if _, err := f.Run.Run(ctx, "/usr/bin/killall", process); err != nil && !strings.Contains(err.Error(), "No matching processes") {
		return fmt.Errorf("reiniciar o %s: %w (e antes: %w)", process, err, kick)
	}
	return nil
}

// pid: o número do processo com este nome; vazio se não há nenhum.
func (f *Fixer) pid(ctx context.Context, process string) string {
	out, _ := f.Run.Run(ctx, "/usr/bin/pgrep", "-x", process) // sai com 1 quando não acha
	return strings.TrimSpace(string(out))
}

// deskParts: o que forma a mesa de trabalho, e o serviço de cada um na sessão. must: sempre está de pé.
var deskParts = []struct {
	process, service string
	must             bool
}{{"Dock", "com.apple.Dock.agent", true}, {"Finder", "com.apple.Finder", true}, {"SystemUIServer", "com.apple.systemuiserver.agent", false}, {"ControlCenter", "com.apple.controlcenter", false}}

// desk reinicia o Finder, o Dock e a barra de menus de quem está usando, e confere que voltaram. Nenhum deles guarda trabalho
// de ninguém: o que não sai com educação, ou não volta sozinho, o launchd recomeça à força.
func (m macSystem) desk(ctx context.Context, f *Fixer) (string, error) {
	s, ok, err := m.front(ctx, f)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errNobody
	}
	before := map[string]string{}
	for _, p := range deskParts {
		if before[p.process] = f.pid(ctx, p.process); before[p.process] == "" {
			continue
		}
		if _, err := f.Run.Run(ctx, "/usr/bin/killall", "-u", s.Account, p.process); err != nil && !strings.Contains(err.Error(), "No matching processes") {
			return "", fmt.Errorf("reiniciar o %s: %w", p.process, err)
		}
	}
	for _, p := range deskParts {
		if !p.must {
			continue
		}
		back := func() bool { now := f.pid(ctx, p.process); return now != "" && now != before[p.process] }
		if waitFor(ctx, back) {
			continue
		}
		_, kick := f.Run.Run(ctx, "/bin/launchctl", "kickstart", "-k", "gui/"+s.UID+"/"+p.service)
		if !waitFor(ctx, back) {
			return "", errors.Join(fmt.Errorf("o %s não reiniciou (antes %q, agora %q): peça à pessoa para sair e entrar de novo", p.process, before[p.process], f.pid(ctx, p.process)), kick)
		}
	}
	return "Finder, Dock e barra de menus reiniciados na sessão de " + s.Account, nil
}

// front: a sessão que está na tela.
func (m macSystem) front(ctx context.Context, f *Fixer) (macsession.Session, bool, error) {
	list, err := (macsession.Mac{Run: f.Run, Users: m.users}).Sessions(ctx)
	if err != nil {
		return macsession.Session{}, false, fmt.Errorf("ver quem está na tela: %w", err)
	}
	if len(list) == 0 || !list[0].Active {
		return macsession.Session{}, false, nil
	}
	return list[0], true, nil
}

// lock bloqueia a tela de quem está usando e confere que bloqueou.
func (m macSystem) lock(ctx context.Context, f *Fixer) (string, error) {
	s, ok, err := m.front(ctx, f)
	switch {
	case err != nil:
		return "", err
	case !ok:
		return "", errNobody
	}
	mac := macsession.Mac{Run: f.Run, Users: m.users}
	if on, err := mac.Locked(ctx); err == nil && on {
		return "a tela já estava bloqueada", nil
	}
	if err := mac.Lock(ctx, s); err != nil {
		return "", fmt.Errorf("bloquear a tela de %s: %w", s.Account, err)
	}
	if !waitFor(ctx, func() bool { on, err := mac.Locked(ctx); return err == nil && on }) {
		return "", errors.New("o macOS aceitou o pedido, e a tela não bloqueou")
	}
	return "tela bloqueada na sessão de " + s.Account, nil
}

func waitFor(ctx context.Context, done func() bool) bool {
	for range 10 {
		if done() {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(macWait / 10):
		}
	}
	return done()
}

var updateLabel = regexp.MustCompile(`(?m)^\s*\* Label: `)

// macUpdateFix reinicia o serviço da Atualização de Software e procura de novo.
func (f *Fixer) macUpdateFix(ctx context.Context) (string, error) {
	if err := f.restartMac(ctx, "com.apple.softwareupdated", "softwareupdated"); err != nil {
		return "", err
	}
	slow := f.Slow
	if slow == nil {
		slow = f.Run
	}
	out, err := slow.Run(ctx, "/usr/sbin/softwareupdate", "--list")
	if err != nil {
		return "", fmt.Errorf("o serviço reiniciou, e a busca continua falhando: %w", err)
	}
	return "serviço reiniciado; a busca respondeu: " + plural(len(updateLabel.FindAll(out, -1)), "atualização disponível", "atualizações disponíveis"), nil
}

// macAutoFix liga a busca automática e a instalação do que é só proteção. Baixar e instalar versões novas ficam como estão:
// isso é da aprovação em Patch.
func (f *Fixer) macAutoFix(ctx context.Context) (string, error) {
	for _, k := range []string{"AutomaticCheckEnabled", "ConfigDataInstall", "CriticalUpdateInstall"} {
		if _, err := f.Run.Run(ctx, "/usr/bin/defaults", "write", softwareUpdatePlist, k, "-bool", "true"); err != nil {
			return "", fmt.Errorf("ligar %s: %w", k, err)
		}
		if out, err := f.Run.Run(ctx, "/usr/bin/defaults", "read", softwareUpdatePlist, k); err != nil || strings.TrimSpace(string(out)) != "1" {
			return "", fmt.Errorf("%s não ficou ligado (um perfil de configuração pode mandar nesta preferência)", k)
		}
	}
	return "busca automática, Proteções Rápidas e arquivos de segurança ligados", nil
}
