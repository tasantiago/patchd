package shield

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// AntivirusServices is vendor-neutral. All listed services must run.
type AntivirusServices struct {
	Windows []string `json:"windows,omitempty"`
	Linux   []string `json:"linux,omitempty"`
	MacOS   []string `json:"macos,omitempty"`
}

func (a AntivirusServices) Validate() error {
	for _, list := range [][]string{a.Windows, a.Linux, a.MacOS} {
		if len(list) > 32 {
			return fmt.Errorf("antivírus: máximo de 32 serviços por sistema")
		}
		for _, name := range list {
			if !protocol.ValidServiceName(name) {
				return fmt.Errorf("antivírus: nome de serviço inválido")
			}
		}
	}
	return nil
}

// Check compara os serviços em execução com os cadastrados para o sistema do computador. known falso: não há leitura que valha (nenhuma, com defeito,
// ou de mais de 48 horas). required vazio: nada cadastrado para este sistema.
func (a AntivirusServices) Check(s *protocol.RunningServices, at *time.Time, now time.Time) (required, missing []string, known bool) {
	if s == nil || at == nil || at.IsZero() || now.Sub(*at) > 48*time.Hour || at.After(now.Add(time.Minute)) || s.Check() != nil {
		return nil, nil, false
	}
	switch s.Family {
	case "windows":
		required = a.Windows
	case "linux":
		required = a.Linux
	case "darwin":
		required = a.MacOS
	}
	for _, name := range required {
		if !slices.ContainsFunc(s.Names, func(running string) bool {
			return running == name || s.Family == "windows" && strings.EqualFold(running, name)
		}) {
			missing = append(missing, name)
		}
	}
	return required, missing, true
}

func (a AntivirusServices) Evaluate(s *protocol.RunningServices, at *time.Time, now time.Time) (*bool, string) {
	required, missing, known := a.Check(s, at, now)
	switch {
	case !known:
		return nil, "sem coleta recente de serviços"
	case len(required) == 0:
		return nil, "serviços do antivírus não configurados para este sistema"
	}
	ok := len(missing) == 0
	if !ok {
		return &ok, "serviço(s) obrigatório(s) não encontrado(s) em execução: " + strings.Join(missing, ", ")
	}
	return &ok, fmt.Sprintf("%d serviço(s) obrigatório(s) em execução", len(required))
}
