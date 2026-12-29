package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/version"
)

const (
	// installLockFile fica na pasta de dados e serializa install e enroll.
	installLockFile = "install.lock"
	installLockPoll = 500 * time.Millisecond
)

// installLockWait: quanto um install (ou enroll) espera outro que esteja em andamento,
// por exemplo o script de inicialização da GPO e um job do ITOM no mesmo boot.
var installLockWait = 5 * time.Minute

// serviceState é a situação do serviço instalado em relação ao que este install instalaria.
type serviceState int

const (
	serviceMissing  serviceState = iota // não instalado
	serviceCurrent                      // mesmo executável e mesmas opções
	serviceOtherExe                     // as mesmas opções, com outro executável
	serviceOutdated                     // outras opções
)

// installedAs: a situação do serviço que já existe.
func installedAs(sameExe, sameOptions bool) serviceState {
	switch {
	case !sameOptions:
		return serviceOutdated
	case !sameExe:
		return serviceOtherExe
	}
	return serviceCurrent
}

// runInstall é a instalação para a frota: um comando só, que registra a máquina (se ainda
// não estiver registrada) e instala ou atualiza o serviço. É repetível: rodar de novo com
// o mesmo executável e as mesmas opções não muda nada. É isso que permite colocá-lo num
// script de inicialização da GPO, que roda a cada boot, ou num job do ITOM que pode ser
// disparado de novo.
func runInstall(args []string, look config.Lookup, stdout, stderr io.Writer, agentVersion string) int {
	cfg, err := loadAgentConfig(args, look, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var usageErr *config.UsageError
	if errors.As(err, &usageErr) {
		return exitConfig
	}
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if !requireAdmin(stderr) {
		return exitRuntime
	}
	// O -ca-file vai para a linha de comando do serviço: um arquivo ruim é recusado aqui, e
	// não depois, quando o serviço não conseguiria subir (Aula 9.2).
	if _, _, err := agentTransport(cfg.CAFile); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitConfig
	}
	if why, refuse := containerCheck(allowContainer(look)); refuse {
		fmt.Fprintf(stderr, "patchd-agent: não instalo dentro de container (%s)\n", why)
		return exitConfig
	}
	// A reinstalação apaga o executável instalado; rodando dele mesmo, o install apagaria
	// o arquivo de onde precisa copiar.
	if runningInstalledCopy() {
		fmt.Fprintf(stderr, "patchd-agent: rode o install a partir do executável distribuído (pacote, compartilhamento), não do instalado em %s\n", installedPath())
		return exitConfig
	}

	// A pasta é protegida antes de qualquer coisa ser gravada nela (trava e credencial).
	if err := protectDataDir(cfg.DataDir, func(n string) { fmt.Fprintln(stdout, "pasta de dados: "+n) }); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: proteger %s: %v\n", cfg.DataDir, err)
		return exitRuntime
	}
	unlock, err := lockDataDir(cfg.DataDir, installLockWait, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitRuntime
	}
	defer unlock()

	// O serviço é conferido antes do registro: um sistema em que o serviço não pode ser
	// instalado (sem systemd, por exemplo) falha aqui, sem gastar um uso do token.
	svcArgs := serviceArgs(args)
	if cfg.ImageInstall && !cfg.OfflineInstall {
		fmt.Fprintln(stderr, "-image exige -offline")
		return exitConfig
	}
	if cfg.OfflineInstall {
		var err error
		svcArgs, err = prepareOfflineInstall(cfg, args, look)
		if err != nil {
			fmt.Fprintln(stderr, "patchd-agent:", err)
			return exitConfig
		}
	}
	newCA := false
	if !cfg.OfflineInstall { // o -offline guarda a CA dele
		if svcArgs, newCA, err = pinCA(&cfg, svcArgs); err != nil {
			fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
			return exitConfig
		}
	}
	state, err := installedState(cfg, svcArgs)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: conferir o serviço instalado: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stdout, "patchd-agent %s\n", agentVersion)
	if state == serviceOtherExe {
		// O agente se atualiza sozinho: o arquivo da GPO, ou o do pen drive, fica para trás. Sem isto, cada partida voltaria à versão antiga.
		if v := installedVersion(); newerVersion(v, agentVersion) {
			fmt.Fprintf(stdout, "serviço: a versão instalada (%s) é mais nova que a deste arquivo, e fica\n", v)
			state = serviceCurrent
		} else {
			state = serviceOutdated
		}
	}
	if newCA && state == serviceCurrent {
		state = serviceOutdated // o serviço só lê a CA ao subir
	}
	waited := waitingToEnroll(cfg.DataDir)
	if cfg.OfflineInstall {
		fmt.Fprintln(stdout, "instalação offline: registro adiado até o servidor ficar acessível; imagem exige activate após Sysprep")
	} else if _, code := ensureEnrolled(cfg, look, stdout, stderr, agentVersion); code != exitOK {
		return code
	} else if waited && !waitingToEnroll(cfg.DataDir) && state == serviceCurrent {
		state = serviceOutdated // o serviço dormia à espera do registro, que acaba de ser feito
	}

	switch state {
	case serviceMissing:
		return serviceInstall(svcArgs, look, stdout, stderr)
	case serviceCurrent:
		if err := serviceStart(); err != nil {
			fmt.Fprintf(stderr, "patchd-agent: iniciar o serviço: %v\n", err)
			return exitRuntime
		}
		fmt.Fprintln(stdout, "serviço: já instalado com este executável e estas opções; em execução")
		return exitOK
	default:
		fmt.Fprintln(stdout, "serviço: executável ou opções diferentes; reinstalando (a credencial fica)")
		if code := serviceUninstall(io.Discard, stderr); code != exitOK {
			return code
		}
		return serviceInstall(svcArgs, look, stdout, stderr)
	}
}

