package sensor

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O vigia do que inicia sozinho (docs/seguranca-dispositivos.md, "Início suspeito"): dos itens da
// pergunta (autostart.go), só os que quase nunca são de um programa de verdade. A pergunta mostra
// tudo a quem investiga; aqui, cada item pode virar um aviso no canal, e alarme falso demais é
// alarme que ninguém lê.

var (
	// fetchRun: o comando busca algo na internet para rodar.
	fetchRun = regexp.MustCompile(`(?i)downloadstring|downloadfile|downloaddata|invoke-webrequest|invoke-restmethod|start-bitstransfer|\b(?:iwr|irm|iex|invoke-expression)\b|scrobj\.dll|javascript:|vbscript:|\bmshta\S*\s+"?https?://|/i:https?://|-urlcache|/transfer\b`)
	// encoded: o -EncodedCommand do PowerShell. Em outro programa, "-e" é outra coisa (test -e /run/...).
	encoded = regexp.MustCompile(`(?i)(?:^|\s)[-/](?:e|en|enc|enco|encod|encode|encoded|encodedc\w*)\s+["']?[A-Za-z0-9+/=]{16,}`)
	// fromBase64: o comando se desembrulha sozinho.
	fromBase64 = regexp.MustCompile(`(?i)frombase64string|base64\s+(?:-d|--decode)`)
	powershell = regexp.MustCompile(`(?i)powershell|pwsh`)
	// pipeShell: baixa e entrega ao shell (curl ... | sh).
	pipeShell = regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^|]*\|\s*(?:sudo\s+)?(?:/\S*/)?(?:ba|z|da)?sh\b`)
	// tempPath: pasta em que qualquer programa do usuário escreve sem pedir.
	tempPath = regexp.MustCompile(`(?i)/temp/|/tmp/|/downloads/|/dev/shm/|/users/public/|%te?mp%|\$env:te?mp|%public%`)
)

// hidden: o comando vem embrulhado, para ninguém ler o que faz.
func hidden(cmd string) bool {
	return fromBase64.MatchString(cmd) || powershell.MatchString(cmd) && encoded.MatchString(cmd)
}

// suspicious diz por que o item é suspeito; ok falso: não é.
func suspicious(e AutoEntry) (why string, ok bool) {
	if e.Off {
		return "", false
	}
	slash := func(s string) string { return strings.ReplaceAll(s, `\`, "/") }
	if e.Source == autoCron {
		switch {
		case pipeShell.MatchString(e.Command):
			return "baixa da internet e roda", true
		case hidden(e.Command):
			return "comando escondido em base64", true
		}
		return "", false // a pasta temporária é comum em limpeza agendada
	}
	exe, args := splitCommand(e.Command)
	tool := strings.TrimSuffix(strings.ToLower(baseName(exe)), ".exe")
	isTool := slices.Contains(interpreters, tool)
	switch {
	case e.Source == autoWinlogon:
		return "troca o que o Windows abre ao entrar", true
	case tempPath.MatchString(slash(exe)):
		return "roda de uma pasta temporária ou de downloads", true
	case !isTool || args == "":
		return "", false
	case hidden(tool + " " + args):
		return "chama o " + tool + " com um comando escondido", true
	case fetchRun.MatchString(args) || pipeShell.MatchString(args):
		return "chama o " + tool + " para baixar e rodar", true
	case tempPath.MatchString(slash(args)):
		return "chama o " + tool + " com um arquivo de pasta temporária", true
	}
	return "", false
}

// Suspicious lista o que inicia sozinho e parece um golpe. known falso: este sistema não informa.
func (s Sensors) Suspicious(ctx context.Context) (list []protocol.PostureStartup, known bool, err error) {
	if s.Autostart == nil {
		return nil, false, nil
	}
	all, _, err := s.Autostart(ctx)
	if err != nil {
		return nil, false, err
	}
	seen := map[protocol.PostureStartup]bool{}
	for _, e := range all {
		why, ok := suspicious(e)
		if !ok {
			continue
		}
		it, _ := autoItem(e) // o comando já sai daqui sem senhas
		p := protocol.PostureStartup{Name: e.Name, Source: e.Source, User: e.User, Where: it.Where, Why: why}
		if !seen[p] {
			seen[p] = true
			list = append(list, p)
		}
	}
	return list, true, nil
}
