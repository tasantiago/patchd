package protocol

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/texto"
)

// RecoveryPath: quem vigia o agente (docs/recuperacao.md) conta ao servidor o que houve. Quem fala é o vigia, com a credencial do computador: o agente pode não
// ter voltado.
const RecoveryPath = "/api/v1/agent/recovery"

// O que pode estar errado com o agente. O texto de cada um está no painel.
const (
	RecoveryStopped   = "parado"       // o serviço existe e não roda
	RecoveryDisabled  = "desativado"   // o serviço não inicia com o computador
	RecoveryNoService = "sem-servico"  // o serviço foi apagado
	RecoveryNoProgram = "sem-programa" // o executável sumiu
	RecoveryHung      = "travado"      // roda e não anda
	RecoveryBlocked   = "bloqueado"    // bloqueado de propósito: só se avisa
	RecoveryUpdate    = "versao"       // a versão nova não ficou de pé, e a anterior voltou
)

// RecoveryProblems são todos.
var RecoveryProblems = []string{RecoveryStopped, RecoveryDisabled, RecoveryNoService, RecoveryNoProgram, RecoveryHung, RecoveryBlocked, RecoveryUpdate}

// RecoveryIncident é uma vez em que o agente deixou de funcionar. Since e Problem o identificam no computador.
type RecoveryIncident struct {
	Since   time.Time  `json:"since"`
	Problem string     `json:"problem"`
	Tries   int        `json:"tries"`              // quantas vezes o vigia tentou
	FixedAt *time.Time `json:"fixed_at,omitempty"` // ausente: continua
	Ours    bool       `json:"ours,omitempty"`     // foi o vigia que resolveu
	Why     string     `json:"why,omitempty"`      // o que o sistema sabe da causa
	Failure string     `json:"failure,omitempty"`  // por que não voltou
}

// RecoveryReport é o que o vigia manda.
type RecoveryReport struct {
	Incidents []RecoveryIncident `json:"incidents"`
}

// MaxRecoveryIncidents: quantos por envio.
const MaxRecoveryIncidents = 25

// Validate confere o que veio do computador.
func (r RecoveryReport) Validate(now time.Time) error {
	if len(r.Incidents) == 0 || len(r.Incidents) > MaxRecoveryIncidents {
		return fmt.Errorf("de 1 a %d ocorrências", MaxRecoveryIncidents)
	}
	for _, i := range r.Incidents {
		switch {
		case !slices.Contains(RecoveryProblems, i.Problem):
			return fmt.Errorf("problema desconhecido: %q", texto.Clip(i.Problem, 40))
		case i.Since.IsZero() || i.Since.After(now.Add(24*time.Hour)) || i.Since.Before(now.AddDate(-1, 0, 0)):
			return errors.New("data fora do esperado")
		case i.FixedAt != nil && i.FixedAt.Before(i.Since):
			return errors.New("resolvido antes de acontecer")
		case i.Tries < 0 || i.Tries > 1_000_000:
			return errors.New("tentativas fora do esperado")
		case len(i.Why) > 2*MaxStateText || len(i.Failure) > 2*MaxStateText:
			return errors.New("texto longo demais")
		}
	}
	return nil
}
