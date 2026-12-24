package posture

import (
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func p[T any](v T) *T { return &v }

// boa: um Windows em ordem em tudo.
func boa() protocol.Posture {
	return protocol.Posture{OS: "windows",
		Volumes:   []protocol.PostureVolume{{Mount: "C:", System: true, Encrypted: p(true), Detail: "BitLocker"}},
		Firewall:  &protocol.PostureFirewall{Name: "Firewall do Windows", Enabled: p(true)},
		Antivirus: []protocol.PostureAV{{Name: "Antivírus Exemplo", Active: p(true), Updated: p(true)}}, AVKnown: true,
		Admins: []protocol.PostureAdmin{{Name: `PC-01\Administrador`, Builtin: true, Local: true}, {Name: `EXEMPLO\Domain Admins`, Group: true}}, AdminsKnown: true,
		RDP: p(true), NLA: p(true), SSH: p(false), AutoLogon: p(false), AutoLogonPassword: p(false), Guest: p(false), SMB1: p(false),
		UAC: p(true), WDigest: p(false), LockSecs: p(600)}
}

var notebook = Machine{OS: "windows", Laptop: true, SecureBoot: p(true)}

func nivel(t *testing.T, id string, x protocol.Posture, m Machine, pol Policy) (Level, string) {
	t.Helper()
	for _, r := range Evaluate(x, m, pol) {
		if r.Check.ID == id {
			return r.Level, r.Detail
		}
	}
	return NA, ""
}

func TestMaquinaEmOrdem(t *testing.T) {
	l := Evaluate(boa(), notebook, Policy{})
	if Worst(l) != OK || Count(l)[OK] != len(l) || len(l) < 12 {
		t.Errorf("%d conferências, pior %s: %+v", len(l), Worst(l), l)
	}
	// Todas as conferências têm o que a tela precisa, e IDs únicos.
	ids := map[string]bool{}
	for _, c := range Checks {
		if ids[c.ID] || c.Label == "" || c.Why == "" || c.How == "" || len(c.OS) == 0 {
			t.Errorf("%+v", c)
		}
		ids[c.ID] = true
	}
}

// Postura vazia: nada vira "em ordem" nem problema; é tudo sem informação.
func TestNaoSeiNaoEEmOrdem(t *testing.T) {
	for _, so := range []string{"windows", "linux", "darwin"} {
		for _, r := range Evaluate(protocol.Posture{OS: so}, Machine{OS: so}, Policy{}) {
			if r.Level != Unknown {
				t.Errorf("%s %s: %s", so, r.Check.ID, r.Level)
			}
		}
	}
	if Worst(nil) != Unknown {
		t.Error("lista vazia")
	}
}

func TestCadaProblema(t *testing.T) {
	for nome, c := range map[string]struct {
		id    string
		muda  func(*protocol.Posture)
		m     Machine
		quer  Level
		texto string
	}{
		"notebook sem cifra": {Encryption, func(x *protocol.Posture) { x.Volumes[0].Encrypted = p(false); x.Volumes[0].Detail = "" }, notebook, Bad, "sem cifra: C:"},
		"desktop sem cifra":  {Encryption, func(x *protocol.Posture) { x.Volumes[0].Encrypted = p(false) }, Machine{OS: "windows"}, Warn, ""},
		"máquina virtual":    {Encryption, func(x *protocol.Posture) { x.Volumes[0].Encrypted = p(false) }, Machine{OS: "windows", Virtual: true}, NA, ""},
		"volume bloqueado":   {Encryption, func(x *protocol.Posture) { x.Volumes[0].Encrypted = nil }, notebook, Unknown, ""},
		"um perfil do firewall": {Firewall, func(x *protocol.Posture) {
			x.Firewall = &protocol.PostureFirewall{Enabled: p(false), Off: []string{"pública"}}
		}, notebook, Bad, "desligado: pública"},
		"antivírus desligado":   {Antivirus, func(x *protocol.Posture) { x.Antivirus[0].Active = p(false) }, notebook, Bad, "sem proteção em tempo real"},
		"nenhum antivírus":      {Antivirus, func(x *protocol.Posture) { x.Antivirus = nil }, notebook, Bad, "nenhum antivírus"},
		"assinatura velha":      {Signatures, func(x *protocol.Posture) { x.Antivirus[0].AgeDays = p(20) }, notebook, Warn, "20 dias"},
		"assinatura vencida":    {Signatures, func(x *protocol.Posture) { x.Antivirus[0].Updated = p(false) }, notebook, Warn, "vencidas"},
		"o desligado não conta": {Signatures, func(x *protocol.Posture) { x.Antivirus[0].Active, x.Antivirus[0].Updated = p(false), p(false) }, notebook, NA, ""},
		"pessoa administradora": {Admins, func(x *protocol.Posture) {
			x.Admins = append(x.Admins, protocol.PostureAdmin{Name: `EXEMPLO\ana.souza`})
		}, notebook, Warn, `EXEMPLO\ana.souza`},
		"administrador desligado": {Admins, func(x *protocol.Posture) {
			x.Admins = append(x.Admins, protocol.PostureAdmin{Name: `PC-01\ti`, Disabled: true})
		}, notebook, OK, ""},
		"senha no Registro":     {AutoLogon, func(x *protocol.Posture) { x.AutoLogonPassword = p(true) }, notebook, Bad, "gravada em texto"},
		"logon automático":      {AutoLogon, func(x *protocol.Posture) { x.AutoLogon = p(true) }, notebook, Bad, "entra sozinho"},
		"convidado":             {Guest, func(x *protocol.Posture) { x.Guest = p(true) }, notebook, Warn, ""},
		"RDP sem NLA":           {RemoteLogin, func(x *protocol.Posture) { x.NLA = p(false) }, notebook, Bad, "NLA"},
		"RDP desligado":         {RemoteLogin, func(x *protocol.Posture) { x.RDP, x.NLA = p(false), p(false) }, notebook, OK, "nenhum ligado"},
		"root pelo SSH":         {RemoteLogin, func(x *protocol.Posture) { x.SSH, x.SSHRoot = p(true), p(true) }, notebook, Bad, "root"},
		"SMBv1":                 {SMB1, func(x *protocol.Posture) { x.SMB1 = p(true) }, notebook, Bad, ""},
		"UAC":                   {UAC, func(x *protocol.Posture) { x.UAC = p(false) }, notebook, Bad, ""},
		"WDigest":               {Memory, func(x *protocol.Posture) { x.WDigest = p(true) }, notebook, Bad, ""},
		"sem bloqueio":          {Lock, func(x *protocol.Posture) { x.LockSecs = p(0) }, notebook, Warn, "sem política"},
		"bloqueio longo":        {Lock, func(x *protocol.Posture) { x.LockSecs = p(3600) }, notebook, Warn, "60 minutos"},
		"BIOS legada":           {Boot, func(*protocol.Posture) {}, Machine{OS: "windows", Legacy: true}, Warn, "legado"},
		"Secure Boot desligado": {Boot, func(*protocol.Posture) {}, Machine{OS: "windows", SecureBoot: p(false)}, Warn, ""},
	} {
		x := boa()
		c.muda(&x)
		if l, d := nivel(t, c.id, x, c.m, Policy{}); l != c.quer || !strings.Contains(d, c.texto) {
			t.Errorf("%s: %s %q", nome, l, d)
		}
		if l, _ := nivel(t, c.id, x, c.m, Policy{Off: []string{c.id}}); l != NA {
			t.Errorf("%s: desligada nos Parâmetros, não conta", nome)
		}
	}
	lin := protocol.Posture{OS: "linux", AdminsKnown: true, NoPassword: []string{"aluno"}, MAC: "nenhum"}
	if l, d := nivel(t, NoPassword, lin, Machine{OS: "linux"}, Policy{}); l != Bad || d != "aluno" {
		t.Errorf("conta sem senha: %s %q", l, d)
	}
	if l, _ := nivel(t, AccessCtl, lin, Machine{OS: "linux"}, Policy{}); l != Warn {
		t.Errorf("sem SELinux: %s", l)
	}
	mac := protocol.Posture{OS: "darwin", SIP: p(true), Gatekeeper: p(false)}
	if l, d := nivel(t, Integrity, mac, Machine{OS: "darwin"}, Policy{}); l != Bad || d != "Gatekeeper desligado" {
		t.Errorf("Mac: %s %q", l, d)
	}
	mac.Gatekeeper = nil
	if l, _ := nivel(t, Integrity, mac, Machine{OS: "darwin"}, Policy{}); l != Unknown {
		t.Errorf("meia informação não é em ordem: %s", l)
	}
}

func TestAdministradoresEsperados(t *testing.T) {
	adm, err := ParseAdmins(`EXEMPLO\Suporte-*, Domain Admins; administrador`)
	if err != nil {
		t.Fatal(err)
	}
	pol := Policy{Admins: adm}
	for nome, quer := range map[string]bool{`EXEMPLO\Suporte-N1`: true, `exemplo\suporte-n2`: true, `EXEMPLO\Domain Admins`: true, `PC-01\Administrador`: true,
		`EXEMPLO\ana.souza`: false, `OUTRO\Suporte-N1`: false, `EXEMPLO\Domain Admins 2`: false} {
		if pol.Allowed(nome) != quer {
			t.Errorf("%s: %v", nome, !quer)
		}
	}
	x := boa()
	x.Admins = append(x.Admins, protocol.PostureAdmin{Name: `EXEMPLO\Estagiários`, Group: true})
	if l, _ := nivel(t, Admins, x, notebook, Policy{}); l != OK {
		t.Error("sem a lista, grupo não aparece")
	}
	if l, d := nivel(t, Admins, x, notebook, pol); l != Warn || d != `EXEMPLO\Estagiários` {
		t.Errorf("com a lista, o grupo fora dela aparece: %s %q", l, d)
	}
	for _, ruim := range []string{"*", "a, **", "x[ab]", "a?", strings.Repeat("x", 201)} {
		if _, err := ParseAdmins(ruim); err == nil {
			t.Errorf("deveria recusar %.20q", ruim)
		}
	}
	if off, err := ParseOff("SMB1, smb1,cifra"); err != nil || !slices.Equal(off, []string{SMB1, Encryption}) {
		t.Errorf("%v %v", off, err)
	}
	if _, err := ParseOff("inventada"); err == nil {
		t.Error("conferência inventada")
	}
}

// A conta de suporte de que o patchd cuida é esperada, cada sistema com a sua.
func TestContaDeSuporteNaoEAdministradorAMais(t *testing.T) {
	pol := Policy{Support: map[string]string{"darwin": "suporte", "linux": "ti", "windows": ""}}
	for _, c := range []struct {
		os, conta string
		sobra     bool
	}{{"darwin", "suporte", false}, {"darwin", "ti", true}, {"linux", "ti", false}, {"linux", "suporte", true}, {"windows", "suporte", true}, {"windows", "", true}} {
		p := protocol.Posture{OS: c.os, Admins: []protocol.PostureAdmin{{Name: c.conta, Local: true}}}
		if got := len(Unexpected(p, pol)) == 1; got != c.sobra {
			t.Errorf("%s %q: %v", c.os, c.conta, got)
		}
	}
	if l := Unexpected(protocol.Posture{OS: "linux", Admins: []protocol.PostureAdmin{{Name: "ti"}}}, Policy{}); len(l) != 1 {
		t.Error("sem a conta escolhida, ninguém é de suporte")
	}
}

// As mudanças: a primeira avaliação só registra; piorar e melhorar são eventos; a leitura que
// falha uma vez não vira dois avisos; administrador novo conta mesmo com o nível igual.
func TestMudancas(t *testing.T) {
	x := boa()
	ch, k := Update(nil, Evaluate(x, notebook, Policy{}))
	if len(ch) != 0 || k[Firewall].Level != OK {
		t.Fatalf("a primeira: %+v", ch)
	}
	x.Firewall.Enabled = p(false)
	ch, k = Update(k, Evaluate(x, notebook, Policy{}))
	if len(ch) != 1 || ch[0].Check != Firewall || !ch[0].Worse() || ch[0].From != OK || ch[0].To != Bad {
		t.Fatalf("piorou: %+v", ch)
	}
	fw := x.Firewall
	x.Firewall = nil // não deu para ler
	if ch, k = Update(k, Evaluate(x, notebook, Policy{})); len(ch) != 0 || k[Firewall].Level != Bad {
		t.Errorf("sem leitura: %+v", ch)
	}
	x.Firewall = fw
	if ch, k = Update(k, Evaluate(x, notebook, Policy{})); len(ch) != 0 {
		t.Errorf("voltou a ler o mesmo: %+v", ch)
	}
	x.Firewall.Enabled = p(true)
	if ch, k = Update(k, Evaluate(x, notebook, Policy{})); len(ch) != 1 || ch[0].Worse() {
		t.Errorf("melhorou: %+v", ch)
	}
	x.Admins = append(x.Admins, protocol.PostureAdmin{Name: `EXEMPLO\ana`})
	if ch, k = Update(k, Evaluate(x, notebook, Policy{})); len(ch) != 1 || !ch[0].Worse() || len(ch[0].Added) != 1 {
		t.Errorf("administrador novo: %+v", ch)
	}
	x.Admins = append(x.Admins, protocol.PostureAdmin{Name: `EXEMPLO\bia`})
	if ch, k = Update(k, Evaluate(x, notebook, Policy{})); len(ch) != 1 || !ch[0].Worse() || ch[0].Added[0] != `EXEMPLO\bia` || ch[0].From != Warn {
		t.Errorf("mais um: %+v", ch)
	}
	x.Admins = x.Admins[:3]
	if ch, _ = Update(k, Evaluate(x, notebook, Policy{})); len(ch) != 1 || ch[0].Worse() {
		t.Errorf("saiu um: %+v", ch)
	}
}

func FuzzPolitica(f *testing.F) {
	f.Add(`EXEMPLO\*`, `EXEMPLO\ana`)
	f.Fuzz(func(t *testing.T, regra, nome string) {
		l, err := ParseAdmins(regra)
		if err != nil {
			return
		}
		Policy{Admins: l}.Allowed(nome)
	})
}

// O início suspeito: agente anterior não conta; a lista da instituição tira pelo nome ou pelo que
// roda; o novo é o que entrou, mesmo com outro já lá.
func TestInicioSuspeitoNaPostura(t *testing.T) {
	acha := func(p protocol.Posture, pol Policy) (Result, bool) {
		for _, r := range Evaluate(p, Machine{OS: "windows"}, pol) {
			if r.Check.ID == Startup {
				return r, true
			}
		}
		return Result{}, false
	}
	p := protocol.Posture{OS: "windows"}
	if _, ok := acha(p, Policy{}); ok {
		t.Error("agente anterior: a conferência não aparece")
	}
	p.StartupKnown = true
	if r, _ := acha(p, Policy{}); r.Level != OK {
		t.Errorf("%+v", r)
	}
	antes, _ := acha(p, Policy{})
	p.Startup = []protocol.PostureStartup{{Name: "Logon", Source: "Registro (Run)", Where: `powershell -enc AAA \\srv.exemplo.local\x`, Why: "comando escondido"}}
	r1, _ := acha(p, Policy{})
	if r1.Level != Warn || r1.Detail != "Logon (Registro (Run)): comando escondido" || len(r1.Names) != 1 {
		t.Fatalf("%+v", r1)
	}
	p.Startup = append(p.Startup, protocol.PostureStartup{Name: "Logon", Source: "Tarefa agendada", Why: "baixar e rodar"})
	r2, _ := acha(p, Policy{})
	_, k := Update(nil, []Result{antes})
	c, k := Update(k, []Result{r1})
	if len(c) != 1 || !c[0].Worse() {
		t.Fatalf("%+v", c)
	}
	c, _ = Update(k, []Result{r2})
	if len(c) != 1 || !c[0].Worse() || len(c[0].Added) != 1 || c[0].Added[0] != "Logon (Tarefa agendada)" {
		t.Fatalf("o segundo item também é novidade: %+v", c)
	}
	if w := StartupWhy(p, c[0].Added); len(w) != 1 || w[0] != "Logon (Tarefa agendada): baixar e rodar" {
		t.Error(w)
	}
	for _, lista := range []string{"logon", `*srv.exemplo.local*, Logon`} {
		l, err := ParseStartup(lista)
		if err != nil {
			t.Fatal(err)
		}
		if r, _ := acha(p, Policy{Startup: l}); r.Level != OK {
			t.Errorf("%q: %+v", lista, r)
		}
	}
	if _, err := ParseStartup("a, **"); err == nil {
		t.Error("um curinga sozinho esconderia tudo")
	}
}

// De outro computador, muitas ou em várias contas, é grave; daqui, ou poucas, é atenção; o agente
// anterior não conta.
func TestTentativasDeSenha(t *testing.T) {
	julga := func(l ...protocol.PostureGuess) (Level, string) {
		for _, r := range Evaluate(protocol.Posture{OS: "windows", GuessesKnown: true, Guesses: l}, Machine{OS: "windows"}, Policy{}) {
			if r.Check.ID == Guesses {
				return r.Level, r.Detail
			}
		}
		return "", ""
	}
	fora := protocol.PostureGuess{From: "203.0.113.9", How: protocol.GuessNetwork, Count: 20, Accounts: []string{"ana"}}
	if n, d := julga(); n != OK {
		t.Errorf("%s %s", n, d)
	}
	if n, d := julga(fora); n != Warn || d != "20 ou mais senhas erradas em 24 h pela rede, de 203.0.113.9 (ana)" {
		t.Errorf("%s %s", n, d)
	}
	fora.Many, fora.Unknown = true, true
	if n, d := julga(protocol.PostureGuess{How: protocol.GuessService, Count: 500}, fora); n != Bad || !strings.HasSuffix(d, "(ana e outras, contas que não existem)") {
		t.Errorf("%s %s", n, d)
	}
	if n, _ := julga(protocol.PostureGuess{How: protocol.GuessService, Count: 1000, Accounts: []string{"svc"}}); n != Warn {
		t.Errorf("daqui: %s", n)
	}
	for _, r := range Evaluate(protocol.Posture{OS: "windows"}, Machine{OS: "windows"}, Policy{}) {
		if r.Check.ID == Guesses {
			t.Errorf("agente anterior: %+v", r)
		}
	}
}
