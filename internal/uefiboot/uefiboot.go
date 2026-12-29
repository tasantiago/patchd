// Package uefiboot lê e reordena a inicialização da placa pelas variáveis da UEFI (BootOrder, BootNext, Boot####), iguais em qualquer fabricante
// (docs/bios-inicializacao.md). Só reordena o que a placa já tem, ou escolhe uma entrada para a próxima partida: nunca cria, altera nem apaga uma entrada.
package uefiboot

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/protocol"
)

// GUID das variáveis da UEFI, e os atributos com que elas são gravadas (permanente, acessível na partida e no sistema).
const (
	GUID       = "8be4df61-93ca-11d2-aa0d-00e098032b8c"
	Attributes = 7
)

// MaxEntries: uma placa com mais entradas que isso não é lida.
const MaxEntries = protocol.MaxBootEntries

// Vars são as variáveis da placa. Read devolve fs.ErrNotExist quando a variável não existe.
type Vars interface {
	Read(name string) ([]byte, error)
	Write(name string, value []byte) error
	Delete(name string) error
}

// ErrChanged: a placa já não é a que o painel mostrava.
var ErrChanged = errors.New("as entradas de inicialização da placa mudaram")

func varName(id uint16) string { return fmt.Sprintf("Boot%04X", id) }

func words(b []byte) []uint16 {
	out := make([]uint16, 0, len(b)/2)
	for ; len(b) >= 2; b = b[2:] {
		out = append(out, binary.LittleEndian.Uint16(b))
	}
	return out
}

func bytesOf(ids ...uint16) []byte {
	var b []byte
	for _, id := range ids {
		b = binary.LittleEndian.AppendUint16(b, id)
	}
	return b
}

// Read lê a ordem da placa. nil, sem erro: não há o que ler (a placa não tem ordem gravada).
func Read(v Vars) (*protocol.BootConfig, error) {
	raw, err := v.Read("BootOrder")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	ids := words(raw)
	if len(ids) == 0 || len(ids) > MaxEntries {
		return nil, nil
	}
	c := &protocol.BootConfig{}
	for _, id := range ids {
		b, err := v.Read(varName(id))
		if errors.Is(err, fs.ErrNotExist) {
			continue // a ordem cita uma entrada que já não existe: a placa a pula
		} else if err != nil {
			return nil, err
		}
		e, ok := parseEntry(b)
		if !ok {
			e = protocol.BootEntry{Kind: protocol.BootOther}
		}
		e.ID = fmt.Sprintf("%04X", id)
		if slices.ContainsFunc(c.Entries, func(o protocol.BootEntry) bool { return o.ID == e.ID }) {
			continue
		}
		c.Entries = append(c.Entries, e)
	}
	if len(c.Entries) == 0 {
		return nil, nil
	}
	if b, err := v.Read("BootCurrent"); err == nil && len(b) >= 2 {
		c.Current = fmt.Sprintf("%04X", binary.LittleEndian.Uint16(b))
	}
	return c, nil
}

// parseEntry lê uma EFI_LOAD_OPTION: atributos, tamanho do caminho, a descrição em UTF-16 e o caminho do dispositivo.
func parseEntry(b []byte) (protocol.BootEntry, bool) {
	var e protocol.BootEntry
	if len(b) < 8 {
		return e, false
	}
	attr, pathLen := binary.LittleEndian.Uint32(b), int(binary.LittleEndian.Uint16(b[4:]))
	b = b[6:]
	end := -1
	for i := 0; i+1 < len(b); i += 2 {
		if b[i] == 0 && b[i+1] == 0 {
			end = i
			break
		}
	}
	if end < 0 {
		return e, false
	}
	e.Name = cleanName(string(utf16.Decode(words(b[:end]))))
	path := b[end+2:]
	if pathLen < len(path) {
		path = path[:pathLen]
	}
	e.Off = attr&1 == 0 // sem LOAD_OPTION_ACTIVE, a placa pula a entrada
	e.Kind = kindOf(e.Name, path)
	if attr&0x1f00 != 0 || attr&8 != 0 { // um programa da própria placa (a tela da BIOS, o diagnóstico), ou uma entrada escondida
		e.Kind = protocol.BootFirmware
	}
	return e, true
}

// cleanName: o protocolo não aceita caracteres de controle nem nomes longos.
func cleanName(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0xfffd {
			return -1
		}
		return r
	}, s))
	for len(s) > protocol.MaxBootName {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:len(r)-1]))
	}
	return s
}