// ensureEnrolled garante a credencial. Se a máquina já está registrada no mesmo servidor,
// não registra de novo e nem precisa do token: o boot seguinte, que roda o mesmo script,
// não pode virar outro registro (e outro alerta de "reenrollment" no servidor).
func ensureEnrolled(cfg agentConfig, look config.Lookup, stdout, stderr io.Writer, agentVersion string) (credential.Credential, int) {
	c, damaged, err := credential.Recover(cfg.DataDir)
	if damaged {
		fmt.Fprintf(stdout, "registro: a credencial estava estragada (agora %s); registrando de novo\n", credential.DamagedFile)
	}
	switch {
	case err == nil:
		if cfg.ServerURL != "" && !c.Matches(cfg.ServerURL) {
			fmt.Fprintf(stderr, "patchd-agent: esta máquina já está registrada em outro servidor (%s); "+
				"para trocar, remova %s e rode de novo\n", c.ServerURL, credential.Path(cfg.DataDir))
			return c, exitConfig
		}
		fmt.Fprintf(stdout, "registro: já registrada como %s\n", c.MachineID)
		return c, exitOK
	case !errors.Is(err, credential.ErrNotEnrolled):
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return c, exitRuntime
	}

	if cfg.ServerURL == "" {
		fmt.Fprintln(stderr, "patchd-agent: máquina não registrada: informe o servidor (-server ou PATCHD_SERVER_URL)")
		return c, exitConfig
	}
	token, err := enrollToken(cfg.EnrollTokenFile, look)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: máquina não registrada: %v\n", err)
		return c, exitConfig
	}
	if err := setEnrollCA(cfg.CAFile); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return c, exitConfig
	}
	setEnrollRelay(cfg.Relay)
	c, err = enrollMachine(cfg.ServerURL, cfg.DataDir, token, agentVersion, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		if why := waitText(err); cfg.WaitEnroll && why != "" {
			if err := saveOffline(cfg.DataDir, offlineEnrollment{ServerURL: cfg.ServerURL, Token: token, CAFile: cfg.CAFile, Relay: cfg.Relay}); err != nil {
				fmt.Fprintf(stderr, "patchd-agent: guardar o registro para depois: %v\n", err)
				return c, exitRuntime
			}
			fmt.Fprintln(stdout, waitLine+why)
			return c, exitOK
		}
		return c, exitRuntime
	}
	if err := os.Remove(filepath.Join(cfg.DataDir, offlineFile)); err != nil && !errors.Is(err, os.ErrNotExist) { // o que esperava já entrou
		fmt.Fprintf(stderr, "patchd-agent: aviso: %v\n", err)
	}
	fmt.Fprintf(stdout, "registro: máquina registrada como %s\n", c.MachineID)
	return c, exitOK
}

