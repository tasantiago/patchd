package jobs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/tasantiago/patchd/internal/protocol"
)

// TypeLocalAdmin (docs/admin-local.md): trocar a senha do administrador local pela que o servidor
// sorteou e guardou. Ela vai fechada para a caixa do computador (adminpw.PurposeMachine): não aparece
// no banco, no caminho nem no log. No Windows, a conta é a de fábrica (o RID 500): o job não diz a
// conta nem serve para outra, e só vai a quem anuncia protocol.CapabilityLocalAdmin. No Mac, que não
// tem conta de fábrica, ele diz qual é a de suporte e leva também a senha de antes, sem a qual o macOS
// não a troca numa conta que abre o disco; só vai a quem anuncia protocol.CapabilityLocalAdminMac. No
// Linux, ele diz a conta e mais nada; só vai a quem anuncia protocol.CapabilityLocalAdminLinux.
const TypeLocalAdmin = "admin-local"

// MaxOldPasswords: a de antes, e as que ficaram sem confirmação.
const MaxOldPasswords = 3

// LocalAdminParams são os parâmetros.
type LocalAdminParams struct {
	Guard   int64  `json:"guard"`             // a linha da guarda no servidor
	BoxKey  string `json:"box_key"`           // a impressão da chave da caixa que fechou
	New     string `json:"new"`               // a senha nova, fechada, em base64
	Account string `json:"account,omitempty"` // no Mac e no Linux: a de suporte
	// Só no Mac: as que podem estar valendo, fechadas, a mais provável primeiro.
	Old []string `json:"old,omitempty"`
}

// Validate confere.
func (p LocalAdminParams) Validate() error {
	switch {
	case p.Guard < 1:
		return errors.New("admin-local sem a linha da guarda")
	case !boxKeyIDPattern.MatchString(p.BoxKey):
		return errors.New("admin-local: impressão da chave da caixa fora do formato")
	case !sealedOK(p.New), slices.ContainsFunc(p.Old, func(s string) bool { return !sealedOK(s) }):
		return errors.New("admin-local: envelope da senha inválido")
	case p.Account != "" && !protocol.ValidLinuxSupport(p.Account): // o do Mac recusa o root por conta própria
		return errors.New("admin-local: nome da conta de suporte inválido")
	case len(p.Old) > MaxOldPasswords || len(p.Old) > 0 && p.Account == "":
		return errors.New("admin-local: senhas de antes demais, ou sem a conta")
	}
	return nil
}

// Sealed: o envelope da senha nova.
func (p LocalAdminParams) Sealed() ([]byte, error) { return base64.StdEncoding.DecodeString(p.New) }

// SealedOld: os envelopes das de antes.
func (p LocalAdminParams) SealedOld() (out [][]byte, err error) {
	for _, s := range p.Old {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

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
