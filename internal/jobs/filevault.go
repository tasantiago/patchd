package jobs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/tasantiago/patchd/internal/protocol"
)

// TypeFileVault (docs/filevault.md): o FileVault de um Mac, sem MDM. A chave de recuperação nunca viaja legível: do Mac para a
// guarda, vai fechada para a chave do servidor (Escrow); da guarda para o Mac, fechada para a caixa dele. Só vai a quem anuncia
// protocol.CapabilityFileVault.
const TypeFileVault = "filevault"

// O que o job pede.
const (
	// FileVaultOn: com a conta de suporte, liga já; sem ela, o macOS pergunta à pessoa quando ela entrar de novo na conta.
	FileVaultOn = "ligar"
	// FileVaultCancel: desfaz o pedido, enquanto a pessoa não ligou.
	FileVaultCancel = "cancelar"
	// FileVaultKeep: já está ligado, e a chave não está na guarda: uma nova é feita, com a conta de suporte ou por alguém no
	// Terminal daquele Mac.
	FileVaultKeep = "guardar"
	// FileVaultRotate: troca a chave que a guarda tem por uma nova.
	FileVaultRotate = "trocar"
	// FileVaultCheck: a chave da guarda ainda abre este disco?
	FileVaultCheck = "conferir"
)

// MaxFileVaultForce: depois de quantas recusas, no máximo, o macOS só deixa entrar na conta com o FileVault ligado.
const MaxFileVaultForce = 5

// ErrStaleDiskKey: a chave da guarda não abre mais o disco (alguém a trocou naquele Mac). O texto volta no resultado do job, e o
// servidor o reconhece.
var ErrStaleDiskKey = errors.New("a chave guardada não abre mais este disco")

// FileVaultParams são os parâmetros.
type FileVaultParams struct {
	Action string `json:"action"`
	// Force (ligar, com a pessoa): depois de quantas recusas o macOS passa a exigir. 0: nunca exige, só pergunta.
	Force  int    `json:"force,omitempty"`
	Escrow string `json:"escrow,omitempty"` // ligar, guardar, trocar: a chave pública da guarda, em base64
	// Account e Password (ligar, guardar): a conta de suporte de que o patchd cuida (docs/admin-local.md), se ela abre o disco.
	Account  string `json:"account,omitempty"`
	Password string `json:"password,omitempty"` // fechada para a caixa deste Mac, em base64
	// Key (trocar, conferir): a chave guardada, fechada para a caixa deste Mac, em base64. Guard: a linha dela.
	Key    string `json:"key,omitempty"`
	Guard  int64  `json:"guard,omitempty"`
	BoxKey string `json:"box_key,omitempty"` // a impressão da caixa que fechou a senha ou a chave
}

// Validate confere.
func (p FileVaultParams) Validate() error {
	escrow := p.Action == FileVaultOn || p.Action == FileVaultKeep || p.Action == FileVaultRotate
	key := p.Action == FileVaultRotate || p.Action == FileVaultCheck
	account := p.Account != "" || p.Password != ""
	switch {
	case !escrow && !key && p.Action != FileVaultCancel:
		return fmt.Errorf("filevault: ação desconhecida %q", p.Action)
	case p.Force < 0 || p.Force > MaxFileVaultForce || p.Force > 0 && (p.Action != FileVaultOn || account):
		return fmt.Errorf("filevault: exigir vem depois de 1 a %d recusas da pessoa", MaxFileVaultForce)
	case escrow != (p.Escrow != ""), escrow && !sealedOK(p.Escrow):
		return errors.New("filevault: a chave pública da guarda falta, sobra ou é inválida")
	case account && (p.Action != FileVaultOn && p.Action != FileVaultKeep || !protocol.ValidMacSupport(p.Account) || !sealedOK(p.Password)):
		return errors.New("filevault: a conta de suporte sobra, ou é inválida")
	case key != (p.Key != ""), key != (p.Guard != 0), key && (!sealedOK(p.Key) || p.Guard < 1):
		return errors.New("filevault: a chave guardada falta, sobra ou é inválida")
	case (key || account) != (p.BoxKey != ""), p.BoxKey != "" && !boxKeyIDPattern.MatchString(p.BoxKey):
		return errors.New("filevault: a impressão da caixa falta, sobra ou é inválida")
	}
	return nil
}

// EscrowKey: a chave pública da guarda.
func (p FileVaultParams) EscrowKey() ([]byte, error) {
	return base64.StdEncoding.DecodeString(p.Escrow)
}

// Sealed: o envelope que veio, da chave guardada ou da senha da conta de suporte. nil: nenhum.
func (p FileVaultParams) Sealed() ([]byte, error) {
	if p.Key == "" && p.Password == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(p.Key + p.Password) // o Validate não deixa vir os dois
}

// ParseFileVaultParams lê e confere.
func ParseFileVaultParams(raw json.RawMessage) (FileVaultParams, error) {
	var p FileVaultParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do filevault ilegíveis: %w", err)
	}
	return p, p.Validate()
}

// CheckDiskKey confere a chave que chega à guarda.
func CheckDiskKey(k protocol.DiskKey) error {
	switch {
	case k.JobID < 1:
		return errors.New("chave sem o pedido")
	case !boxKeyIDPattern.MatchString(k.KeyID):
		return errors.New("impressão da chave da guarda fora do formato")
	case !sealedOK(k.Sealed):
		return errors.New("envelope inválido")
	case k.MadeAt.IsZero():
		return errors.New("chave sem a data")
	}
	return nil
}
