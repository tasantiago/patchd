package main

import (
	"strings"

	"github.com/tasantiago/patchd/internal/recovery"
)

// systemdQuote prepara um argumento para o ExecStart do systemd: "%" vira "%%" e "$" vira
// "$$" (senão seriam especificadores e variáveis), e argumentos com espaço, aspas ou
// barra invertida vão entre aspas duplas, com as aspas e barras escapadas.
func systemdQuote(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	s = strings.ReplaceAll(s, "$", "$$")
	if s != "" && !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// systemdUnit monta a unidade do serviço. Sem sufixo de SO: testável em qualquer lugar.
func systemdUnit(bin string, args []string) string {
	cmd := []string{systemdQuote(bin), "service", "run"}
	for _, a := range args {
		cmd = append(cmd, systemdQuote(a))
	}
	return `# Gerado por "patchd-agent service install". Para mudar as opções, desinstale e instale de novo.
[Unit]
Description=patchd agent (inventário e atualizações faltantes)
Wants=network-online.target
After=network-online.target
# Sem limite de tentativas de início: o RestartSec abaixo já espaça os reinícios.
StartLimitIntervalSec=0

[Service]
Type=simple
Environment=PATCHD_SERVICE_MANAGER=systemd
ExecStart=` + strings.Join(cmd, " ") + `
# O processo que acaba sem o systemctl pedir (queda, ou encerrado por alguém): novo início em 60 s.
Restart=always
RestartSec=60
# Parada: SIGTERM; depois de 30 s, SIGKILL.
TimeoutStopSec=30
# Proteções: /usr, /boot e /etc só leitura; /home só leitura; /tmp próprio; sem ganho de
# privilégio por setuid. O agente só escreve na pasta de dados, nos caches do apt e do dnf
# (/var) e na configuração do cache de repositórios (Aula 6.6): o "-" ignora a pasta que
# não existir (o apt numa Fedora, o dnf numa Ubuntu).
# O que muda o computador (instalar pacote, o terminal, os scripts, a Central no menu) roda numa
# unidade transitória, fora destas proteções (docs/linux.md). Liberar o /usr ou o /etc aqui não
# adiantaria: no mesmo caminho, o systemd fica com o ProtectSystem.
NoNewPrivileges=yes
ProtectSystem=full
ProtectHome=read-only
PrivateTmp=yes
ReadWritePaths=-/etc/apt/apt.conf.d -/etc/dnf

[Install]
WantedBy=multi-user.target
`
}

// recoveryUnit e recoveryTimer: a recuperação do agente (docs/recuperacao.md). Fora das proteções da unidade do agente: ela escreve em /usr/local/sbin e /etc/systemd.
func recoveryUnit(bin string, args []string) string {
	cmd := []string{systemdQuote(bin)}
	for _, a := range recoveryArgs(args) {
		cmd = append(cmd, systemdQuote(a))
	}
	return `# Gerado pelo patchd-agent.
[Unit]
Description=patchd recovery (confere se o agente patchd está funcionando)
After=network-online.target

[Service]
Type=oneshot
ExecStart=` + strings.Join(cmd, " ") + `
TimeoutStartSec=15min
`
}

const recoveryTimer = `# Gerado pelo patchd-agent. Para uma pausa: patchd-agent service pause
[Unit]
Description=patchd recovery (de 5 em 5 minutos)

[Timer]
OnBootSec=5min
OnUnitActiveSec=5min

[Install]
WantedBy=timers.target
`

// showProperties lê a saída do "systemctl show".
func showProperties(out string) map[string]string {
	p := map[string]string{}
	for l := range strings.Lines(out) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			p[k] = v
		}
	}
	return p
}

// systemdService: "auto-restart" é a espera entre uma queda e o novo início, e não um serviço de pé.
func systemdService(p map[string]string, program, unit bool) recovery.Service {
	state := p["ActiveState"]
	return recovery.Service{
		Program: program, Installed: unit, Blocked: p["LoadState"] == "masked" || strings.HasPrefix(p["UnitFileState"], "masked"),
		Enabled: strings.HasPrefix(p["UnitFileState"], "enabled"), Running: state == "active",
		Busy: state != "active" && strings.HasSuffix(state, "ing") && p["SubState"] != "auto-restart",
	}
}

func systemdWhy(result string) string {
	switch result {
	case "oom-kill":
		return "faltou memória, e o Linux encerrou o processo"
	case "signal":
		return "o processo foi encerrado por um sinal"
	case "core-dump":
		return "o processo quebrou"
	}
	return ""
}
