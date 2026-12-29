package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/uefiboot"
)

// TypeBIOSBoot (docs/bios-inicializacao.md) reordena a inicialização da placa. O agente relê a placa na hora e recusa se as entradas já não são as do
// pedido; nunca cria nem apaga uma entrada.
const TypeBIOSBoot = "bios_boot"

// BIOSBootParams: a ordem inteira, ou só o tipo que vai na frente. Um dos dois.
type BIOSBootParams struct {
	Order []string `json:"order,omitempty"` // todas as entradas, como uefiboot.Ref as cita ("0003:disco")
	First string   `json:"first,omitempty"` // disco, usb ou rede
}

// BootFirst são os tipos que podem ir na frente.
var BootFirst = []string{protocol.BootDisk, protocol.BootUSB, protocol.BootNetwork}

// ParseBIOSBootParams lê e confere os parâmetros.
func ParseBIOSBootParams(raw json.RawMessage) (BIOSBootParams, error) {
	var p BIOSBootParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do bios_boot ilegíveis: %w", err)
	}
	if (p.First == "") == (len(p.Order) == 0) {
		return p, errors.New("bios_boot: ou a ordem, ou o tipo que vai na frente")
	}
	if p.First != "" && !slices.Contains(BootFirst, p.First) {
		return p, fmt.Errorf("bios_boot: tipo %q não vai na frente", p.First)
	}
	if len(p.Order) > protocol.MaxBootEntries {
		return p, errors.New("bios_boot: entradas demais")
	}
	for i, r := range p.Order {
		if !uefiboot.ValidRef(r) || slices.Contains(p.Order[:i], r) {
			return p, fmt.Errorf("bios_boot: entrada %q repetida ou fora do formato", r)
		}
	}
	return p, nil
}

// BIOSBootParamsJSON monta os parâmetros (já conferidos).
func BIOSBootParamsJSON(p BIOSBootParams) (json.RawMessage, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	if _, err := ParseBIOSBootParams(b); err != nil {
		return nil, err
	}
	return b, nil
}

// rebootNextPrefix: o reinício inicia, só desta vez, pela entrada citada ("partida:0003:usb") ou pela primeira de um tipo ("partida:usb").
const rebootNextPrefix = "partida:"

// RebootNext é o RebootParams.Into que escolhe por onde iniciar na próxima vez.
func RebootNext(target string) string { return rebootNextPrefix + target }

// BootTarget devolve o alvo de um Into feito com RebootNext.
func BootTarget(into string) (string, bool) {
	t, ok := strings.CutPrefix(into, rebootNextPrefix)
	if !ok || !slices.Contains(BootFirst, t) && !uefiboot.ValidRef(t) {
		return "", false
	}
	return t, true
}
