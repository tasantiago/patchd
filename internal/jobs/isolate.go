package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TypeIsolate (docs/isolar.md): isolar um computador suspeito da rede, ou devolvê-lo. O job leva
// só o prazo: o que continua permitido (o servidor do patchd, o relé, o DNS) quem decide é o
// agente, pelo que ele já usa. Só vai a quem anuncia protocol.CapabilityIsolate.
const TypeIsolate = "isolar"

// MaxIsolation: o prazo máximo. Quem precisa de mais, prorroga.
const MaxIsolation = 72 * time.Hour

// IsolateParams: até quando fica isolado, ou a volta à rede.
type IsolateParams struct {
	Until   time.Time `json:"until,omitzero"`
	Release bool      `json:"release,omitempty"`
}

// Validate confere o pedido.
func (p IsolateParams) Validate() error {
	if p.Release != p.Until.IsZero() {
		return errors.New("isolar: ou o prazo, ou a volta à rede")
	}
	return nil
}

// ParseIsolateParams lê e confere.
func ParseIsolateParams(raw json.RawMessage) (IsolateParams, error) {
	var p IsolateParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do isolamento ilegíveis: %w", err)
	}
	return p, p.Validate()
}
