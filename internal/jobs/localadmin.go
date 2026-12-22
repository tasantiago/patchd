package jobs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// TypeLocalAdmin (docs/admin-local.md): trocar a senha do administrador de fábrica do Windows (o RID
// 500) pela que o servidor sorteou e guardou. Ela vai fechada para a caixa do computador
// (adminpw.PurposeMachine): não aparece no banco, no caminho nem no log. O job não diz a conta nem
// serve para outra. Só vai a quem anuncia protocol.CapabilityLocalAdmin.
const TypeLocalAdmin = "admin-local"

// LocalAdminParams são os parâmetros.
type LocalAdminParams struct {
	Guard  int64  `json:"guard"`   // a linha da guarda no servidor
	BoxKey string `json:"box_key"` // a impressão da chave da caixa que fechou
	New    string `json:"new"`     // a senha nova, fechada, em base64
}

// Validate confere.
func (p LocalAdminParams) Validate() error {
	switch {
	case p.Guard < 1:
		return errors.New("admin-local sem a linha da guarda")
	case !boxKeyIDPattern.MatchString(p.BoxKey):
		return errors.New("admin-local: impressão da chave da caixa fora do formato")
	case !sealedOK(p.New):
		return errors.New("admin-local: envelope da senha inválido")
	}
	return nil
}

// Sealed: o envelope.
func (p LocalAdminParams) Sealed() ([]byte, error) { return base64.StdEncoding.DecodeString(p.New) }

// ParseLocalAdminParams lê e confere.
func ParseLocalAdminParams(raw json.RawMessage) (LocalAdminParams, error) {
	var p LocalAdminParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do admin-local ilegíveis: %w", err)
	}
	return p, p.Validate()
}
