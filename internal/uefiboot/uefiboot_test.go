package uefiboot

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/protocol"
)

// memoria é uma placa de teste.
type memoria struct {
	v       map[string][]byte
	escrita []string
	teimosa bool // aceita a gravação e não muda nada
	falha   error
}

func (m *memoria) Read(n string) ([]byte, error) {
	b, ok := m.v[n]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return b, nil
}

func (m *memoria) Write(n string, b []byte) error {
	m.escrita = append(m.escrita, n)
	if m.falha != nil {
		return m.falha
	}
	if !m.teimosa {
		m.v[n] = slices.Clone(b)
	}
	return nil
}

func (m *memoria) Delete(n string) error {
	if _, ok := m.v[n]; !ok {
		return fs.ErrNotExist
	}
	delete(m.v, n)
	return nil
}

// no monta um nó do caminho do dispositivo.
func no(tipo, sub byte, dados ...byte) []byte {
	return append([]byte{tipo, sub, byte(4 + len(dados)), 0}, dados...)
}

var fim = no(0x7f, 0xff)

func opcao(attr uint32, nome string, nos ...[]byte) []byte {
	caminho := slices.Concat(append(nos, fim)...)
	b := binary.LittleEndian.AppendUint32(nil, attr)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(caminho)))
	for _, u := range append(utf16.Encode([]rune(nome)), 0) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return append(append(b, caminho...), "dados do carregador"...)
}

var (
	pci   = no(1, 1, 0, 0)
	hd    = no(4, 1, make([]byte, 38)...)
	arq   = no(4, 4, 'x', 0, 0, 0)
	usb   = no(3, 5, 1, 0)
	mac   = no(3, 0x0b, make([]byte, 33)...)
	ip4   = no(3, 0x0c, make([]byte, 23)...)
	nvme  = no(3, 0x17, make([]byte, 12)...)
	cdrom = no(4, 2, make([]byte, 20)...)
	fv    = no(4, 7, make([]byte, 16)...)
	fvarq = no(4, 6, make([]byte, 16)...)
)

func placa() *memoria {
	return &memoria{v: map[string][]byte{
		"BootOrder":   bytesOf(3, 5, 0, 9, 1),
		"BootCurrent": bytesOf(0),
		"Boot0000":    opcao(1, "Windows Boot Manager", hd, arq),
		"Boot0001":    opcao(0x101, "Enter Setup", fv, fvarq),
		"Boot0003":    opcao(1, "UEFI: Pendrive de Teste", pci, usb),
		"Boot0005":    opcao(1, "PXE IPv4", pci, mac, ip4),
	}} // a 0009 está na ordem, e não existe
}

func ids(l []protocol.BootEntry) string {
	var s []string
	for _, e := range l {
		s = append(s, Ref(e))
	}
	return strings.Join(s, " ")
}

func TestLeAOrdemDaPlaca(t *testing.T) {
	c, err := Read(placa())
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(c.Entries); got != "0003:usb 0005:rede 0000:disco 0001:placa" || c.Current != "0000" || c.Entries[2].Name != "Windows Boot Manager" || c.Entries[2].Off {
		t.Errorf("%s · %+v", got, c)
	}
	f := protocol.Firmware{Mode: protocol.FirmwareUEFI, Boot: c}
	if err := f.Check(); err != nil {
		t.Errorf("o servidor recusaria: %v", err)
	}
	// Sem ordem gravada, vazia, ou grande demais: não há o que dizer, e não é erro.
	for nome, m := range map[string]*memoria{"sem": {v: map[string][]byte{}}, "vazia": {v: map[string][]byte{"BootOrder": {}}}, "só o que não existe": {v: map[string][]byte{"BootOrder": bytesOf(7)}},
		"enorme": {v: map[string][]byte{"BootOrder": make([]byte, 2*(MaxEntries+1))}}} {
		if c, err := Read(m); c != nil || err != nil {
			t.Errorf("%s: %+v %v", nome, c, err)
		}
	}
}

