package askscreen

import (
	"context"
	"os/user"
)

// Ask mostra a pergunta na tela de quem está na sessão gráfica e devolve se a resposta foi
// Sim e quem estava lá.
func (a *Asker) Ask(ctx context.Context, title, text string) (bool, string, error) {
	return a.askLinux(ctx, title, text)
}

// Available diz se a máquina tem como perguntar (o zenity e o runuser).
func (a *Asker) Available() bool { return a.first(a.Zenity) != "" && a.first(a.Runuser) != "" }

// homeOf: a pasta pessoal pelo /etc/passwd (contas locais; as do domínio, pelo NSS).
func homeOf(uid string) string {
	u, err := user.LookupId(uid)
	if err != nil {
		return ""
	}
	return u.HomeDir
}

func consoleUser(context.Context) (string, error) { return "", ErrNoUser }
func uidOf(string) (string, error)                { return "", ErrNoUser }
