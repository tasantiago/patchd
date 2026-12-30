package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"path"
	"strings"
	"time"
)

// launchdLabel: identificador do serviço no launchd (nome reverso de domínio). O
// repositório não carrega nomes do ambiente real, por isso o do próprio projeto.
const launchdLabel = "io.github.tasantiago.patchd.agent"

// launchdPlist monta o plist do LaunchDaemon. Sem sufixo de SO: testável em qualquer lugar.
//   - RunAtLoad: inicia no boot e ao ser carregado;
//   - KeepAlive: reinicia sempre que o processo acaba; quem o para de verdade é o bootout;
//   - ThrottleInterval 60: no mínimo 60 s entre reinícios;
//   - ExitTimeOut 30: depois do SIGTERM, 30 s até o SIGKILL;
//   - StandardErrorPath: só o que acontece antes de o log rotativo abrir.
func launchdPlist(bin string, args []string, dataDir string) string {
	var b bytes.Buffer
	str := func(s string) {
		b.WriteString("\t\t<string>")
		_ = xml.EscapeText(&b, []byte(s))
		b.WriteString("</string>\n")
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, a := range append([]string{bin, "service", "run"}, args...) {
		str(a)
	}
	b.WriteString(`	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATCHD_SERVICE_MANAGER</key>
		<string>launchd</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>60</integer>
	<key>ExitTimeOut</key>
	<integer>30</integer>
	<key>StandardErrorPath</key>
	<string>`)
	_ = xml.EscapeText(&b, []byte(path.Join(dataDir, "logs", "stderr.log")))
	b.WriteString(`</string>
</dict>
</plist>
`)
	return b.String()
}

// recoveryPlist: a recuperação do agente (docs/recuperacao.md), de 5 em 5 minutos.
func recoveryPlist(label, bin string, args []string) string {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + label + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, a := range append([]string{bin}, recoveryArgs(args)...) {
		b.WriteString("\t\t<string>")
		_ = xml.EscapeText(&b, []byte(a))
		b.WriteString("</string>\n")
	}
	b.WriteString(`	</array>
	<key>StartInterval</key>
	<integer>300</integer>
</dict>
</plist>
`)
	return b.String()
}

// launchdDisabled lê o "launchctl print-disabled": `"rótulo" => disabled` (ou "=> true", nos macOS mais antigos).
func launchdDisabled(out, label string) bool {
	for l := range strings.Lines(out) {
		if name, state, ok := strings.Cut(l, "=>"); ok && strings.Trim(strings.TrimSpace(name), `"`) == label {
			state = strings.TrimSpace(state)
			return state == "disabled" || state == "true"
		}
	}
	return false
}

// launchctl fala com o launchd. O descarregamento de um serviço pode terminar depois de o "bootout" voltar, e o "bootstrap" feito nesse intervalo falha com
// "5: Input/output error": é a reinstalação, que descarrega e carrega em seguida.
type launchctl struct {
	run   func(args ...string) error
	print func(label string) (string, error) // o "launchctl print" do serviço; erro: não está carregado
	sleep func(time.Duration)
}

// launchdWait: o ExitTimeOut do serviço, com folga.
const launchdWait = 40 // segundos

// load também desfaz o "launchctl disable": com ele, o "bootstrap" falha para sempre.
func (l launchctl) load(label, plist string) error {
	if err := l.run("enable", "system/"+label); err != nil {
		return err
	}
	var err error
	for range launchdWait {
		if err = l.run("bootstrap", "system", plist); err == nil {
			return nil
		}
		l.sleep(time.Second)
	}
	return err
}

// start põe o serviço de pé. O que o "bootout" ainda está tirando continua aparecendo como carregado e aceita o "kickstart", mas some em seguida: por isso
// ela espera vê-lo rodando, e o carrega de novo se ele saiu.
func (l launchctl) start(label, plist string) error {
	var err error
	for range launchdWait {
		out, gone := l.print(label)
		if gone != nil {
			return l.load(label, plist)
		}
		if launchdRunning(out) {
			return nil
		}
		err = l.run("kickstart", "system/"+label)
		l.sleep(time.Second)
	}
	return err
}

func launchdRunning(out string) bool { return strings.Contains(out, "state = running") }

// unload não reclama do que já não está carregado.
func (l launchctl) unload(label string) error {
	loaded := func() bool { return l.run("print", "system/"+label) == nil }
	if !loaded() {
		return nil
	}
	err := l.run("bootout", "system/"+label)
	for range launchdWait {
		if !loaded() {
			return nil
		}
		l.sleep(time.Second)
	}
	if err == nil {
		err = errors.New("o serviço continua carregado: " + label)
	}
	return err
}
