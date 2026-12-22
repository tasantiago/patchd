package isolate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
)

// No Windows, regras de bloqueio no firewall do próprio sistema. O bloqueio vence qualquer regra
// que libera, então nada do que já existe precisa mudar, e desfazer é apagar as nossas. Elas ficam
// depois do reinício. O código compila em todo sistema, para ser testado em qualquer um.

// RuleName: o nome de todas as regras. Uma linha apaga todas, mesmo sem o agente:
// netsh advfirewall firewall delete rule name="patchd-isolamento"
const RuleName = "patchd-isolamento"

// winProfile: o firewall numa rede (domínio, particular, pública).
type winProfile struct {
	Name      string // como o netsh chama: domainprofile, privateprofile, publicprofile
	Off       bool   // desligado
	OffByGPO  bool   // e é uma política de grupo que o mantém assim
	OnlyByGPO bool   // a política manda ignorar as regras locais: as nossas não valeriam
}

type winFirewall struct {
	run      platform.Runner
	netsh    string
	enable   string // "yes"; o teste no Windows de verdade cria as regras desligadas
	profiles func() ([]winProfile, error)
	// role recusa a máquina que não pode ficar sem rede (o controlador de domínio); "" se pode.
	role func() string
}

func (w winFirewall) Refusal() string {
	if why := w.role(); why != "" {
		return why
	}
	ps, err := w.profiles()
	if err != nil {
		return "não deu para ler o firewall do Windows: " + err.Error()
	}
	for _, p := range ps {
		switch {
		case p.OnlyByGPO:
			return "uma política de grupo manda o firewall ignorar as regras locais: o isolamento não valeria"
		case p.OffByGPO:
			return "uma política de grupo mantém o firewall desligado: o isolamento não valeria"
		}
	}
	return ""
}

// winRules: os argumentos de cada regra, sem o "advfirewall firewall add rule name=...".
func winRules(p Plan) [][]string {
	addrs, tcp := p.ports()
	rules := [][]string{
		// Ninguém entra. O UDP deixa passar só a resposta do DHCP (68 e 546).
		{"dir=in", "action=block", "protocol=TCP"},
		{"dir=in", "action=block", "protocol=UDP", "localport=" + otherPorts(68, 546)},
	}
	others := strings.Join(otherAddrs(addrs), ",")
	rules = append(rules,
		[]string{"dir=out", "action=block", "protocol=TCP", "remoteip=" + others},
		[]string{"dir=out", "action=block", "protocol=UDP", "remoteip=" + strings.Join(otherAddrs(p.DNS), ","), "remoteport=" + otherPorts(67, 547)})
	// Nos que continuam: só as portas de cada um.
	groups := map[string][]string{}
	var order []string
	for _, a := range addrs {
		ports := otherPorts(tcp[a]...)
		if _, ok := groups[ports]; !ok {
			order = append(order, ports)
		}
		groups[ports] = append(groups[ports], a.String())
	}
	for _, ports := range order {
		rules = append(rules, []string{"dir=out", "action=block", "protocol=TCP", "remoteip=" + strings.Join(groups[ports], ","), "remoteport=" + ports})
	}
	if len(p.DNS) > 0 {
		var dns []string
		for _, a := range p.DNS {
			dns = append(dns, a.String())
		}
		rules = append(rules, []string{"dir=out", "action=block", "protocol=UDP", "remoteip=" + strings.Join(dns, ","), "remoteport=" + otherPorts(53, 67, 547)})
	}
	return rules
}

// Apply põe as regras novas antes de tirar as anteriores: na troca, a máquina não fica solta. As
// duas levas têm o mesmo nome, e o netsh só apaga por nome: por isso a leva nova entra com um nome
// provisório, e no fim troca de nome.
func (w winFirewall) Apply(ctx context.Context, p Plan) (undo []string, err error) {
	ps, err := w.profiles()
	if err != nil {
		return nil, err
	}
	const next = RuleName + "-novo"
	if err := w.delete(ctx, next); err != nil { // sobra de uma queda no meio
		return nil, err
	}
	for _, r := range winRules(p) {
		args := append([]string{"advfirewall", "firewall", "add", "rule", "name=" + next, "profile=any", "enable=" + w.enable}, r...)
		if _, err := w.run.Run(ctx, w.netsh, args...); err != nil {
			return nil, errors.Join(fmt.Errorf("criar a regra do firewall: %w", err), w.delete(ctx, next))
		}
	}
	for _, x := range ps { // com o firewall desligado, as regras não valem
		if !x.Off {
			continue
		}
		if _, err := w.run.Run(ctx, w.netsh, "advfirewall", "set", x.Name, "state", "on"); err != nil {
			return undo, fmt.Errorf("ligar o firewall: %w", err)
		}
		undo = append(undo, x.Name)
	}
	if err := w.delete(ctx, RuleName); err != nil {
		return undo, err
	}
	if _, err := w.run.Run(ctx, w.netsh, "advfirewall", "firewall", "set", "rule", "name="+next, "new", "name="+RuleName); err != nil {
		return undo, fmt.Errorf("nomear as regras do firewall: %w", err)
	}
	return undo, nil
}

func (w winFirewall) Remove(ctx context.Context, undo []string) error {
	errs := []error{w.delete(ctx, RuleName), w.delete(ctx, RuleName+"-novo")}
	for _, name := range undo { // o que estava desligado volta como estava
		if !slices.Contains([]string{"domainprofile", "privateprofile", "publicprofile"}, name) {
			continue
		}
		if _, err := w.run.Run(ctx, w.netsh, "advfirewall", "set", name, "state", "off"); err != nil {
			errs = append(errs, fmt.Errorf("devolver o firewall a como estava: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Active: as regras estão no firewall. O netsh sai com erro quando nenhuma tem o nome.
func (w winFirewall) Active(ctx context.Context) bool {
	_, err := w.run.Run(ctx, w.netsh, "advfirewall", "firewall", "show", "rule", "name="+RuleName)
	return err == nil
}

// delete apaga as regras do nome; nenhuma com ele não é erro.
func (w winFirewall) delete(ctx context.Context, name string) error {
	if _, err := w.run.Run(ctx, w.netsh, "advfirewall", "firewall", "show", "rule", "name="+name); err != nil {
		return nil //nolint:nilerr // não há regra com este nome
	}
	if _, err := w.run.Run(ctx, w.netsh, "advfirewall", "firewall", "delete", "rule", "name="+name); err != nil {
		return fmt.Errorf("apagar as regras do firewall: %w", err)
	}
	return nil
}
