package jobs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestParametrosDoFileVault(t *testing.T) {
	const env, caixa = "QUJD", "0123456789ab"
	for raw, ok := range map[string]bool{
		`{"action":"ligar","escrow":"QUJD"}`:                                                                  true,
		`{"action":"ligar","escrow":"QUJD","force":5}`:                                                        true,
		`{"action":"ligar","escrow":"QUJD","account":"suporte","password":"QUJD","box_key":"0123456789ab"}`:   true,
		`{"action":"guardar","escrow":"QUJD"}`:                                                                true,
		`{"action":"guardar","escrow":"QUJD","account":"suporte","password":"QUJD","box_key":"0123456789ab"}`: true,
		`{"action":"cancelar"}`:                                                                               true,
		`{"action":"trocar","escrow":"QUJD","key":"QUJD","guard":3,"box_key":"0123456789ab"}`:                 true,
		`{"action":"conferir","key":"QUJD","guard":3,"box_key":"0123456789ab"}`:                               true,
		`{"action":"desligar"}`:                                                                               false,
		`{}`:                                                                                                  false,
		`{"action":"ligar"}`:                                                                                  false, // sem a guarda, a chave se perderia
		`{"action":"ligar","escrow":"não é base64"}`:                                                          false,
		`{"action":"ligar","escrow":"QUJD","force":6}`:                                                        false,
		`{"action":"ligar","escrow":"QUJD","force":-1}`:                                                       false,
		`{"action":"guardar","escrow":"QUJD","force":1}`:                                                      false,
		`{"action":"ligar","escrow":"QUJD","force":1,"account":"suporte","password":"QUJD","box_key":"0123456789ab"}`: false,
		`{"action":"ligar","escrow":"QUJD","account":"suporte"}`:                                                      false,
		`{"action":"ligar","escrow":"QUJD","account":"root","password":"QUJD","box_key":"0123456789ab"}`:              false,
		`{"action":"ligar","escrow":"QUJD","account":"suporte","password":"QUJD"}`:                                    false,
		`{"action":"ligar","escrow":"QUJD","box_key":"0123456789ab"}`:                                                 false,
		`{"action":"ligar","escrow":"QUJD","key":"QUJD","guard":3,"box_key":"0123456789ab"}`:                          false,
		`{"action":"cancelar","escrow":"QUJD"}`:                                                                       false,
		`{"action":"trocar","escrow":"QUJD","key":"QUJD","box_key":"0123456789ab"}`:                                   false,
		`{"action":"trocar","key":"QUJD","guard":3,"box_key":"0123456789ab"}`:                                         false,
		`{"action":"trocar","escrow":"QUJD","account":"suporte","password":"QUJD","box_key":"0123456789ab"}`:          false,
		`{"action":"conferir","key":"QUJD","guard":3,"box_key":"xyz"}`:                                                false,
		`{"action":"conferir","key":"QUJD","guard":-3,"box_key":"0123456789ab"}`:                                      false,
		`{"action":"conferir","guard":3,"box_key":"0123456789ab"}`:                                                    false,
		`{"action":"cancelar","command":"x"}`:                                                                         false,
	} {
		if _, err := ParseFileVaultParams(json.RawMessage(raw)); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if !KnownType(TypeFileVault) {
		t.Error("tipo desconhecido")
	}
	p := FileVaultParams{Action: FileVaultKeep, Escrow: env, Password: env}
	if b, err := p.Sealed(); err != nil || string(b) != "ABC" {
		t.Errorf("a senha: %q %v", b, err)
	}
	if b, err := (FileVaultParams{Action: FileVaultCancel}).Sealed(); err != nil || b != nil {
		t.Errorf("sem envelope: %q %v", b, err)
	}
	certa := protocol.DiskKey{JobID: 1, KeyID: caixa, Sealed: env, MadeAt: time.Now()}
	if err := CheckDiskKey(certa); err != nil {
		t.Error(err)
	}
	for nome, muda := range map[string]func(*protocol.DiskKey){"sem o pedido": func(k *protocol.DiskKey) { k.JobID = 0 }, "impressão": func(k *protocol.DiskKey) { k.KeyID = "x" },
		"vazio": func(k *protocol.DiskKey) { k.Sealed = "" }, "enorme": func(k *protocol.DiskKey) { k.Sealed = strings.Repeat("A", maxSealed+4) }, "sem data": func(k *protocol.DiskKey) { k.MadeAt = time.Time{} }} {
		k := certa
		muda(&k)
		if CheckDiskKey(k) == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
}
