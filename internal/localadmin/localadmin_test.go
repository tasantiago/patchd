package localadmin

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
)

func TestTrocaDaSenha(t *testing.T) {
	priv, _ := machinebox.Generate()
	pub, _ := machinebox.Public(priv)
	posta, recusa, falha, desligada := "", "", error(nil), false
	r := Runner{BoxKeyID: machinebox.KeyID(pub), Open: func(p string, s []byte) ([]byte, error) { return machinebox.Open(priv, p, s) },
		Refusal: func() string { return recusa },
		Set:     func(pw string) (string, bool, error) { posta = pw; return "Administrador", desligada, falha }}
	fecha := func(proposito, pw string) jobs.LocalAdminParams {
		b, _ := machinebox.Seal(pub, proposito, []byte(pw))
		return jobs.LocalAdminParams{Guard: 1, BoxKey: machinebox.KeyID(pub), New: base64.StdEncoding.EncodeToString(b)}
	}
	pw := adminpw.Generate()
	certo := fecha(adminpw.PurposeMachine, pw)
	if d, err := r.Run(t.Context(), 1, certo); err != nil || posta != pw || d != "senha de Administrador trocada" || strings.Contains(d, pw) {
		t.Fatalf("%q %v", d, err)
	}
	desligada = true
	if d, _ := r.Run(t.Context(), 1, certo); !strings.Contains(d, "desligada") {
		t.Errorf("%q", d)
	}
	outraCaixa := certo
	outraCaixa.BoxKey = "000000000000"
	posta = ""
	for nome, p := range map[string]jobs.LocalAdminParams{"envelope de outra coisa": fecha(machinebox.PurposeBIOS, pw), "senha escolhida por alguém": fecha(adminpw.PurposeMachine, "Senha-123"),
		"outra caixa": outraCaixa} {
		if _, err := r.Run(t.Context(), 1, p); !errors.Is(err, jobs.ErrRefused) || posta != "" {
			t.Errorf("%s: %v, senha posta: %v", nome, err, posta != "")
		}
	}
	recusa = "é um controlador de domínio"
	if _, err := r.Run(t.Context(), 1, certo); !errors.Is(err, jobs.ErrRefused) || posta != "" {
		t.Errorf("controlador: %v", err)
	}
	recusa, falha = "", errors.New("o Windows recusou")
	if _, err := r.Run(t.Context(), 1, certo); err == nil || errors.Is(err, jobs.ErrRefused) {
		t.Errorf("falha do Windows: %v", err)
	}
}
