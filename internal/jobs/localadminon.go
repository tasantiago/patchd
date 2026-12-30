package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TypeLocalAdminOn (docs/admin-local.md): ligar a conta de fábrica do Windows durante um atendimento. O computador só liga a que estava
// desligada, e a desliga na troca da senha ou no fim do prazo, o que vier antes, mesmo sem o servidor. O job não diz a conta. Só vai a quem
// anuncia protocol.CapabilityLocalAdminOn.
const TypeLocalAdminOn = "admin-local-ligar"

// MaxLocalAdminOn: o maior prazo que o agente aceita.
const MaxLocalAdminOn = 10 * time.Minute

// LocalAdminWasOn: como começa o detalhe de quem não precisou ligar nada.
const LocalAdminWasOn = "a conta já estava ligada"

// LocalAdminOnParams são os parâmetros.
type LocalAdminOnParams struct {
	Guard   int64 `json:"guard"`   // a linha da guarda da senha que vale: se ela já foi trocada, o agente recusa
	Seconds int   `json:"seconds"` // contados de quando o job roda
}

// Validate confere.
func (p LocalAdminOnParams) Validate() error {
	switch {
	case p.Guard < 1:
		return errors.New("admin-local-ligar sem a linha da guarda")
	case p.Seconds < 1 || p.Seconds > int(MaxLocalAdminOn/time.Second):
		return fmt.Errorf("admin-local-ligar: de 1 a %d segundos", int(MaxLocalAdminOn/time.Second))
	}
	return nil
}

// ParseLocalAdminOnParams lê e confere.
func ParseLocalAdminOnParams(raw json.RawMessage) (LocalAdminOnParams, error) {
	var p LocalAdminOnParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do admin-local-ligar ilegíveis: %w", err)
	}
	return p, p.Validate()
}
