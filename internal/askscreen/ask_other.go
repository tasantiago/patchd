//go:build !linux && !darwin

package askscreen

import "context"

// Ask: neste sistema o pacote não pergunta (o Windows usa internal/telaremota).
func (a *Asker) Ask(context.Context, string, string) (bool, string, error) {
	return false, "", ErrNoDialog
}

// Available: não.
func (a *Asker) Available() bool { return false }

// CanTell: idem para o recado.
func (a *Asker) CanTell() bool { return false }

func homeOf(string) string                        { return "" }
func consoleUser(context.Context) (string, error) { return "", ErrNoUser }
func uidOf(string) (string, error)                { return "", ErrNoUser }

func sessionX(string) (string, string) { return "", "" }

// Tell: neste sistema, o recado vai pelo WTSSendMessage (cmd/agent).
func (a *Asker) Tell(context.Context, string, string) (string, error) { return "", ErrNoDialog }