func TestTipoDaEntrada(t *testing.T) {
	generico := no(3, 10, make([]byte, 16)...) // um nó do fabricante
	for _, c := range []struct {
		quer, nome string
		attr       uint32
		nos        [][]byte
	}{
		{"disco", "Windows Boot Manager", 1, [][]byte{hd, arq}},
		{"disco", "Samsung SSD", 1, [][]byte{pci, nvme}},
		{"usb", "Qualquer nome", 1, [][]byte{pci, usb}},
		{"usb", "USB HDD:", 1, [][]byte{generico}}, // Lenovo: a entrada genérica
		{"dvd", "USB CD/DVD", 1, [][]byte{generico, usb}},
		{"usb", "USB CD", 1, [][]byte{generico}},
		{"rede", "PXE BOOT", 1, [][]byte{generico}},
		{"rede", "HP LAN IPv6", 1, [][]byte{pci, mac}},
		{"rede", "HTTP", 1, [][]byte{pci, no(3, 0x18)}},
		{"rede", "UEFI PXE da placa", 1, [][]byte{fv, fvarq}},
		{"disco", "NVMe0", 1, [][]byte{generico}},
		{"dvd", "ATAPI", 1, [][]byte{pci, cdrom}},
		{"placa", "Diagnostics", 9, [][]byte{fv, fvarq}},
		{"placa", "EFI Internal Shell", 1, [][]byte{fv, fvarq}},
		{"rede", "x", 1, [][]byte{no(5, 1, 6, 0, 0, 0)}},
		{"usb", "x", 1, [][]byte{no(5, 1, 5, 0, 0, 0)}},
		{"outro", "???", 1, [][]byte{generico}},
	} {
		if e, ok := parseEntry(opcao(c.attr, c.nome, c.nos...)); !ok || e.Kind != c.quer {
			t.Errorf("%s: %+v, quer %s", c.nome, e, c.quer)
		}
	}
	if e, _ := parseEntry(opcao(0, "desligada", usb)); !e.Off {
		t.Error("sem o bit de ativa, a placa a pula")
	}
	if e, _ := parseEntry(opcao(1, "com\ncontrole "+strings.Repeat("ç", 200), usb)); len(e.Name) > protocol.MaxBootName || strings.Contains(e.Name, "\n") {
		t.Errorf("%q", e.Name)
	}
}

func TestMudaAOrdem(t *testing.T) {
	nada := func() error { return nil }
	m := placa()
	now, changed, err := SetOrder(m, nil, protocol.BootDisk, nada)
	if err != nil || !changed || ids(now) != "0000:disco 0001:placa 0003:usb 0005:rede" {
		t.Fatalf("%s %v %v", ids(now), changed, err)
	}
	if got := words(m.v["BootOrder"]); !slices.Equal(got, []uint16{0, 1, 3, 5, 9}) { // a 0009 não some: vai para o fim
		t.Errorf("%v", got)
	}
	// De novo: nada a gravar, e a suspensão do BitLocker nem é pedida.
	m.escrita = nil
	if _, changed, err := SetOrder(m, nil, protocol.BootDisk, func() error { t.Error("preparou à toa"); return nil }); changed || err != nil || m.escrita != nil {
		t.Errorf("%v %v %v", changed, err, m.escrita)
	}
	// A ordem inteira.
	if now, _, err := SetOrder(m, []string{"0005:rede", "0000:disco", "0001:placa", "0003:usb"}, "", nada); err != nil || ids(now) != "0005:rede 0000:disco 0001:placa 0003:usb" {
		t.Errorf("%s %v", ids(now), err)
	}
	// O que não bate com a placa de agora não é gravado.
	for nome, refs := range map[string][]string{"falta uma": {"0005:rede", "0000:disco", "0001:placa"}, "outra": {"0005:rede", "0000:disco", "0001:placa", "0007:usb"},
		"o número passou a outra coisa": {"0005:usb", "0000:disco", "0001:placa", "0003:usb"}, "repetida": {"0005:rede", "0005:rede", "0001:placa", "0003:usb"}} {
		m.escrita = nil
		if _, _, err := SetOrder(m, refs, "", nada); !errors.Is(err, ErrChanged) || m.escrita != nil {
			t.Errorf("%s: %v %v", nome, err, m.escrita)
		}
	}
	// Uma tela da própria placa antes do disco: o computador pararia nela. Se a placa já é assim, mexer no resto continua podendo.
	m = placa()
	if _, _, err := SetOrder(m, []string{"0003:usb", "0001:placa", "0000:disco", "0005:rede"}, "", nada); !errors.Is(err, ErrStops) || m.escrita != nil {
		t.Errorf("parar na placa: %v %v", err, m.escrita)
	}
	m.v["BootOrder"] = bytesOf(3, 1, 0, 5)
	if now, _, err := SetOrder(m, []string{"0005:rede", "0001:placa", "0000:disco", "0003:usb"}, "", nada); err != nil || ids(now) != "0005:rede 0001:placa 0000:disco 0003:usb" {
		t.Errorf("já era assim: %s %v", ids(now), err)
	}
	if _, _, err := SetOrder(placa(), nil, protocol.BootOptical, nada); err == nil {
		t.Error("pôs na frente um tipo que a placa não tem")
	}
	// A preparação que falha, a placa que recusa e a que finge aceitar.
	recusa := errors.New("não")
	m = placa()
	if _, changed, err := SetOrder(m, nil, "disco", func() error { return recusa }); !errors.Is(err, recusa) || changed || m.escrita != nil {
		t.Errorf("%v %v", changed, err)
	}
	m = placa()
	m.falha = recusa
	if _, changed, err := SetOrder(m, nil, "disco", nada); !errors.Is(err, recusa) || changed {
		t.Errorf("%v %v", changed, err)
	}
	m = placa()
	m.teimosa = true
	if _, changed, err := SetOrder(m, nil, "disco", nada); err == nil || !changed {
		t.Errorf("a placa não mudou, e ninguém disse: %v", err)
	}
}

