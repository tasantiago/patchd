package quickfix

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// As correções do Windows. O gerenciador de serviços é uma interface: a lógica (a ordem, o que
// fazer quando algo não para ou não sobe) é testada em qualquer sistema.

// services é o que as correções pedem ao gerenciador de serviços do Windows.
type services interface {
	// Status: o serviço existe? está rodando? inicia sozinho?
	Status(name string) (exists, running, auto bool, err error)
	// Stop para o serviço e os que dependem dele, e espera; devolve os que estavam rodando, na
	// ordem de religar (o serviço primeiro).
	Stop(ctx context.Context, name string) (stopped []string, err error)
	Start(ctx context.Context, name string) error
}

// winReg é o que as correções de segurança pedem ao Registro (HKLM). Só valores fixos daqui.
type winReg interface {
	Dword(key, name string) (value uint64, ok bool)
	SetDword(key, name string, value uint32) error
	SetString(key, name, value string) error
	Delete(key, name string) error // o que não existe não é erro
}

type windowsSystem struct {
	root     string // C:\Windows
	spool    string // a pasta da fila de impressão
	services services
	sleep    func(time.Duration)
	reg      winReg
	// guestOff desativa a conta convidado (pelo RID 501: o nome muda com o idioma).
	guestOff func() error
	lock     func(ctx context.Context) (int, error) // bloqueia as sessões ativas; quantas
	holders  func(path string) []string             // quem tem o arquivo aberto; nil: não se sabe
}

