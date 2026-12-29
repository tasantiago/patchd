package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// O instalador do Windows (.msi, docs/instalar-no-windows.md) põe o agente no lugar, cria o serviço e o inicia: quem faz isso é o próprio Windows.
// O serviço, ao começar, lê o que o instalador deixou ao lado do programa (o servidor, a CA e o token), registra o computador e conta como foi a
// quem abriu o instalador com dois cliques.

// msiRun é o que o instalador disse ao iniciar o serviço. O Windows, quando liga, não diz nada.
type msiRun struct {
	Image bool                        // IMAGEM=1: o registro espera o activate
	Tell  func(text string, bad bool) // nil: ninguém olhando
}

// takeMSI guarda o que o instalador deixou na pasta do programa. setCA aponta o serviço para outra CA. Devolve o que contar depois da primeira
// tentativa de registro; nil: não há mais nada a contar.
func takeMSI(logger *slog.Logger, program string, cfg *agentConfig, by msiRun, setCA func(file string) error) func(error) {
	setup, err := winpkg.Take(program)
	if setup == nil && err == nil {
		return nil
	}
	// Quem abre o instalador por cima quer a Central de volta agora, e não amanhã (appguard.go).
	if err := forgetApp(filepath.Join(program, "patchd-app.exe")); err != nil {
		logger.Warn("a Central que sumiu só volta no dia seguinte", "error", err)
	}
	tell := by.Tell
	if tell == nil {
		tell = func(string, bool) {}
	}
	name, _ := os.Hostname()
	failed := func(err error) func(error) {
		logger.Error("o instalador não pôde registrar este computador", "error", err)
		tell("O agente está instalado, mas este computador não pode ser registrado.\n\n"+texto.Capital(strings.TrimRight(err.Error(), ". "))+"."+seeLog(cfg.DataDir), true)
		return nil
	}
	forget := func() {
		if err := winpkg.Forget(program); err != nil {
			logger.Warn("não foi possível apagar os dados do instalador", "error", err)
		}
	}
	if err != nil {
		forget()
		return failed(err)
	}
	host := hostOf(setup.Server)
	logger.Info("dados do instalador recebidos", "servidor", setup.Server, "rele", setup.Relay, "imagem", by.Image)

	c, damaged, err := credential.Recover(cfg.DataDir)
	if damaged {
		logger.Warn("instalador: a credencial estava estragada; o computador se registra de novo", "arquivo", credential.DamagedFile)
	}
	enrolled := err == nil
	switch {
	case enrolled && !c.Matches(setup.Server):
		forget()
		logger.Warn("o instalador é de outro servidor; este computador continua no dele", "servidor", c.ServerURL)
		tell(fmt.Sprintf("Este computador (%s) já está registrado em outro servidor (%s), e continua nele.\n\nPara passar para %s, apague o arquivo %s e abra o instalador de novo.",
			name, hostOf(c.ServerURL), host, credential.Path(cfg.DataDir)), true)
		return nil
	case !enrolled && !errors.Is(err, credential.ErrNotEnrolled):
		return failed(err)
	case by.Image:
		if err := cleanImage(cfg.DataDir); err != nil {
			forget()
			return failed(err)
		}
	}
	if err := adoptCA(cfg, setup.CA, setCA); err != nil {
		return failed(err)
	}
	if enrolled {
		forget()
		logger.Info("instalador: o computador já estava registrado", "machine_id", c.MachineID)
		tell(fmt.Sprintf("Este computador (%s) já estava registrado em %s. O agente está instalado e funcionando.", name, host), false)
		return nil
	}
	// Quem instala de novo traz o token que vale agora: o que esperava antes, ou a imagem que esperava o activate, dá lugar a ele.
	if err := saveOffline(cfg.DataDir, offlineEnrollment{ServerURL: setup.Server, Token: setup.Token, CAFile: cfg.CAFile, HoldImage: by.Image, Relay: setup.Relay}); err != nil {
		return failed(err)
	}
	forget()
	if by.Image {
		tell("O agente está pronto para a imagem, e este computador não se registra.\n\nEm cada computador implantado, depois do Sysprep: patchd-agent.exe activate.", false)
		return nil
	}
	return func(err error) {
		tell(msiText(name, host, err, cfg.DataDir), err != nil && !errors.As(err, new(*unreachableError)))
	}
}

// cleanImage: a imagem sai de um computador que nunca se registrou, e nunca volta a esperar depois de liberada.
func cleanImage(dir string) error {
	for _, name := range []string{credential.FileName, credential.BoxKeyFile} {
		// #nosec G703 -- nomes fixos, na pasta de dados do agente
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil || !errors.Is(err, os.ErrNotExist) {
			return errors.New("a imagem precisa sair de um computador que nunca se registrou, e este já tem uma identidade")
		}
	}
	if old, err := readOffline(dir); err == nil && !old.HoldImage {
		return errors.New("este computador já está à espera do servidor para se registrar; prepare a imagem num limpo")
	}
	return nil
}

// adoptCA guarda a CA que veio no instalador e aponta o serviço para ela. Sem CA, valem as do sistema.
func adoptCA(cfg *agentConfig, ca string, setCA func(file string) error) error {
	file := ""
	if ca != "" {
		if _, _, err := parseCA([]byte(ca)); err != nil {
			return err
		}
		file = filepath.Join(cfg.DataDir, credential.ServerCAFile)
		if err := credential.SaveSecret(cfg.DataDir, credential.ServerCAFile, []byte(ca)); err != nil {
			return fmt.Errorf("guardar a CA do servidor: %w", err)
		}
	}
	if strings.EqualFold(cfg.CAFile, file) {
		return nil
	}
	cfg.CAFile = file
	return setCA(file)
}

// msiText: o que a janela diz depois da primeira tentativa.
func msiText(name, host string, err error, dataDir string) string {
	switch {
	case err == nil:
		return "Pronto: este computador (" + name + ") está registrado em " + host + ".\n\n" +
			"Não é preciso reiniciar nem fazer mais nada: o agente já está funcionando, e se atualiza sozinho.\n\n" +
			"O instalador registra outros computadores. Guarde-o como uma senha, ou apague-o."
	case errors.As(err, new(*refusedError)):
		return "O agente está instalado, mas o servidor (" + host + ") recusou o token deste instalador.\n\n" +
			"Ele venceu, foi revogado ou já registrou todos os computadores que podia.\n\n" +
			"No painel, em Configuração › Agente, renove o token: este computador entra sozinho em até 5 minutos. Um token revogado não volta: " +
			"crie outro, baixe o instalador de novo e abra-o aqui."
	case errors.As(err, new(*unreachableError)):
		return "O agente está instalado, mas o servidor (" + host + ") não respondeu agora.\n\n" +
			"Ele se registra sozinho quando este computador alcançar o servidor, e só então aparece no painel. O token deste instalador precisa estar valendo nessa hora."
	}
	return "O agente está instalado, mas este computador ainda não se registrou em " + host + ".\n\n" + texto.Capital(strings.TrimRight(err.Error(), ". ")) + "." +
		"\n\nEle continua tentando." + seeLog(dataDir)
}

func seeLog(dataDir string) string {
	return "\n\nO passo a passo está em " + filepath.Join(dataDir, "logs", "agent.log")
}

func hostOf(server string) string {
	if u, err := url.Parse(server); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return server
}
