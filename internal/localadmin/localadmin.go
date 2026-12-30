// Package localadmin troca a senha do administrador local pela que o servidor sorteou e guardou
// (docs/admin-local.md): a conta de fábrica do Windows, ou a de suporte que a TI escolheu para os Macs e para os computadores com Linux.
package localadmin

import (
	"context"
	"errors"
	"fmt"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
)

// supportName: o nome por extenso da conta de suporte que o patchd cria.
const supportName = "Suporte de TI"

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{jobs.ErrRefused}, a...)...)
}

// Runner executa o job. Os campos são injetáveis nos testes.
type Runner struct {
	BoxKeyID string // a impressão da caixa deste computador
	Open     func(purpose string, sealed []byte) ([]byte, error)
	// Refusal: por que este computador não troca ("" se troca).
	Refusal func() string
	// Set põe a senha na conta de fábrica do Windows (RID 500). off: a conta está desligada, e continua assim.
	Set func(pw string) (account string, off bool, err error)
	// Rotating, no Windows: a senha da guarda guard vai ser posta; a conta ligada para um atendimento é desligada antes. nil: ninguém a liga.
	Rotating func(guard int64) (was bool, err error)
	// SetSupport, no Mac e no Linux: põe a senha na conta de suporte, e a cria se não existir. old: as que podem estar valendo, só no Mac.
	SetSupport func(ctx context.Context, account, pw string, old []string) (detail string, err error)
}

// Run troca a senha. A recusa (jobs.ErrRefused) quer dizer que nada mudou.
func (r Runner) Run(ctx context.Context, _ int64, p jobs.LocalAdminParams) (string, error) {
	refuse := func(why string) (string, error) { return "", fmt.Errorf("%w: %s", jobs.ErrRefused, why) }
	if why := r.Refusal(); why != "" {
		return refuse(why)
	}
	if (p.Account != "") != (r.SetSupport != nil) {
		return refuse("o pedido é de outro sistema")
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
	if r.SetSupport != nil {
		envelopes, err := p.SealedOld()
		if err != nil {
			return refuse("envelope ilegível")
		}
		var old []string
		for _, e := range envelopes {
			o, err := r.Open(adminpw.PurposeMachine, e)
			if err != nil {
				return refuse("o envelope da senha de antes não abre neste computador")
			}
			old = append(old, string(o))
			clear(o)
		}
		return r.SetSupport(ctx, p.Account, string(pw), old)
	}
	was, offErr := false, error(nil)
	if r.Rotating != nil {
		was, offErr = r.Rotating(p.Guard)
	}
	account, off, err := r.Set(string(pw)) // trocar vale mesmo que ela não tenha desligado
	if err != nil {
		return "", errors.Join(err, offErr)
	}
	detail := "senha de " + account + " trocada"
	switch {
	case offErr != nil:
		detail += fmt.Sprintf(" (a conta ligada para o atendimento ainda não desligou; o agente tenta de novo: %s)", offErr)
	case was:
		detail += " (a conta ligada para o atendimento foi desligada)"
	case off:
		detail += " (a conta está desligada, e continua assim)"
	}
	return detail, nil
}