// waitLine começa a linha que diz que o registro ficou para depois. O instalador do Linux a procura no registro da instalação (internal/api).
const waitLine = "registro: aguardando. "

// waitText diz por que o registro ficou para depois, e o que falta. Vazio: esperar não resolve (a CA errada, o relógio, o disco).
func waitText(err error) string {
	switch {
	case errors.As(err, new(*refusedError)):
		return "O servidor recusou o token deste instalador: ele venceu, foi revogado ou acabou. Renove o token no painel, em Configuração › Agente, " +
			"e este computador entra sozinho em até 5 minutos. O revogado não volta: rode aqui o instalador de um token novo."
	case errors.As(err, new(*unreachableError)):
		return "O servidor não respondeu agora. Este computador se registra sozinho quando alcançar o servidor, se o token ainda valer."
	}
	return ""
}

// lockDataDir obtém a trava de instalação na pasta de dados, esperando até wait se outro
// install ou enroll estiver em andamento.
func lockDataDir(dataDir string, wait time.Duration, stderr io.Writer) (func(), error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("pasta de dados: %w", err)
	}
	path := filepath.Join(dataDir, installLockFile)
	deadline := time.Now().Add(wait)
	warned := false
	for {
		unlock, err := platform.TryLock(path)
		if !errors.Is(err, platform.ErrLocked) {
			return unlock, err
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("outra instalação ou registro continua em andamento depois de %s (%s)", wait, path)
		}
		if !warned {
			fmt.Fprintln(stderr, "patchd-agent: outra instalação ou registro em andamento; aguardando")
			warned = true
		}
		time.Sleep(installLockPoll)
	}
}

// serviceArgs tira das opções do install as que só servem ao registro: o servidor vem da
// credencial, e o caminho do token não tem o que fazer na linha de comando do serviço.
// O que sobra vira a linha de comando do serviço, exatamente como no "service install".
func serviceArgs(args []string) []string {
	out := []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if strings.HasPrefix(a, "-") && (name == "offline" || name == "image" || name == identity.WaitEnrollFlag) {
			continue
		}
		// -relay fica no estado (o servidor manda o dele no check-in), não na linha do serviço.
		if strings.HasPrefix(a, "-") && (name == "server" || name == "enroll-token-file" || name == "relay") {
			if !hasValue {
				i++ // o valor vem no argumento seguinte
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

// runningInstalledCopy diz se este processo é o próprio executável instalado do serviço.
func runningInstalledCopy() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	a, err := os.Stat(self)
	if err != nil {
		return false
	}
	b, err := os.Stat(installedPath())
	return err == nil && os.SameFile(a, b)
}

// sameExecutable diz se o arquivo em path é idêntico, byte a byte, ao executável que está
// rodando. Arquivo ausente: false.
func sameExecutable(path string) (bool, error) {
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return false, err
	}
	installed, err := fileSHA256(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	running, err := fileSHA256(self)
	if err != nil {
		return false, err
	}
	return installed == running, nil
}

func fileSHA256(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// installedVersion pergunta a versão ao executável instalado. Vazia: não se sabe.
func installedVersion() string {
	out, err := platform.ExecRunner{Timeout: 20 * time.Second}.Run(context.Background(), installedPath(), "-version")
	f := strings.Fields(string(out)) // "patchd-agent v0.90.0 (commit ...)"
	if err != nil || len(f) < 2 || f[0] != "patchd-agent" {
		return ""
	}
	return f[1]
}

// newerVersion: a é uma versão publicada mais nova que b. A de desenvolvimento não se compara.
func newerVersion(a, b string) bool {
	c, err := version.CompareSemver(a, b)
	return err == nil && c > 0
}