// kindOf: o que a entrada inicia. O caminho do dispositivo decide; onde ele não diz (entradas genéricas da Lenovo e da HP, por exemplo), o nome.
func kindOf(name string, path []byte) string {
	var usb, net, cd, disk, firmware bool
	for len(path) >= 4 {
		typ, sub, n := path[0], path[1], int(binary.LittleEndian.Uint16(path[2:]))
		if n < 4 || n > len(path) || typ == 0x7f {
			break
		}
		node := path[4:n]
		switch {
		case typ == 3 && slices.Contains([]byte{0x05, 0x0f, 0x10}, sub):
			usb = true
		case typ == 3 && slices.Contains([]byte{0x0b, 0x0c, 0x0d, 0x18}, sub): // MAC, IPv4, IPv6, URI
			net = true
		case typ == 3 && slices.Contains([]byte{0x01, 0x02, 0x12, 0x16, 0x17, 0x1d}, sub): // ATAPI, SCSI, SATA, SAS, NVMe, eMMC
			disk = true
		case typ == 4 && sub == 1:
			disk = true
		case typ == 4 && sub == 2:
			cd = true
		case typ == 4 && (sub == 6 || sub == 7 || sub == 8): // um programa gravado na própria placa
			firmware = true
		case typ == 5 && len(node) >= 2: // as entradas do modo antigo
			switch binary.LittleEndian.Uint16(node) {
			case 2:
				disk = true
			case 3:
				cd = true
			case 5:
				usb = true
			case 6, 0x80:
				net = true
			}
		}
		path = path[n:]
	}
	low := strings.ToLower(name)
	has := func(l ...string) bool {
		return slices.ContainsFunc(l, func(s string) bool { return strings.Contains(low, s) })
	}
	optical := has("dvd", "cd-rom", "cdrom", "cd/dvd", "optical")
	switch {
	case usb && (cd || optical):
		return protocol.BootOptical
	case usb:
		return protocol.BootUSB
	case net:
		return protocol.BootNetwork
	case cd || optical:
		return protocol.BootOptical
	case disk && !has("usb"):
		return protocol.BootDisk
	case has("usb"):
		return protocol.BootUSB
	case firmware && !has("pxe", "network", "ipv4", "ipv6"):
		return protocol.BootFirmware
	case has("pxe", "network", "ipv4", "ipv6", "http boot", "ethernet", " lan"):
		return protocol.BootNetwork
	case has("windows boot manager", "nvme", "ssd", "hdd", "hard drive", "hard disk", "ubuntu", "fedora", "red hat", "debian"):
		return protocol.BootDisk
	}
	return protocol.BootOther
}

// Ref é como o painel cita uma entrada: o número e o tipo. O número sozinho pode ter passado a outra entrada desde o último inventário.
func Ref(e protocol.BootEntry) string { return e.ID + ":" + e.Kind }

// ValidRef diz se o texto cita uma entrada.
func ValidRef(s string) bool {
	id, kind, ok := strings.Cut(s, ":")
	if _, err := strconv.ParseUint(id, 16, 16); !ok || err != nil || len(id) != 4 || id != strings.ToUpper(id) {
		return false
	}
	return slices.Contains(protocol.BootKinds, kind)
}

func find(c *protocol.BootConfig, ref string) (protocol.BootEntry, bool) {
	i := slices.IndexFunc(c.Entries, func(e protocol.BootEntry) bool { return Ref(e) == ref })
	if i < 0 {
		return protocol.BootEntry{}, false
	}
	return c.Entries[i], true
}

// First devolve as entradas com as de um tipo na frente, na ordem em que estavam. Pôr o disco na frente também manda o pen drive, o DVD e a rede para o
// fim: uma entrada de tipo desconhecido fica no meio, onde não atrapalha o disco.
func First(entries []protocol.BootEntry, kind string) []protocol.BootEntry {
	rank := func(e protocol.BootEntry) int {
		switch {
		case e.Kind == kind:
			return 0
		case kind == protocol.BootDisk && External(e.Kind):
			return 2
		}
		return 1
	}
	out := slices.Clone(entries)
	slices.SortStableFunc(out, func(x, y protocol.BootEntry) int { return rank(x) - rank(y) })
	return out
}

// External: inicia por algo de fora do computador.
func External(kind string) bool {
	return kind == protocol.BootUSB || kind == protocol.BootNetwork || kind == protocol.BootOptical
}

// DiskFirst diz se o computador tenta o disco antes de qualquer coisa de fora. known falso: a placa não mostra um disco.
func DiskFirst(c *protocol.BootConfig) (ok, known bool) {
	if c == nil {
		return false, false
	}
	ok = true
	for _, e := range c.Entries {
		switch {
		case e.Off:
		case e.Kind == protocol.BootDisk:
			return ok, true
		case External(e.Kind):
			ok = false
		}
	}
	return false, false
}

func same(x, y []protocol.BootEntry) bool {
	return slices.EqualFunc(x, y, func(a, b protocol.BootEntry) bool { return a.ID == b.ID })
}

