package solve

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/uptime"
	"github.com/tasantiago/patchd/internal/vpn"
)

func TestAVPNNaoConecta(t *testing.T) {
	forti := func(step, motivo string) VPNProbe {
		return VPNProbe{VPN: vpn.VPN{Client: "FortiClient", Name: "Trabalho"}, Server: "vpn.exemplo.org:10443", Result: uptime.Result{Up: step == "", Step: step, Reason: motivo}}
	}
	outra := VPNProbe{VPN: vpn.VPN{Client: "OpenVPN", Name: "antiga"}, Server: "velha.exemplo.org:443", Result: uptime.Result{Step: uptime.StepName}}
	udp := VPNProbe{VPN: vpn.VPN{Client: "Windows", Name: "Sede"}, Server: "vpn.exemplo.org", NameOnly: true, Result: uptime.Result{Up: true}}
	ligada, parada := forti("", ""), forti("", "")
	ligada.Up, parada.Stopped = true, true
	semServico := VPNProbe{VPN: vpn.VPN{Client: "GlobalProtect", Stopped: true}}
	errou := udp
	errou.Last, errou.Means = &vpn.Failure{At: agora.Add(-14 * 60 * 60 * 1e9), Code: 691}, "A VPN não aceitou o usuário ou a senha. Confira o usuário e a senha."
	lista := func(l ...VPNProbe) []VPNProbe { return l }
	casa, dentro := rede(semServidor), rede(nil)
	pelaRele := rede(func(n *protocol.MyNetwork) { n.Server.Relay = true })
	desde := agora.Add(-30 * 60 * 1e9)
	volta := agora.Add(60 * 60 * 1e9)
	confere(t, VPN, []caso{
		{nome: "o servidor responde", e: Evidence{Net: casa, VPNs: lista(forti("", ""))}, estado: OK, cabeca: "falta ela aceitar a sua conta", tem: []string{"ok: O servidor da VPN responde a este computador (vpn.exemplo.org)", "autenticador", "internet do celular"}, naoTem: []string{"ligue a VPN", "Dentro da instituição"}},
		{nome: "o servidor não responde", e: Evidence{Net: casa, VPNs: lista(forti(uptime.StepConnect, "não respondeu em 10 segundos"))}, estado: Bad, cabeca: "O servidor da VPN (vpn.exemplo.org) não respondeu", tem: []string{"Abra um site qualquer", "internet do celular"}},
		{nome: "não acha o nome, de casa", e: Evidence{Net: casa, VPNs: lista(forti(uptime.StepName, ""))}, estado: Bad, cabeca: "não acha o servidor da VPN"},
		{nome: "não acha o nome, com a TI ao alcance", e: Evidence{Net: pelaRele, VPNs: lista(forti(uptime.StepName, ""))}, estado: Bad, cabeca: "não acha o servidor da VPN", correca: jobs.QuickFixDNS},
		{nome: "o firewall daqui", e: Evidence{Net: casa, VPNs: lista(forti(uptime.StepBlocked, ""))}, estado: Bad, cabeca: "não deixou a conexão com a VPN sair"},
		{nome: "o certificado do portal é outro assunto", e: Evidence{Net: casa, VPNs: lista(forti(uptime.StepSecure, ""))}, estado: OK, cabeca: "falta ela aceitar"},
		{nome: "por UDP, não se sabe", e: Evidence{Net: casa, VPNs: lista(udp)}, estado: Unknown, cabeca: "existe, mas não dá para saber"},
		{nome: "a senha, na última vez", e: Evidence{Net: casa, VPNs: lista(errou)}, estado: Warn, cabeca: "A última tentativa (Sede, 22/12 19:41) parou no erro 691", tem: []string{"não aceitou o usuário ou a senha"}},
		{nome: "sem internet", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Gateway = ""; semServidor(n) }), VPNs: lista(forti(uptime.StepName, ""))}, estado: Bad, cabeca: "sem internet", naoTem: []string{"não acha o servidor"}},
		{nome: "já está dentro", e: Evidence{Net: dentro, VPNs: lista(forti(uptime.StepConnect, ""))}, estado: Warn, cabeca: "já fala com o servidor da TI", tem: []string{"não é necessária", "atencao: O servidor da VPN (vpn.exemplo.org) não respondeu"}},
		{nome: "já está ligada", e: Evidence{Net: dentro, VPNs: lista(outra, ligada)}, estado: OK, cabeca: "A VPN está ligada: o problema deve ser no que você quer abrir", naoTem: []string{"velha", "não é necessária"}},
		{nome: "ligada, e nada responde", e: Evidence{Net: casa, VPNs: lista(ligada)}, estado: Warn, cabeca: "não responde por ela"},
		{nome: "o programa parou", e: Evidence{Net: casa, VPNs: lista(parada)}, estado: Bad, cabeca: "O programa da VPN (FortiClient) está parado", tem: []string{"Reinicie o computador"}},
		{nome: "o programa que ninguém usa parou", e: Evidence{Net: casa, VPNs: lista(forti("", ""), semServico)}, estado: OK, cabeca: "falta ela aceitar", tem: []string{"nao-sei: O programa da VPN (GlobalProtect) está parado"}},
		{nome: "a antiga não responde, e a de agora sim", e: Evidence{Net: casa, VPNs: lista(outra, forti("", ""))}, estado: OK, cabeca: "falta ela aceitar", tem: []string{"nao-sei: Este computador não acha o servidor da VPN (velha.exemplo.org)"}},
		{nome: "o programa sem servidor", e: Evidence{Net: casa, VPNs: lista(VPNProbe{VPN: vpn.VPN{Client: "Check Point"}})}, estado: Unknown, cabeca: "O programa da VPN (Check Point) está neste computador, mas"},
		{nome: "nenhuma", e: Evidence{Net: casa}, estado: Unknown, cabeca: "Não achei nenhuma VPN", tem: []string{"Peça à equipe de TI"}},
		{nome: "não dá para ler", e: Evidence{Net: casa, VPNsErr: vpn.ErrUnknown}, estado: Unknown, cabeca: "não dá para conferir a VPN", naoTem: []string{"Não achei"}},
		{nome: "fora para todo mundo", e: Evidence{Net: casa, VPNs: lista(forti(uptime.StepConnect, "")), Site: &SiteProbe{Name: "VPN", State: protocol.SystemDown, Since: &desde, Hint: "Use o portal web."}}, estado: Bad, cabeca: "A VPN está fora do ar desde 09:11, para todo mundo", tem: []string{"não precisa ligar. Use o portal web."}, naoTem: []string{"não respondeu"}},
		{nome: "em manutenção", e: Evidence{Net: casa, VPNs: lista(forti(uptime.StepConnect, "")), Site: &SiteProbe{Name: "VPN", State: protocol.SystemDown, Since: &desde, Until: &volta, Hint: "Volta à noite."}}, estado: Bad, cabeca: "A VPN está em manutenção programada até ", tem: []string{"não precisa ligar. Volta à noite."}, naoTem: []string{"não respondeu", "fora do ar"}},
		{nome: "no ar para a TI", e: Evidence{Net: casa, VPNs: lista(forti("", "")), Site: &SiteProbe{Name: "VPN", State: protocol.SystemUp}}, estado: OK, cabeca: "falta ela aceitar"},
		{nome: "o relógio", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Server.Relay = true; atrasado(-4000)(n) }), VPNs: lista(forti("", ""))}, estado: Bad, cabeca: "atrasado", correca: jobs.QuickFixClock},
		{nome: "a senha venceu", e: Evidence{Net: pelaRele, VPNs: lista(forti("", "")), Mine: []protocol.MyItem{{ID: "senha", Level: protocol.MyAct, Title: "Sua senha venceu", Do: "Troque."}, {ID: "conta", Level: protocol.MyFine, Title: "x"}}}, estado: Bad, cabeca: "Sua senha venceu"},
		{nome: "sem leitura da rede", e: Evidence{VPNs: lista(forti("", ""))}, estado: OK, cabeca: "falta ela aceitar"},
		{nome: "no hotel", e: Evidence{Net: acha(protocol.DiagInternetPortal, semServidor), VPNs: lista(forti(uptime.StepConnect, ""))}, estado: Bad, cabeca: "Esta rede pede uma confirmação", naoTem: []string{"não respondeu"}},
		{nome: "a operadora caiu", e: Evidence{Net: acha(protocol.DiagInternetNone, semServidor), VPNs: lista(forti(uptime.StepName, ""))}, estado: Bad, cabeca: "ela está sem internet", naoTem: []string{"não acha o servidor"}},
		{nome: "o servidor dela responde: o sistema se enganou", e: Evidence{Net: acha(protocol.DiagInternetNone, semServidor), VPNs: lista(forti("", ""))}, estado: OK, cabeca: "falta ela aceitar"},
	})
	// O chamado leva o que quem atende precisa: o programa, a conexão, o servidor e o motivo.
	r := Judge(VPN, Evidence{Now: agora, Loc: agora.Location(), Net: casa, VPNs: lista(forti(uptime.StepConnect, "recusou a conexão: o serviço parece parado"), udp)})
	if s := r.Text(agora.Location()); !strings.Contains(s, "A VPN não conecta\n") || !strings.Contains(s, "(FortiClient, conexão Trabalho, servidor vpn.exemplo.org:10443: recusou a conexão: o serviço parece parado)") ||
		!strings.Contains(s, "(Windows, conexão Sede, servidor vpn.exemplo.org: usa UDP, e só o nome foi conferido)") {
		t.Error(s)
	}
	if v := (VPNProbe{VPN: vpn.VPN{Client: "OpenVPN"}, Server: "[2001:db8::1]:443"}); !strings.Contains(Judge(VPN, Evidence{Now: agora, Net: casa, VPNs: lista(v)}).Checks[0].Title, "([2001:db8::1])") {
		t.Error("IPv6")
	}
	if l := Find("a vpn não conecta em casa"); len(l) == 0 || l[0].ID != VPN {
		t.Errorf("%+v", l)
	}
}
