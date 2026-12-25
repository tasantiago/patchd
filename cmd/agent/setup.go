package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/buildinfo"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// O instalador do Windows num arquivo só (docs/instalar-no-windows.md): este mesmo executável, com o endereço do servidor, a CA e o token no fim
// (internal/winpkg). Aberto com dois cliques, ele pede a permissão de administrador, instala e conta como foi numa janela. Com /quiet, ou sem
// ninguém na tela (GPO, Intune, PsExec), faz o mesmo sem perguntar nem mostrar nada, e responde pelo código de saída.

// ownSetup: os dados que vieram no fim deste executável. nil: é o agente comum.
var ownSetup *winpkg.Setup

const (
	// elevatedArg marca a segunda abertura, já como administrador: sem ela, um Windows que não eleva faria o instalador se abrir para sempre.
	elevatedArg = "/elevado"
	setupLog    = "instalacao.log"
)

// quietArgs: os pedidos de silêncio dos instaladores que se conhecem.
var quietArgs = []string{"/quiet", "/q", "/qn", "/s", "/silent", "/verysilent", "-quiet", "--quiet", "-q", "-s"}

// setupOptions lê os argumentos de quem abre o instalador. alone: não há nenhum comando do agente.
func setupOptions(args []string) (quiet, elevated, alone bool) {
	for _, a := range args {
		switch a = strings.ToLower(a); {
		case slices.Contains(quietArgs, a):
			quiet = true
		case a == elevatedArg:
			elevated = true
		default:
			return false, false, false
		}
	}
	return quiet, elevated, true
}

// start abre o agente ou, se os dados da instalação vieram no arquivo e ninguém pediu um comando, o instalador.
func start(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	var damaged error
	if self, err := os.Executable(); err == nil {
		f, _, s, err := winpkg.Agent(self)
		if err == nil {
			_ = f.Close()
		}
		ownSetup = s
		if errors.Is(err, winpkg.ErrDamaged) {
			damaged = winpkg.ErrDamaged
		}
	}
	quiet, elevated, alone := setupOptions(args)
	if !alone || ownSetup == nil && damaged == nil {
		return run(args, look, stdout, stderr)
	}
	ui := newSetupUI(quiet, stdout)
	ui.Elevated = elevated
	return runSetup(ui, damaged, look, buildinfo.Get().Version)
}

// withSetup: o servidor e o relé que vieram no arquivo valem quando ninguém disse outro.
func withSetup(look config.Lookup) config.Lookup {
	if ownSetup == nil {
		return look
	}
	own := map[string]string{"PATCHD_SERVER_URL": ownSetup.Server, "PATCHD_RELAY": ownSetup.Relay}
	return func(key string) (string, bool) {
		if v, ok := look(key); ok {
			return v, ok
		}
		return own[key], own[key] != ""
	}
}

var (
	errElevationRefused = errors.New("a permissão de administrador não foi dada")
	errElevationBlocked = errors.New("a política deste computador não deixa pedir a permissão de administrador")
)

// setupUI é a conversa com quem abriu o instalador.
type setupUI struct {
	Elevated bool
	Quiet    bool // ninguém para responder
	Admin    func() bool
	Elevate  func() (int, error)         // abre este arquivo como administrador e espera terminar
	Tell     func(text string, bad bool) // a janela do fim
	Out      io.Writer
}

func runSetup(ui setupUI, damaged error, look config.Lookup, version string) int {
	fail := func(code int, why string) int {
		fmt.Fprintln(ui.Out, why)
		ui.Tell(why, true)
		return code
	}
	if damaged != nil {
		return fail(exitConfig, texto.Capital(damaged.Error())+".")
	}
	if !ui.Admin() {
		if ui.Quiet || ui.Elevated {
			return fail(exitRuntime, "A instalação precisa de um administrador deste computador.")
		}
		switch code, err := ui.Elevate(); {
		case errors.Is(err, errElevationRefused):
			return fail(exitRuntime, "A instalação foi cancelada na pergunta do Windows. Ela precisa de um administrador deste computador.")
		case errors.Is(err, errElevationBlocked):
			return fail(exitRuntime, texto.Capital(err.Error())+". Abra o instalador com a conta de um administrador: Shift e botão direito no arquivo mostram essa opção.")
		case err != nil:
			return fail(exitRuntime, "O Windows não abriu o instalador como administrador: "+strings.TrimRight(err.Error(), ". ")+".")
		default:
			return code // a outra janela já contou como foi
		}
	}
	host := ownSetup.Server
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Hostname()
	}
	fmt.Fprintf(ui.Out, "Instalando o agente da equipe de TI neste computador, registrado em %s.\n", host)
	if !ui.Quiet {
		fmt.Fprint(ui.Out, "Leva menos de um minuto. Não feche esta janela.\n\n")
	}
	var log bytes.Buffer
	w := io.MultiWriter(&log, ui.Out)
	rep, later := installReport{}, false
	code := installAgent(nil, look, w, w, version, &rep)
	if code != exitOK && rep.Unreachable {
		later = true
		fmt.Fprintln(w, "o servidor não respondeu: o agente fica instalado e se registra quando o alcançar")
		code = installAgent([]string{"-offline"}, look, w, w, version, &rep)
	}
	dir := config.String(look, "PATCHD_DATA_DIR", platform.DataDir())
	path := filepath.Join(dir, "logs", setupLog)
	if err := saveSetupLog(path, log.Bytes()); err != nil {
		path = ""
	}
	name, _ := os.Hostname()
	ui.Tell(setupText(name, host, code, later, rep, setupProblem(log.String()), path), code != exitOK)
	return code
}

func saveSetupLog(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600) // #nosec G703 -- nome fixo na pasta de dados do agente
}

// setupText: o que a janela do fim diz.
func setupText(name, host string, code int, later bool, rep installReport, problem, log string) string {
	switch {
	case code != exitOK:
		text := "O agente não foi instalado.\n\n" + problem
		if rep.Refused {
			text = "O agente não foi instalado: o servidor (" + host + ") recusou o token deste arquivo.\n\n" +
				"Ele venceu, foi revogado ou já registrou todos os computadores que podia. O do relé só vale fora da rede, e o comum, só dentro.\n\n" +
				"No painel, em Configuração › Agente, crie outro token e baixe o instalador de novo."
		}
		if log != "" {
			text += "\n\nO passo a passo está em " + log
		}
		return text
	case later:
		return "O agente está instalado, mas o servidor (" + host + ") não respondeu agora.\n\n" +
			"Ele se registra sozinho quando este computador alcançar o servidor, e só então aparece no painel. O token deste arquivo precisa estar valendo nessa hora."
	case rep.Already:
		return "Este computador (" + name + ") já estava registrado em " + host + ". O agente está instalado e funcionando."
	}
	return "Pronto: este computador (" + name + ") está registrado em " + host + ".\n\n" +
		"Não é preciso reiniciar nem fazer mais nada: o agente já está funcionando, e se atualiza sozinho.\n\n" +
		"Este arquivo registra outros computadores. Guarde-o como uma senha, ou apague-o."
}

// setupProblem: por que não deu, na última coisa que o install disse.
func setupProblem(log string) string {
	out := ""
	for line := range strings.Lines(log) {
		if why, ok := strings.CutPrefix(strings.TrimSpace(line), "patchd-agent: "); ok && !strings.HasPrefix(why, "aviso: ") {
			out = why
		}
	}
	if out == "" {
		return "O motivo não foi informado."
	}
	return texto.Capital(strings.TrimRight(out, ". ")) + "."
}
