// Package localadmin troca a senha do administrador de fábrica do Windows pela que o servidor sorteou
// e guardou (docs/admin-local.md).
package localadmin

import (
	"context"
	"fmt"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
)

// Runner executa o job. Os campos são injetáveis nos testes.
type Runner struct {
	BoxKeyID string // a impressão da caixa deste computador
	Open     func(purpose string, sealed []byte) ([]byte, error)
	// Refusal: por que este computador não troca ("" se troca).
	Refusal func() string
	// Set põe a senha na conta de fábrica (RID 500). off: a conta está desligada, e continua assim.
	Set func(pw string) (account string, off bool, err error)
}

// Run troca a senha. A recusa (jobs.ErrRefused) quer dizer que nada mudou.
func (r Runner) Run(_ context.Context, _ int64, p jobs.LocalAdminParams) (string, error) {
	refuse := func(why string) (string, error) { return "", fmt.Errorf("%w: %s", jobs.ErrRefused, why) }
	if why := r.Refusal(); why != "" {
		return refuse(why)
	}
	if p.BoxKey != r.BoxKeyID {
		return refuse("a senha foi fechada para outra chave deste computador; o próximo contato manda a certa")
	}
	sealed, err := p.Sealed()
	if err != nil {
		return refuse("envelope ilegível")
	}
	pw, err := r.Open(adminpw.PurposeMachine, sealed)
	if err != nil {
		return refuse("o envelope não abre neste computador")
	}
	defer clear(pw)
	if err := adminpw.Check(string(pw)); err != nil {
		return refuse(err.Error())
	}
	account, off, err := r.Set(string(pw))
	if err != nil {
		return "", err
	}
	detail := "senha de " + account + " trocada"
	if off {
		detail += " (a conta está desligada, e continua assim)"
	}
	return detail, nil
}
