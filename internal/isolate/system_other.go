//go:build !linux && !windows

package isolate

// No macOS, o pf é do sistema (o compartilhamento de internet e as VPNs o usam) e a troca de regras
// não foi testada numa máquina de verdade: por enquanto, o agente não oferece o isolamento.
func newFirewall() firewall { return nil }

func refusedHere(error) bool { return false }

func noRouteHere(error) bool { return false }
