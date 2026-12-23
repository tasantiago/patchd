package solve

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/uptime"
	"github.com/tasantiago/patchd/internal/vpn"
)

// VPNProbe é uma VPN deste computador, com o servidor dela visto daqui.
type VPNProbe struct {
	vpn.VPN
	Server   string        // o endereço conferido; vazio: não se sabe qual é
	Result   uptime.Result // Up: respondeu
	NameOnly bool          // ela usa UDP, que não responde a quem não é dela: só o nome foi conferido
	Means    string        // o que quer dizer o erro da última tentativa, e o que fazer (internal/errcode)
}

// label: como a pessoa a reconhece: "FortiClient", "Trabalho".
func (v VPNProbe) label() string {
	if v.Name != "" && v.Client == "Windows" {
		return v.Name
	}
	return v.Client
}

// about: o que quem atende quer saber da VPN.
func (v VPNProbe) about() string {
	s := v.Client
	if v.Name != "" {
		s += ", conexão " + v.Name
	}
	if v.Server != "" {
		s += ", servidor " + v.Server
	}
	switch {
	case v.Server == "":
	case v.Result.Reason != "":
		s += ": " + v.Result.Reason
	case v.NameOnly:
		s += ": usa UDP, e só o nome foi conferido"
	}
	return s
}

const (
	otherWay = "Tente pela internet do celular: se por ela a VPN conecta, é a sua internet que a barra."
	noVPN    = "Já a usou neste computador? Diga no chamado o nome do programa dela. Nunca usou? Peça à equipe de TI: ela instala e libera a sua conta."
)

// vpn: a VPN que não conecta. O caminho dela é a internet da pessoa, o servidor, o programa e, por fim, a senha.
func (j *judge) vpn() (fine string, try []string) {
	net, srv := (*protocol.DiagNetwork)(nil), (*protocol.DiagServer)(nil)
	if j.Net != nil {
		net, srv = j.Net.Network, j.Net.Server
	}
	reached := srv != nil && srv.OK
	if p := j.Site; p != nil && p.Until != nil {
		j.add(Bad, "A VPN está em manutenção programada até "+clockOf(*p.Until, j.Now, j.Loc), strings.TrimSpace(plannedByIT+p.Hint))
		return "", nil
	} else if p != nil && p.State == protocol.SystemDown { // a TI já sabe
		since := ""
		if p.Since != nil {
			since = " desde " + clockOf(*p.Since, j.Now, j.Loc)
		}
		j.add(Bad, "A VPN está fora do ar"+since+", para todo mundo", strings.TrimSpace("A equipe de TI já sabe: não precisa ligar. "+p.Hint))
		return "", nil
	}
	if net != nil && net.Gateway == "" && !reached {
		j.add(Bad, "Este computador está sem internet", "A VPN passa por ela. Ligue o Wi-Fi, ou veja se o cabo está bem encaixado, e tente de novo.")
		return "", nil
	}
	j.clock()
	for _, v := range j.VPNs {
		if v.Up {
			return j.connected(v, srv)
		}
	}
	inside := reached && !srv.Relay
	answers := slices.ContainsFunc(j.VPNs, VPNProbe.answers)
	if !reached && !answers && j.gated() {
		return "", nil
	}
	bad := Bad
	switch {
	case inside: // daqui de dentro, a VPN não responder é o normal
		bad = Warn
		j.add(Warn, "Este computador já fala com o servidor da TI", "Dentro da instituição a VPN não é necessária, e muitas vezes nem conecta. Está em casa? Veja abaixo o que mais foi conferido.")
	case answers: // uma responde: a que não responde pode ser uma antiga, que ninguém usa
		bad = Unknown
	}
	for _, v := range j.VPNs {
		if v.Stopped {
			state := bad
			if v.answers() && !inside { // é a que se usa, e o servidor está lá
				state = Bad
			}
			j.add(state, "O programa da VPN ("+v.Client+") está parado neste computador", "Reinicie o computador: ele volta sozinho. Se parar de novo, abra um chamado.").Note = v.about()
			continue
		}
		j.server(v, bad)
		if f := v.Last; f != nil {
			j.add(Warn, fmt.Sprintf("A última tentativa (%s, %s) parou no erro %d", v.label(), clockOf(f.At, j.Now, j.Loc), f.Code), v.Means).Note = v.about()
		}
	}
	for _, id := range []string{"conta", "senha"} { // só se é isto: fora da rede, o normal é não dar para conferir
		if x, ok := j.mine(id); ok && x.Level == protocol.MyAct {
			j.takeMine(id)
		}
	}
	switch {
	case j.VPNsErr != nil:
		j.add(Unknown, "Neste computador não dá para conferir a VPN", "Diga no chamado o nome do programa dela e a mensagem que ele mostrou.")
	case len(j.VPNs) == 0:
		j.add(Unknown, "Não achei nenhuma VPN neste computador", noVPN)
	case answers:
		fine = "O servidor da VPN responde a este computador: falta ela aceitar a sua conta"
	}
	return fine, []string{
		"Trocou a senha há pouco? A VPN costuma pedir a nova.",
		"O código do autenticador muda a cada 30 segundos: espere o próximo. A hora do celular precisa estar no automático.",
		"Em hotel, aeroporto ou café, abra um site qualquer antes: a rede pode pedir uma confirmação.",
		"Feche o programa da VPN e abra de novo, ou reinicie o computador.",
		otherWay,
	}
}