func TestSoNaProximaVez(t *testing.T) {
	m := placa()
	antes := maps.Clone(m.v)
	for alvo, quer := range map[string]uint16{"usb": 3, "rede": 5, "0000:disco": 0} {
		if _, err := SetNext(m, alvo); err != nil || !slices.Equal(words(m.v["BootNext"]), []uint16{quer}) {
			t.Errorf("%s: %v %v", alvo, m.v["BootNext"], err)
		}
	}
	for range 2 { // desfazer duas vezes não é erro
		if err := ClearNext(m); err != nil {
			t.Error(err)
		}
	}
	if !maps.EqualFunc(m.v, antes, slices.Equal) {
		t.Error("ficou algo na placa")
	}
	m.v["Boot0003"] = opcao(0, "desligada", usb)
	for _, alvo := range []string{"usb", "dvd", "0003:rede", "0001:placa"} {
		if _, err := SetNext(m, alvo); err == nil || m.v["BootNext"] != nil {
			t.Errorf("%s: aceitou", alvo)
		}
	}
}

func TestDiscoPrimeiro(t *testing.T) {
	c := func(tipos ...string) *protocol.BootConfig {
		var b protocol.BootConfig
		for _, k := range tipos {
			nome, off := strings.CutPrefix(k, "-")
			b.Entries = append(b.Entries, protocol.BootEntry{Kind: nome, Off: off})
		}
		return &b
	}
	for _, x := range []struct {
		c         *protocol.BootConfig
		ok, known bool
	}{
		{nil, false, false}, {c("usb", "disco"), false, true}, {c("placa", "outro", "disco", "usb"), true, true}, {c("-usb", "-rede", "disco"), true, true},
		{c("rede", "usb"), false, false}, {c("dvd", "-disco"), false, false}, {c("dvd", "disco"), false, true},
	} {
		if ok, known := DiskFirst(x.c); ok != x.ok || known != x.known {
			t.Errorf("%+v: %v %v", x.c, ok, known)
		}
	}
}

func TestCitacao(t *testing.T) {
	for s, quer := range map[string]bool{"0003:usb": true, "00FF:disco": true, "00ff:disco": false, "3:usb": false, "0003": false, "0003:x": false, "+003:usb": false, "": false, "00003:usb": false} {
		if ValidRef(s) != quer {
			t.Errorf("%q", s)
		}
	}
}

func TestArquivosDoLinux(t *testing.T) {
	v := Efivars{Dir: t.TempDir()}
	if _, err := v.Read("BootOrder"); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
	if err := v.Write("BootNext", bytesOf(3)); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(v.Dir, "BootNext-8be4df61-93ca-11d2-aa0d-00e098032b8c"))
	if !slices.Equal(b, []byte{7, 0, 0, 0, 3, 0}) {
		t.Errorf("%v", b)
	}
	if got, err := v.Read("BootNext"); err != nil || !slices.Equal(got, []byte{3, 0}) {
		t.Errorf("%v %v", got, err)
	}
	if err := ClearNext(v); err != nil {
		t.Error(err)
	}
}

func FuzzEntrada(f *testing.F) {
	f.Add(opcao(1, "Windows Boot Manager", hd, arq))
	f.Add([]byte{1, 0, 0, 0, 255, 255, 0, 0, 3, 5, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		m := &memoria{v: map[string][]byte{"BootOrder": bytesOf(1), "Boot0001": b}}
		c, err := Read(m)
		if err != nil || c == nil {
			t.Fatal(err)
		}
		if err := (protocol.Firmware{Boot: c}).Check(); err != nil {
			t.Fatalf("o servidor recusaria o inventário inteiro: %v", err)
		}
	})
}

// Numa placa de verdade (a do CI, descartável): muda a ordem e a devolve; escolhe a próxima partida e desfaz.
func TestPlacaDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("mexe na placa: só no executor do CI")
	}
	v, err := System()
	if err != nil {
		t.Skip("sem UEFI: ", err)
	}
	c, err := Read(v)
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		t.Skip("a placa não mostra a ordem")
	}
	t.Logf("a placa: %s (%s), iniciou por %s", ids(c.Entries), Names(c.Entries), c.Current)
	if err := v.Write("BootNext", bytesOf(0)); errors.Is(err, fs.ErrPermission) {
		t.Skip("sem permissão para gravar")
	}
	antes, _ := v.Read("BootOrder")
	t.Cleanup(func() { _ = v.Write("BootOrder", antes); _ = ClearNext(v) })
	refs := strings.Fields(ids(c.Entries))
	slices.Reverse(refs)
	now, changed, err := SetOrder(v, refs, "", func() error { return nil })
	if err != nil || changed != (len(refs) > 1) || ids(now) != strings.Join(refs, " ") {
		t.Errorf("%s %v %v", ids(now), changed, err)
	}
	if _, err := SetNext(v, refs[0]); err != nil {
		t.Error(err)
	}
	if b, err := v.Read("BootNext"); err != nil || len(b) != 2 {
		t.Errorf("a escolha não ficou na placa: %v %v", b, err)
	}
	if err := ClearNext(v); err != nil {
		t.Error(err)
	}
	if _, err := v.Read("BootNext"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a escolha não saiu da placa: %v", err)
	}
}
