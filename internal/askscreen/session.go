package askscreen

import "errors"

// Session é a sessão gráfica de quem está na tela do Linux, para rodar um comando dentro dela: o serviço de som e a área de trabalho são
// de cada pessoa, e não do computador (internal/quickfix).
type Session struct {
	User, UID string
	Wayland   bool
	Env       []string // o ambiente dela: NOME=valor
	runuser   string
	args      []string
}

// Session acha a sessão. ErrNoUser: ninguém na tela.
func (a *Asker) Session() (*Session, error) {
	s, err := linuxSession(a.SessionsDir)
	if err != nil {
		return nil, err
	}
	runuser := a.first(a.Runuser)
	if runuser == "" {
		return nil, errors.New("a máquina não tem o runuser (util-linux)")
	}
	args := a.sessionArgs(s) // -u ana -- /usr/bin/env NOME=valor...
	return &Session{User: s.User, UID: s.UID, Wayland: s.Type == "wayland", Env: args[4:], runuser: runuser, args: args}, nil
}

// Command: o programa e os argumentos que rodam argv como a pessoa, no ambiente da sessão dela.
func (s *Session) Command(argv ...string) (name string, args []string) {
	return s.runuser, append(append([]string(nil), s.args...), argv...)
}