// connected: ela está ligada; o que não abre é outra coisa.
func (j *judge) connected(v VPNProbe, srv *protocol.DiagServer) (fine string, try []string) {
	j.add(OK, "A VPN está ligada ("+v.label()+")", "").Note = v.about()
	if srv != nil && !srv.OK {
		j.add(Warn, "A VPN está ligada, mas o servidor da TI não responde por ela", "Desligue a VPN, espere dez segundos e ligue de novo.")
	}
	return "A VPN está ligada: o problema deve ser no que você quer abrir", []string{
		"É um sistema, ou uma pasta? Confira " + other(Site) + ", ou " + other(Folder) + ".",
		"Ela cai de vez em quando? No Wi-Fi, chegue mais perto do ponto de acesso, ou use o cabo.",
		"Desligue a VPN, espere dez segundos e ligue de novo.",
	}
}

// answers: o servidor dela respondeu a este computador.
func (v VPNProbe) answers() bool {
	return v.Server != "" && !v.NameOnly && !slices.Contains([]string{uptime.StepName, uptime.StepConnect, uptime.StepBlocked}, v.Result.Step)
}

// server diz se o servidor da VPN atende este computador. bad: o que ele não responder quer dizer.
func (j *judge) server(v VPNProbe, bad string) {
	host := v.Server
	if i := strings.LastIndex(host, ":"); i > 0 && !strings.HasSuffix(host, "]") {
		host = host[:i]
	}
	state, title, do, fix := OK, "", "", ""
	switch step := v.Result.Step; {
	case v.Server == "":
		state, title = Unknown, "O programa da VPN ("+v.label()+") está neste computador, mas não dá para ver daqui o servidor dela"
	case step == uptime.StepName:
		state, title = bad, "Este computador não acha o servidor da VPN ("+host+")"
		do = "Abra um site qualquer. Não abriu? O problema é a sua internet. Abriu? O computador pode ter guardado uma resposta antiga. " + otherWay
		if j.Net != nil && j.Net.Server != nil && j.Net.Server.OK { // sem falar com a TI, a correção não tem como ser pedida
			fix = jobs.QuickFixDNS
		}
	case step == uptime.StepBlocked:
		state, title, do = bad, "Este computador não deixou a conexão com a VPN sair", "Quem barra é o firewall ou o antivírus daqui, e só a equipe de TI muda."
	case step == uptime.StepConnect:
		state, title = bad, "O servidor da VPN ("+host+") não respondeu"
		do = "Abra um site qualquer, para ver se a sua internet funciona. " + otherWay + " Por nenhuma das duas? O problema é no servidor: avise a equipe de TI."
	case v.NameOnly:
		state, title = Unknown, "O endereço da VPN ("+host+") existe, mas não dá para saber daqui se ela responde"
	default:
		title = "O servidor da VPN responde a este computador (" + host + ")"
	}
	if bad != Bad && state != OK { // não é isto que a impede: basta saber
		do, fix = "", ""
	}
	c := j.add(state, title, do)
	c.Fix, c.Note = fix, v.about()
}
