package protocol

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// CapabilityBoot (docs/bios-inicializacao.md): o agente reordena a inicialização da placa (job bios_boot) e escolhe por onde o computador inicia só na
// próxima vez (job reboot com "partida:"). Os anteriores recusam os dois.
const CapabilityBoot = "partida-v1"

// BootConfig é a ordem de inicialização da placa, pelas variáveis da UEFI. nil no Firmware: não lida (modo antigo, ou agente anterior).
type BootConfig struct {
	Entries []BootEntry `json:"entries"`           // na ordem em que a placa tenta
	Current string      `json:"current,omitempty"` // a entrada que iniciou o sistema desta vez
}

// BootEntry é uma entrada.
type BootEntry struct {
	ID   string `json:"id"` // quatro dígitos hexadecimais, como a UEFI a chama (Boot0003)
	Name string `json:"name"`
	Kind string `json:"kind"`          // um dos BootKinds
	Off  bool   `json:"off,omitempty"` // desligada: a placa a pula
}

// Tipos de entrada: o que ela inicia.
const (
	BootDisk     = "disco"
	BootUSB      = "usb"
	BootNetwork  = "rede"
	BootOptical  = "dvd"
	BootFirmware = "placa" // um programa da própria placa: a tela da BIOS, o diagnóstico
	BootOther    = "outro"
)

// BootKinds são os tipos aceitos.
var BootKinds = []string{BootDisk, BootUSB, BootNetwork, BootOptical, BootFirmware, BootOther}

// Limites.
const (
	MaxBootEntries = 64
	MaxBootName    = 120
)

var bootIDPattern = regexp.MustCompile(`^[0-9A-F]{4}$`)

func (c *BootConfig) check() error {
	if c == nil {
		return nil
	}
	if len(c.Entries) == 0 || len(c.Entries) > MaxBootEntries {
		return fmt.Errorf("inicialização da placa: de 1 a %d entradas", MaxBootEntries)
	}
	if c.Current != "" && !bootIDPattern.MatchString(c.Current) {
		return fmt.Errorf("inicialização da placa: entrada atual fora do formato")
	}
	seen := map[string]bool{}
	for _, e := range c.Entries {
		switch {
		case !bootIDPattern.MatchString(e.ID) || seen[e.ID]:
			return fmt.Errorf("inicialização da placa: entrada %q repetida ou fora do formato", e.ID)
		case !slices.Contains(BootKinds, e.Kind):
			return fmt.Errorf("inicialização da placa: tipo desconhecido %q", e.Kind)
		case len(e.Name) > MaxBootName || strings.ContainsFunc(e.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }):
			return fmt.Errorf("inicialização da placa: nome longo demais ou com caractere de controle")
		}
		seen[e.ID] = true
	}
	return nil
}