const (
	keyWinlogon = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`
	keyRDP      = `SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp`
	keyRDPGPO   = `SOFTWARE\Policies\Microsoft\Windows NT\Terminal Services`
	keyWDigest  = `SYSTEM\CurrentControlSet\Control\SecurityProviders\WDigest`
	keyUAC      = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`
	keySMB      = `SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters`
	keyFWGPO    = `SOFTWARE\Policies\Microsoft\WindowsFirewall\`
)

// security faz as correções de segurança.
func (w windowsSystem) security(ctx context.Context, f *Fixer, id string) (string, error) {
	switch id {
	case jobs.SecurityFixFirewall:
		// A política de grupo vence: ligar por baixo dela não mudaria nada.
		for _, p := range []string{"DomainProfile", "StandardProfile", "PrivateProfile", "PublicProfile"} {
			if v, ok := w.reg.Dword(keyFWGPO+p, "EnableFirewall"); ok && v == 0 {
				return "", fmt.Errorf("uma política de grupo mantém o firewall desligado (%s): mude na GPO", p)
			}
		}
		if _, err := f.Run.Run(ctx, w.exe("netsh.exe"), "advfirewall", "set", "allprofiles", "state", "on"); err != nil {
			return "", fmt.Errorf("ligar o firewall (o serviço dele está desativado?): %w", err)
		}
		return "firewall ligado nas três redes", nil
	case jobs.SecurityFixLogon:
		if err := w.reg.SetString(keyWinlogon, "AutoAdminLogon", "0"); err != nil {
			return "", err
		}
		if err := w.reg.Delete(keyWinlogon, "DefaultPassword"); err != nil {
			return "", fmt.Errorf("o logon automático foi desligado, mas a senha gravada não saiu: %w", err)
		}
		return "logon automático desligado e senha em texto apagada do Registro; troque a senha dessa conta", nil
	case jobs.SecurityFixGuest:
		if err := w.guestOff(); err != nil {
			return "", err
		}
		return "conta convidado desativada", nil
	case jobs.SecurityFixNLA:
		if v, ok := w.reg.Dword(keyRDPGPO, "UserAuthentication"); ok && v == 0 {
			return "", errors.New("uma política de grupo dispensa o NLA: mude na GPO")
		}
		if err := w.reg.SetDword(keyRDP, "UserAuthentication", 1); err != nil {
			return "", err
		}
		return "a Área de Trabalho Remota passou a exigir o login antes da sessão", nil
	case jobs.SecurityFixWDigest:
		if err := w.reg.SetDword(keyWDigest, "UseLogonCredential", 0); err != nil {
			return "", err
		}
		return "o WDigest não guarda mais a senha; vale a partir do próximo logon", nil
	case jobs.SecurityFixUAC:
		if err := w.reg.SetDword(keyUAC, "EnableLUA", 1); err != nil {
			return "", err
		}
		return "UAC ligado; vale depois de reiniciar", nil
	case jobs.SecurityFixSMB1:
		if err := w.reg.SetDword(keySMB, "SMB1", 0); err != nil {
			return "", err
		}
		// 3010: removido, falta reiniciar.
		run := f.Run
		if f.Slow != nil {
			run = f.Slow
		}
		_, err := run.Run(ctx, w.exe("Dism.exe"), "/Online", "/Disable-Feature", "/FeatureName:SMB1Protocol", "/NoRestart", "/Quiet")
		var code interface{ ExitCode() int }
		if err != nil && (!errors.As(err, &code) || code.ExitCode() != 3010) {
			return "", fmt.Errorf("o servidor SMBv1 foi desligado, mas o recurso não saiu: %w", err)
		}
		return "SMBv1 desligado e recurso removido; termina no próximo reinício", nil
	}
	return "", ErrNotHere
}

func (w windowsSystem) exe(name string) string { return filepath.Join(w.root, "System32", name) }

// windowsEssential: os serviços que o atendimento espera de pé. Só os que estão configurados
// para iniciar sozinhos: o que o administrador desligou fica desligado.
var windowsEssential = []string{"BFE", "mpssvc", "Dhcp", "Dnscache", "nsi", "NlaSvc", "LanmanWorkstation", "LanmanServer", "Netlogon",
	"EventLog", "ProfSvc", "Winmgmt", "W32Time", "Spooler", "AudioEndpointBuilder", "Audiosrv", "WlanSvc", "CryptSvc"}

func (w windowsSystem) fix(ctx context.Context, f *Fixer, id string) (string, error) {
	switch id {
	case jobs.QuickFixDNS:
		if _, err := f.Run.Run(ctx, w.exe("ipconfig.exe"), "/flushdns"); err != nil {
			return "", err
		}
		detail := "cache de DNS limpo"
		if _, err := f.Run.Run(ctx, w.exe("ipconfig.exe"), "/registerdns"); err == nil {
			detail += "; o nome da máquina foi registrado de novo no DNS"
		}
		return detail, nil
	case jobs.QuickFixPrint:
		return w.print(ctx)
	case jobs.QuickFixClock:
		return w.clock(ctx, f)
	case jobs.QuickFixPolicy:
		if _, err := f.Run.Run(ctx, w.exe("gpupdate.exe"), "/target:computer", "/force", "/wait:120"); err != nil {
			return "", fmt.Errorf("o gpupdate falhou (a máquina alcança o controlador de domínio?): %w", err)
		}
		return "políticas da máquina reaplicadas; as que dependem de reinício ou de novo logon esperam por ele", nil
	case jobs.QuickFixServices:
		return startStopped(windowsEssential, func(name string) (bool, error) {
			exists, running, auto, err := w.services.Status(name)
			if err != nil || !exists || running || !auto {
				return false, err
			}
			return true, w.services.Start(ctx, name)
		})
	case jobs.QuickFixWinUpdate:
		return w.windowsUpdate(ctx)
	case jobs.QuickFixLock:
		n, err := w.lock(ctx)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", errors.New("ninguém com a tela aberta neste computador")
		}
		return "tela bloqueada (" + plural(n, "sessão", "sessões") + ")", nil
	}
	return w.security(ctx, f, id)
}

// print: para o spooler, apaga os arquivos da fila (só os .spl e .shd da pasta dela) e inicia.
func (w windowsSystem) print(ctx context.Context) (detail string, err error) {
	stopped, err := w.services.Stop(ctx, "Spooler")
	if err != nil {
		return "", errors.Join(fmt.Errorf("parar a impressão: %w", err), w.restart(ctx, stopped))
	}
	n, left := 0, 0
	entries, err := os.ReadDir(w.spool)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", errors.Join(fmt.Errorf("ler a fila: %w", err), w.restart(ctx, orSelf(stopped, "Spooler")))
	}
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.Type().IsRegular() || ext != ".spl" && ext != ".shd" {
			continue
		}
		if err := os.Remove(filepath.Join(w.spool, e.Name())); err != nil {
			left++
		} else if ext == ".spl" {
			n++
		}
	}
	if err := w.restart(ctx, orSelf(stopped, "Spooler")); err != nil {
		return "", fmt.Errorf("a fila foi esvaziada, mas a impressão não voltou: %w", err)
	}
	if left > 0 {
		return "", fmt.Errorf("o serviço reiniciou, mas %s da fila não %s", plural(left, "arquivo", "arquivos"), map[bool]string{true: "saiu", false: "saíram"}[left == 1])
	}
	detail = "serviço de impressão reiniciado; fila vazia"
	if n > 0 {
		detail += " (" + plural(n, "trabalho descartado", "trabalhos descartados") + ")"
	}
	return detail, nil
}

func orSelf(l []string, name string) []string {
	if len(l) == 0 {
		return []string{name}
	}
	return l
}

func (w windowsSystem) restart(ctx context.Context, names []string) error {
	var errs []error
	for _, n := range names {
		if err := w.services.Start(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

func (w windowsSystem) clock(ctx context.Context, f *Fixer) (string, error) {
	exists, running, _, err := w.services.Status("W32Time")
	switch {
	case err != nil:
		return "", err
	case !exists:
		return "", errors.New("esta máquina não tem o serviço de hora (W32Time)")
	case !running:
		if err := w.services.Start(ctx, "W32Time"); err != nil {
			return "", fmt.Errorf("iniciar o serviço de hora: %w", err)
		}
	}
	// Logo depois de iniciar, o serviço ainda não tem a fonte: uma segunda tentativa resolve.
	for i := 0; ; i++ {
		_, err = f.Run.Run(ctx, w.exe("w32tm.exe"), "/resync", "/rediscover")
		if err == nil {
			return "relógio sincronizado", nil
		}
		if i == 1 {
			return "", fmt.Errorf("o w32tm não sincronizou (a fonte de hora responde?): %w", err)
		}
		w.sleep(5 * time.Second)
	}
}

// updateTries: um programa pode segurar a pasta por alguns segundos (o antivírus, o próprio Windows Update).
const updateTries = 8

// updateParts: o que importa dentro da pasta de trabalho: o banco das buscas e o que já foi baixado.
var updateParts = []string{"DataStore", "Download"}

// setAside leva a pasta para o lado. Presa por alguém, leva o que importa de dentro dela.
func setAside(dir, old string) error {
	err := os.Rename(dir, old)
	if err == nil {
		return nil
	}
	for _, p := range updateParts {
		from := filepath.Join(dir, p)
		if _, e := os.Lstat(from); errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e := os.MkdirAll(old, 0o700); e != nil {
			return errors.Join(err, e)
		}
		if e := os.Rename(from, filepath.Join(old, p)); e != nil {
			return errors.Join(err, e)
		}
	}
	return nil
}

// putBack devolve o que setAside levou pela metade.
func putBack(dir, old string) {
	for _, p := range updateParts {
		to := filepath.Join(dir, p)
		if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
			_ = os.Rename(filepath.Join(old, p), to)
		}
	}
}

// updateDatabase: o que fica aberto enquanto alguém usa a pasta de trabalho.
var updateDatabase = []string{"DataStore.edb", "DataStore.jfm", filepath.Join("Logs", "edb.log")}

// heldBy diz quem segura a pasta de trabalho: " por X, Y". Vazio: o Windows não disse.
func (w windowsSystem) heldBy(dir string) string {
	if w.holders == nil {
		return ""
	}
	var who []string
	for _, f := range updateDatabase {
		for _, n := range w.holders(filepath.Join(dir, "DataStore", f)) {
			if !slices.Contains(who, n) {
				who = append(who, n)
			}
		}
	}
	if len(who) == 0 {
		return ""
	}
	return " por " + strings.Join(who, ", ")
}

// windowsUpdate: a pasta de trabalho do Windows Update vai para o lado (SoftwareDistribution.
// patchd, que substitui a da vez anterior) e o serviço cria outra. Se algo não para, nada muda.
func (w windowsSystem) windowsUpdate(ctx context.Context) (string, error) {
	var stopped []string
	fail := func(what string, err error) (string, error) {
		return "", errors.Join(fmt.Errorf("%s: %w", what, err), w.restart(ctx, stopped))
	}
	names := []string{"wuauserv", "BITS"}
	for _, s := range names {
		exists, _, _, err := w.services.Status(s)
		if err != nil {
			return fail(s, err)
		}
		if !exists {
			continue
		}
		off, err := w.services.Stop(ctx, s)
		stopped = append(stopped, off...)
		if err != nil {
			return fail("parar o "+s+" (instalando agora?)", err)
		}
	}
	dir := filepath.Join(w.root, "SoftwareDistribution")
	old := dir + ".patchd"
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		if errors.Is(err, os.ErrNotExist) {
			if err := w.restart(ctx, stopped); err != nil {
				return "", err
			}
			return "a pasta de trabalho não existia; serviços religados", nil
		}
		return fail("a pasta de trabalho", errors.Join(err, errors.New("não é uma pasta comum")))
	}
	if err := os.RemoveAll(old); err != nil {
		return fail("tirar a pasta guardada da vez anterior", err)
	}
	var err error
	for range updateTries {
		if err = setAside(dir, old); err == nil {
			break
		}
		w.sleep(2 * time.Second)
		for _, s := range names { // o Windows religa o serviço sozinho quando algo pergunta por atualizações
			if _, running, _, e := w.services.Status(s); e == nil && running {
				_, _ = w.services.Stop(ctx, s)
			}
		}
	}
	if err != nil {
		putBack(dir, old)
		return fail("a pasta de trabalho do Windows Update está em uso"+w.heldBy(dir)+": reinicie o computador e tente de novo", err)
	}
	if err := w.restart(ctx, stopped); err != nil {
		return "", fmt.Errorf("a pasta foi trocada, mas um serviço não voltou: %w", err)
	}
	return "pasta de trabalho do Windows Update recriada (a anterior ficou em SoftwareDistribution.patchd); a próxima busca monta tudo de novo e demora mais", nil
}
