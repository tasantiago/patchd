package tempadmin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// macAdmins é o grupo de administradores do macOS. id é o nome curto da conta. O código não depende do sistema em que
// compila, para ser testado em qualquer um.
type macAdmins struct{ run platform.Runner }

const (
	macGroupTool = "/usr/sbin/dseditgroup"
	macGroup     = "admin"
	// As contas das pessoas; abaixo ficam as do sistema e a de convidado, e acima, a nobody (o -2, que o id mostra sem sinal).
	macFirstUID, macLastUID = 501, 1<<31 - 1
)

// uid: o número da conta. ok falso: ela não existe.
func (g macAdmins) uid(account string) (n int, ok bool) {
	out, err := g.run.Run(context.Background(), "/usr/bin/id", "-u", account)
	n, perr := strconv.Atoi(strings.TrimSpace(string(out)))
	return n, err == nil && perr == nil
}

func (g macAdmins) Person(account string) (id, refusal string, err error) {
	if strings.Contains(account, `\`) {
		return "", "no Mac, a conta vai sem o domínio", nil
	}
	switch n, ok := g.uid(account); {
	case !ok:
		return "", "a conta " + account + " não existe neste Mac", nil
	case n < macFirstUID || n > macLastUID:
		return "", account + " não é a conta de uma pessoa", nil
	}
	return account, "", nil
}

// Has: a conta é do grupo, direto ou por outro grupo dentro dele (o de um domínio).
func (g macAdmins) Has(id string) (bool, error) {
	out, err := g.run.Run(context.Background(), macGroupTool, "-o", "checkmember", "-m", id, macGroup)
	switch answer, _, _ := strings.Cut(strings.TrimSpace(string(out)), " "); answer {
	case "yes":
		return true, nil
	case "no": // sai com 67
		return false, nil
	}
	return false, fmt.Errorf("ver se %s é administrador: %w", id, err)
}

// edit muda o grupo e confere: o dseditgroup nem sempre diz que falhou.
func (g macAdmins) edit(verb, id string, want bool) error {
	_, err := g.run.Run(context.Background(), macGroupTool, "-o", "edit", verb, id, "-t", "user", macGroup)
	has, herr := g.Has(id)
	switch {
	case herr == nil && has == want:
		return nil
	case !want:
		if _, ok := g.uid(id); !ok { // a conta foi apagada
			return nil
		}
	}
	return cmp.Or(err, herr, errors.New("o macOS aceitou o pedido, e o grupo de administradores não mudou"))
}

func (g macAdmins) Add(id string, _ time.Time) error { return g.edit("-a", id, true) }
func (g macAdmins) Remove(id string) error           { return g.edit("-d", id, false) }
