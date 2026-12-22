package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/tasantiago/patchd/internal/protocol"
)

// TypeTempAdmin (docs/admin-temporario.md): pôr uma pessoa no grupo de administradores deste computador por
// um tempo, ou tirá-la antes. O job diz a conta e os minutos, contados de quando ele roda. Só vai a quem
// anuncia protocol.CapabilityTempAdmin.
const TypeTempAdmin = "admin-tempo"

// TempAdminParams são os parâmetros.
type TempAdminParams struct {
	Account string `json:"account"`
	Minutes int    `json:"minutes"` // 0: tirar agora
}

// Validate confere.
func (p TempAdminParams) Validate() error {
	switch {
	case !protocol.ValidTempAdmin(p.Account):
		return errors.New("admin-tempo: conta fora do formato DOMINIO\\usuario")
	case p.Minutes < 0 || p.Minutes > protocol.MaxTempAdminMinutes:
		return fmt.Errorf("admin-tempo: de 0 a %d minutos", protocol.MaxTempAdminMinutes)
	}
	return nil
}

// ParseTempAdminParams lê e confere.
func ParseTempAdminParams(raw json.RawMessage) (TempAdminParams, error) {
	var p TempAdminParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do admin-tempo ilegíveis: %w", err)
	}
	return p, p.Validate()
}