// Plan resolve o pedido contra a placa de agora: refs são todas as entradas, na ordem pedida; ou first, o tipo que vai na frente.
func Plan(c *protocol.BootConfig, refs []string, first string) ([]protocol.BootEntry, error) {
	if c == nil {
		return nil, errors.New("a placa não mostra a ordem de inicialização")
	}
	if first != "" {
		if !slices.ContainsFunc(c.Entries, func(e protocol.BootEntry) bool { return e.Kind == first && !e.Off }) {
			return nil, fmt.Errorf("a placa não tem uma entrada de %s", KindLabel(first))
		}
		return First(c.Entries, first), nil
	}
	if len(refs) != len(c.Entries) {
		return nil, ErrChanged
	}
	var out []protocol.BootEntry
	for _, ref := range refs {
		e, ok := find(c, ref)
		if !ok || slices.ContainsFunc(out, func(o protocol.BootEntry) bool { return o.ID == e.ID }) {
			return nil, ErrChanged
		}
		out = append(out, e)
	}
	if stops(out) > stops(c.Entries) {
		return nil, ErrStops
	}
	return out, nil
}

// ErrStops: a ordem pedida deixaria o computador parado numa tela da própria placa.
var ErrStops = errors.New("uma tela da própria placa ficaria antes do disco, e o computador pararia nela em vez de iniciar")

// stops conta as entradas da própria placa (a tela da BIOS, um shell) que vêm antes do disco. Uma delas no topo não falha e segue, como um pen drive ausente: ela abre, e
// o computador fica ali até alguém ir até ele.
func stops(l []protocol.BootEntry) (n int) {
	for _, e := range l {
		switch {
		case e.Off:
		case e.Kind == protocol.BootDisk:
			return n
		case e.Kind == protocol.BootFirmware:
			n++
		}
	}
	return n
}

// SetOrder grava a ordem e a lê de volta. before roda antes da gravação, só quando há o que mudar. changed falso: já estava assim.
func SetOrder(v Vars, refs []string, first string, before func() error) (now []protocol.BootEntry, changed bool, err error) {
	c, err := Read(v)
	if err != nil {
		return nil, false, err
	}
	want, err := Plan(c, refs, first)
	if err != nil {
		return nil, false, err
	}
	if same(want, c.Entries) {
		return want, false, nil
	}
	if err := before(); err != nil {
		return nil, false, err
	}
	var ids []uint16
	for _, e := range want {
		n, _ := strconv.ParseUint(e.ID, 16, 16)
		ids = append(ids, uint16(n)) // #nosec G115 -- 16 bits, conferidos pelo ParseUint
	}
	// O que a ordem cita e a placa já não tem vai para o fim, como estava: não é este o lugar de limpar.
	raw, err := v.Read("BootOrder")
	if err != nil {
		return nil, false, err
	}
	for _, id := range words(raw) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if err := v.Write("BootOrder", bytesOf(ids...)); err != nil {
		return nil, false, err
	}
	after, err := Read(v)
	if err != nil {
		return nil, true, err
	}
	if after == nil || !same(want, after.Entries) {
		return nil, true, errors.New("a placa aceitou a gravação, mas continua com outra ordem")
	}
	return after.Entries, true, nil
}

// Pick acha a entrada da próxima partida: pela citação ("0003:usb") ou só pelo tipo ("usb"), a primeira da ordem.
func Pick(c *protocol.BootConfig, target string) (protocol.BootEntry, error) {
	if c == nil {
		return protocol.BootEntry{}, errors.New("a placa não mostra a ordem de inicialização")
	}
	if strings.Contains(target, ":") {
		e, ok := find(c, target)
		if !ok {
			return e, ErrChanged
		}
		return e, nil
	}
	for _, e := range c.Entries {
		if e.Kind == target && !e.Off {
			return e, nil
		}
	}
	return protocol.BootEntry{}, fmt.Errorf("a placa não tem uma entrada de %s", KindLabel(target))
}

// SetNext escolhe a entrada só da próxima partida. A placa apaga a escolha ao usá-la.
func SetNext(v Vars, target string) (protocol.BootEntry, error) {
	c, err := Read(v)
	if err != nil {
		return protocol.BootEntry{}, err
	}
	e, err := Pick(c, target)
	if err != nil {
		return e, err
	}
	if e.Kind == protocol.BootFirmware {
		return e, ErrStops
	}
	n, _ := strconv.ParseUint(e.ID, 16, 16)
	return e, v.Write("BootNext", bytesOf(uint16(n))) // #nosec G115 -- 16 bits, conferidos pelo ParseUint
}

// ClearNext desfaz o SetNext.
func ClearNext(v Vars) error {
	if err := v.Delete("BootNext"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// KindLabel é o tipo, como a pessoa lê.
func KindLabel(kind string) string {
	switch kind {
	case protocol.BootDisk:
		return "disco interno"
	case protocol.BootUSB:
		return "pen drive"
	case protocol.BootNetwork:
		return "rede"
	case protocol.BootOptical:
		return "CD ou DVD"
	case protocol.BootFirmware:
		return "ferramenta da placa"
	}
	return "outro"
}

// Names: as entradas numa linha, para o resultado e a trilha.
func Names(l []protocol.BootEntry) string {
	var s []string
	for _, e := range l {
		n := e.Name
		if n == "" {
			n = "entrada " + e.ID
		}
		s = append(s, n)
	}
	return strings.Join(s, " → ")
}
