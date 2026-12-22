package posturescan

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
)

func evento4625(ip, tipo, dominio, conta, sub string) string {
	return fmt.Sprintf(`<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-Security-Auditing'/><EventID>4625</EventID><Level>0</Level><TimeCreated SystemTime='2026-12-22T10:00:00.0000000Z'/></System><EventData>`+
		`<Data Name='TargetUserName'>%s</Data><Data Name='TargetDomainName'>%s</Data><Data Name='Status'>0xc000006d</Data><Data Name='SubStatus'>%s</Data><Data Name='LogonType'>%s</Data><Data Name='IpAddress'>%s</Data></EventData></Event>`, conta, dominio, sub, tipo, ip)
}

// Junta por origem e caminho; pouca coisa é gente errando; o nome da conta que não existe não sai (pode
// ser uma senha digitada no lugar errado); a contagem vai arredondada.
func TestTentativasNoWindows(t *testing.T) {
	var b strings.Builder
	for i := range 130 { // alguém testando contas, de fora
		conta, sub := fmt.Sprintf("teste%d", i), "0xC0000064"
		if i%2 == 0 {
			conta, sub = []string{"administrador", "ana.souza", "Ana.Souza"}[i/2%3], "0xc000006a"
		}
		b.WriteString(evento4625("::ffff:203.0.113.9", "3", "EXEMPLO", conta, sub))
	}
	for range 60 { // a senha velha de uma tarefa agendada, com a conta já travada
		b.WriteString(evento4625("-", "4", "EXEMPLO", "svc.copia", "0xc0000234"))
	}
	for range 19 { // alguém que esqueceu a senha
		b.WriteString(evento4625("127.0.0.1", "2", "EXEMPLO", "bia", "0xc000006a"))
	}
	for range 25 { // digitou a senha no campo da conta
		b.WriteString(evento4625("127.0.0.1", "7", "", "Segredo!2026", "0xc0000064"))
	}
	b.WriteString("<Event><quebrado")
	got := groupFailures(winFailures(wevt.Parse(b.String())))
	quer := []protocol.PostureGuess{
		{From: "203.0.113.9", How: protocol.GuessNetwork, Count: 100, Accounts: []string{`EXEMPLO\administrador`, `EXEMPLO\ana.souza`}, Many: true, Unknown: true},
		{How: protocol.GuessService, Count: 50, Accounts: []string{`EXEMPLO\svc.copia`}},
		{How: protocol.GuessScreen, Count: 20, Accounts: []string{`EXEMPLO\bia`}, Unknown: true},
	}
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", quer) {
		t.Errorf("\n%+v\nquero\n%+v", got, quer)
	}
	if strings.Contains(fmt.Sprint(got), "Segredo") {
		t.Error("o que foi digitado no lugar da conta saiu da máquina")
	}
	if l := groupFailures(nil); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

func TestTentativasNoSSH(t *testing.T) {
	log := strings.Repeat("Failed password for root from 198.51.100.7 port 4242 ssh2\n", 25) +
		strings.Repeat("Failed password for invalid user oracle from 198.51.100.7 port 4243 ssh2\nAccepted publickey for ana from 192.0.2.1 port 1 ssh2\n", 3) +
		strings.Repeat("Failed password for ana from 192.0.2.5 port 9 ssh2\n", 4)
	got := groupFailures(sshFailures(log))
	if len(got) != 1 || got[0].From != "198.51.100.7" || got[0].How != protocol.GuessRemote || got[0].Count != 20 || !slices.Equal(got[0].Accounts, []string{"root"}) || got[0].Many || !got[0].Unknown {
		t.Errorf("%+v", got)
	}
}
