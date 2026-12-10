package main

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/remoteaccess"
)

// O job acesso_remoto no agente: a senha abre só com a caixa desta máquina e o rótulo certo,
// e chega ao RustDesk; prazo fora do aceito, outra caixa ou outro rótulo são recusa.
func TestJobDoAcessoRemotoNoAgente(t *testing.T) {
	priv, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := machinebox.Public(priv)
	outra, _ := machinebox.Generate()
	outraPub, _ := machinebox.Public(outra)
	senha, opts := "", map[string]string{}
	rd := &remoteaccess.RustDesk{
		Find: func() (string, error) { return `C:\Program Files\RustDesk\rustdesk.exe`, nil },
		Run: func(_ context.Context, _ string, args ...string) (string, error) {
			switch {
			case len(args) == 2 && args[0] == "--password":
				senha = args[1]
				return "Done!\n", nil
			case len(args) == 3 && args[0] == "--option":
				opts[args[1]] = args[2]
				return "", nil
			case len(args) == 2 && args[0] == "--option":
				return opts[args[1]] + "\n", nil
			}
			return "123456789\n", nil
		},
	}
	run := remoteAccessJob(rd, priv)
	if run == nil {
		t.Fatal("sem executor")
	}
	fecha := func(pk []byte, purpose, pw string) string {
		b, err := machinebox.Seal(pk, purpose, []byte(pw))
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(b)
	}
	ctx := context.Background()
	ate := time.Now().Add(30 * time.Minute)
	p := jobs.RemoteAccessParams{Action: jobs.RemoteAccessGrant, Until: ate, BoxKey: machinebox.KeyID(pub),
		Sealed: fecha(pub, machinebox.PurposeRemoteAccess, "Abc12345xyz")}
	det, err := run(ctx, p)
	if err != nil || senha != "Abc12345xyz" || strings.Contains(det, "Abc12345xyz") {
		t.Fatalf("liberar: %q %v (senha no RustDesk: %q)", det, err, senha)
	}
	for nome, q := range map[string]jobs.RemoteAccessParams{
		"outra caixa":   {Action: jobs.RemoteAccessGrant, Until: ate, BoxKey: machinebox.KeyID(outraPub), Sealed: fecha(outraPub, machinebox.PurposeRemoteAccess, "x")},
		"outro rótulo":  {Action: jobs.RemoteAccessGrant, Until: ate, BoxKey: machinebox.KeyID(pub), Sealed: fecha(pub, machinebox.PurposeBIOS, "Abc12345xyz")},
		"prazo vencido": {Action: jobs.RemoteAccessGrant, Until: time.Now().Add(-time.Minute), BoxKey: machinebox.KeyID(pub), Sealed: p.Sealed},
		"prazo longo":   {Action: jobs.RemoteAccessGrant, Until: time.Now().Add(6 * time.Hour), BoxKey: machinebox.KeyID(pub), Sealed: p.Sealed},
	} {
		if _, err := run(ctx, q); !errors.Is(err, jobs.ErrRefused) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	if det, err := run(ctx, jobs.RemoteAccessParams{Action: jobs.RemoteAccessEnd}); err != nil || !strings.Contains(det, "encerrado") || senha == "Abc12345xyz" {
		t.Fatalf("encerrar: %q %v", det, err)
	}
	if remoteAccessJob(nil, priv) != nil || remoteAccessJob(rd, nil) != nil {
		t.Error("executor sem RustDesk ou sem caixa")
	}
}
