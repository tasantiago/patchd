package posturescan

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
)

// As senhas erradas das últimas 24 h (docs/seguranca-dispositivos.md, "Tentativas de senha"), juntas por
// origem. Abaixo de guessMin é gente errando a própria senha: não sai da máquina.

const (
	guessMin  = 20
	guessMany = 5    // contas diferentes da mesma origem
	guessRead = 2000 // eventos lidos por coleta
)

var guessSteps = []int{1000, 500, 100, 50, guessMin}

// failure é uma senha errada. known: a conta existe.
type failure struct {
	from, how, account string
	known              bool
}

// groupFailures junta por origem e caminho, da que mais errou para a que menos.
func groupFailures(list []failure) []protocol.PostureGuess {
	type key struct{ from, how string }
	n, accounts, unknown := map[key]int{}, map[key][]string{}, map[key]map[string]bool{}
	for _, f := range list {
		k := key{f.from, f.how}
		n[k]++
		if !f.known {
			if unknown[k] == nil {
				unknown[k] = map[string]bool{}
			}
			unknown[k][strings.ToLower(f.account)] = true
			continue
		}
		if !slices.ContainsFunc(accounts[k], func(a string) bool { return strings.EqualFold(a, f.account) }) {
			accounts[k] = append(accounts[k], f.account)
		}
	}
	var out []protocol.PostureGuess
	for k, c := range n {
		if c < guessMin {
			continue
		}
		l := accounts[k]
		slices.SortFunc(l, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
		g := protocol.PostureGuess{From: k.from, How: k.how, Accounts: l[:min(len(l), protocol.MaxGuessAccounts)], Many: len(l)+len(unknown[k]) >= guessMany, Unknown: len(unknown[k]) > 0}
		for _, s := range guessSteps {
			if c >= s {
				g.Count = s
				break
			}
		}
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b protocol.PostureGuess) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.From+"|"+a.How, b.From+"|"+b.How)
	})
	return out[:min(len(out), protocol.MaxPostureGuesses)]
}

// remoteAddr: o endereço de quem tentou; vazio quando é a própria máquina.
func remoteAddr(s string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || a.IsLoopback() || a.IsUnspecified() {
		return ""
	}
	return a.Unmap().WithZone("").String()
}

// winFailures lê os eventos 4625 do log de segurança. Conta desativada, vencida ou bloqueada também é
// recusa, e conta: a senha velha gravada continua batendo depois que a conta trava.
func winFailures(list []wevt.Event) []failure {
	how := map[string]string{"2": protocol.GuessScreen, "7": protocol.GuessScreen, "11": protocol.GuessScreen, "3": protocol.GuessNetwork, "8": protocol.GuessNetwork,
		"10": protocol.GuessRemote, "4": protocol.GuessService, "5": protocol.GuessService}
	var out []failure
	for _, e := range list {
		if e.ID != 4625 {
			continue
		}
		f := failure{from: remoteAddr(e.Named["IpAddress"]), how: how[strings.TrimSpace(e.Named["LogonType"])], account: e.Named["TargetUserName"]}
		status := strings.ToLower(e.Named["SubStatus"])
		if status == "" || status == "0x0" {
			status = strings.ToLower(e.Named["Status"])
		}
		f.known = f.account != "" && f.account != "-" && status != "0xc0000064" // 0xc0000064: a conta não existe
		if d := e.Named["TargetDomainName"]; f.known && d != "" && d != "-" {
			f.account = d + `\` + f.account
		}
		out = append(out, f)
	}
	return out
}

// sshFailed: "Failed password for invalid user x from 192.0.2.10 port 4242 ssh2".
var sshFailed = regexp.MustCompile(`Failed (?:password|keyboard-interactive/pam) for (invalid user )?(\S*) from (\S+) port`)

func sshFailures(log string) []failure {
	var out []failure
	for _, m := range sshFailed.FindAllStringSubmatch(log, -1) {
		out = append(out, failure{from: remoteAddr(m[3]), how: protocol.GuessRemote, account: m[2], known: m[1] == ""})
	}
	return out
}
