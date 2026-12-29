package main

import (
	"bytes"
	"encoding/xml"
	"path"
	"strings"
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
