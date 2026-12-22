package protocol

import (
	"errors"
	"fmt"
	"regexp"
)

// As impressoras da Central (docs/impressoras.md): a TI cadastra, o servidor diz quais ficam perto do
// computador, e a pessoa adiciona na própria conta do Windows.
const (
	SelfServicePrintersPath = "/api/v1/agent/selfservice/printers"
	MaxPrinters             = 1000
	MaxPrinterName          = 80
	MaxPrinterPlace         = 200 // o prédio e o andar
	MaxPrinterNote          = 120
)

// Onde a impressora fica em relação ao computador.
const (
	PrinterFloor    = "andar"
	PrinterBuilding = "predio"
	PrinterFar      = "" // outro lugar, ou não se sabe onde o computador está
)

// SelfServicePrinter é uma impressora. Path é \\servidor\fila.
type SelfServicePrinter struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Place string `json:"place,omitempty"` // prédio e andar, como a tela mostra
	Note  string `json:"note,omitempty"`
	Near  string `json:"near,omitempty"` // PrinterFloor, PrinterBuilding ou PrinterFar
}

// SelfServicePrinters é a resposta de SelfServicePrintersPath, as de perto primeiro.
type SelfServicePrinters struct {
	Printers []SelfServicePrinter `json:"printers"`
}

// printerPath: \\servidor\fila, e nada além: nem caminho mais fundo, nem o que o Windows leria como
// dispositivo.
var printerPath = regexp.MustCompile(`^\\\\[A-Za-z0-9][A-Za-z0-9.-]{0,252}\\[^\\/:*?"<>|,\x00-\x1f]{1,80}$`)

// ValidPrinterPath diz se o caminho é de uma fila num servidor de impressão.
func ValidPrinterPath(p string) bool { return printerPath.MatchString(p) }

// CheckPrinter confere o cadastro (os textos já numa linha só).
func CheckPrinter(name, path, building, floor, note string) error {
	if err := CheckSuggestionText(name, 2, MaxPrinterName, false); err != nil {
		return fmt.Errorf("o nome: %w", err)
	}
	if !ValidPrinterPath(path) {
		return errors.New(`o caminho tem de ser \\servidor\fila`)
	}
	for what, s := range map[string]string{"o prédio": building, "o andar": floor} {
		if err := CheckSuggestionText(s, 0, MaxPrinterPlace, false); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
	}
	if err := CheckSuggestionText(note, 0, MaxPrinterNote, false); err != nil {
		return fmt.Errorf("a observação: %w", err)
	}
	return nil
}
