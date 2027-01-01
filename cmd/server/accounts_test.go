package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
)

func TestContaDeLeituraDoAD(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "ldap_service_password")
	grava := func(s string) {
		if err := os.WriteFile(arq, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	grava("")
	env := map[string]string{"PATCHD_LDAP_SERVICE_PASSWORD_FILE": arq}
	agora := time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC)
	chamadas, senhaCerta := 0, "certa"
	f := accountChecker(lookMap(env), func(_ context.Context, user, pw string, names []string, _ time.Time) (map[string]panel.AccountState, error) {
		chamadas++
		if user != "svc.leitura" {
			t.Errorf("conta %q", user)
		}
		if pw != senhaCerta {
			return nil, fmt.Errorf("%w: senha vencida (532)", panel.ErrBadCredentials)
		}
		return map[string]panel.AccountState{names[0]: panel.AccountActive}, nil
	}, func() time.Time { return agora })
	pede := func() error { _, err := f(t.Context(), []string{"ana"}); return err }

	if err := pede(); !errors.Is(err, panel.ErrAccountsOff) {
		t.Errorf("sem conta: %v", err)
	}
	env["PATCHD_LDAP_SERVICE_USER"] = "svc.leitura"
	if err := pede(); err == nil || !strings.Contains(err.Error(), "falta a senha") || chamadas != 0 {
		t.Errorf("sem senha: %v (%d)", err, chamadas)
	}
	// A senha recusada não é tentada de novo a cada passada: bloquearia a conta no AD.
	grava("velha\n")
	for range 5 {
		if err := pede(); err == nil || !strings.Contains(err.Error(), "senha vencida") || strings.Contains(err.Error(), "velha") {
			t.Errorf("recusada: %v", err)
		}
		agora = agora.Add(5 * time.Minute)
	}
	if chamadas != 1 {
		t.Errorf("%d tentativas com a mesma senha recusada", chamadas)
	}
	// A senha nova vale na hora; e a mesma volta a ser tentada depois de uma hora.
	grava("certa\n")
	if err := pede(); err != nil || chamadas != 2 {
		t.Errorf("senha nova: %v (%d)", err, chamadas)
	}
	senhaCerta = "outra"
	_ = pede()
	agora = agora.Add(61 * time.Minute)
	_ = pede()
	if chamadas != 4 {
		t.Errorf("depois de uma hora: %d", chamadas)
	}
}
