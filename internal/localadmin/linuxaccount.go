package localadmin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/tempadmin"
)

// linuxSupport cuida da conta de suporte de um Linux: a que a TI escolheu (Configuração › Parâmetros), ou o root. A senha só passa pela
// entrada dos comandos, nunca pelos argumentos, que qualquer pessoa do computador lê no ps. O código não depende do sistema em que
// compila, para ser testado em qualquer um.
type linuxSupport struct {
	root string          // "/"; os testes trocam
	run  platform.Runner // fora das proteções do serviço, que só lê o /etc e o /home
	// input roda o comando com a entrada dada, também fora delas, e devolve o que ele escreveu, nas duas saídas.
	input func(ctx context.Context, stdin, name string, args ...string) (string, error)
	now   func() time.Time
}

const (
	useraddPath  = "/usr/sbin/useradd"
	usermodPath  = "/usr/sbin/usermod"
	userdelPath  = "/usr/sbin/userdel"
	chpasswdPath = "/usr/sbin/chpasswd" // #nosec G101 -- o programa que troca a senha, e não uma
	shPath       = "/bin/sh"
	getentPath   = "/usr/bin/getent"
	linuxSudo    = "/usr/bin/sudo"
	linuxBash    = "/bin/bash"
	// supportRule: só quando nenhum grupo da distribuição dá o sudo.
	supportRule   = "/etc/sudoers.d/patchd-suporte"
	linuxFirstUID = 1000
	linuxNobody   = 65534
	linuxRoot     = "root"
	pamAuthErr    = 7 // PAM_AUTH_ERR, o código de saída do unix_chkpwd quando a senha não é aquela
)

// pamCheckers: o programa com que o próprio PAM confere uma senha.
var pamCheckers = []string{"/usr/sbin/unix_chkpwd", "/sbin/unix_chkpwd", "/usr/bin/unix_chkpwd"}

func (l linuxSupport) has(path string) bool {
	_, err := os.Stat(filepath.Join(l.root, path))
	return err == nil
}

// refusal: por que este computador não troca.
func (l linuxSupport) refusal() string {
	if !l.has(chpasswdPath) {
		return "falta o chpasswd neste computador"
	}
	return ""
}

// entry é a linha da conta num arquivo do /etc (passwd, shadow, group). nil: não está lá.
func (l linuxSupport) entry(file, name string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(l.root, "etc", file)) // #nosec G304 -- arquivos fixos do sistema
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(b)) {
		if f := strings.Split(strings.TrimSpace(line), ":"); f[0] == name {
			return f, nil
		}
	}
	return nil, nil
}

// set põe a senha na conta; sem a conta, cria.
func (l linuxSupport) set(ctx context.Context, account, pw string, _ []string) (string, error) {
	if !protocol.ValidLinuxSupport(account) || adminpw.Check(pw) != nil {
		return "", refuse("conta ou senha fora do formato")
	}
	user, err := l.entry("passwd", account)
	if err != nil {
		return "", refuse("não deu para ler as contas deste computador: %w", err)
	}
	done := "senha de " + account + " trocada"
	switch {
	case account == linuxRoot: // já é o administrador; em algumas distribuições, sem senha até agora
	case user == nil:
		if err := l.create(ctx, account); err != nil {
			return "", err
		}
		done = "conta " + account + " criada, administradora"
	default:
		if err := l.ours(ctx, account, user); err != nil {
			return "", err
		}
	}
	before, _ := l.entry("shadow", account)
	if out, err := l.input(ctx, account+":"+pw+"\n", chpasswdPath); err != nil {
		return "", errors.Join(fmt.Errorf("a senha da conta %s não mudou: %s", account, lastLine(out)), err)
	}
	after, err := l.entry("shadow", account)
	if err == nil && len(after) > 1 && slices.Equal(before, after) {
		return "", fmt.Errorf("a senha da conta %s não mudou, embora o sistema não tenha dado erro", account)
	}
	return done + l.note(ctx, account, pw, after) + l.askFirst(ctx, account), nil
}

// writeScript grava a entrada no arquivo $1, com a permissão $2, de uma vez: quem o lê vê o de antes ou o novo inteiro. O nome do meio do caminho
// tem um ponto a mais, e o sudo e o polkit não o leem. O install não serve: o do Ubuntu 26.04 não troca um arquivo que já existe.
const writeScript = `umask 077 && cat > "$1.novo" && chmod "$2" "$1.novo" && mv -f "$1.novo" "$1"`

func (l linuxSupport) write(ctx context.Context, path, mode, text string) (string, error) {
	return l.input(ctx, text, shPath, "-c", writeScript, "sh", path, mode)
}

// note: o que a TI precisa saber da conta com a senha nova. Aqui ela já foi trocada: nada disto pode virar falha, ou a guarda diria que a
// de antes ainda vale.
func (l linuxSupport) note(ctx context.Context, account, pw string, shadow []string) string {
	if len(shadow) > 7 {
		if day, err := strconv.Atoi(shadow[7]); err == nil && !l.now().Before(time.Unix(int64(day)*86400, 0)) {
			return " (a conta está vencida, e continua assim)"
		}
	}
	if i := slices.IndexFunc(pamCheckers, l.has); i >= 0 {
		var exit interface{ ExitCode() int }
		if _, err := l.input(ctx, pw+"\x00", pamCheckers[i], account, "nonull"); errors.As(err, &exit) && exit.ExitCode() == pamAuthErr {
			return " (o sistema trocou, mas a conferência não a aceitou: entre com ela uma vez para ter certeza)"
		}
	}
	return ""
}

const (
	noSudo    = "este computador não tem o sudo: instale-o, ou escolha o root como conta de suporte"
	asksOther = "o sudo deste computador pede a senha do root, e não a de quem o usa, como no openSUSE: escolha o root como conta de suporte"
)

// ours: a conta que já existe pode passar a ser do patchd. A do sistema não é de ninguém, e a que não manda no computador pode ser de uma
// pessoa.
func (l linuxSupport) ours(ctx context.Context, account string, user []string) error {
	uid := 0
	if len(user) > 2 {
		uid, _ = strconv.Atoi(user[2])
	}
	if uid < linuxFirstUID || uid == linuxNobody {
		return refuse("%s é uma conta do sistema", account)
	}
	if !l.has(linuxSudo) {
		return refuse(noSudo)
	}
	switch p, err := tempadmin.SudoPower(ctx, l.run, account); {
	case err != nil:
		return refuse("não deu para ver se a conta %s é administradora: %w", account, err)
	case len(p.Others) > 0: // a regra de lá vale para qualquer conta: não diz se esta é da TI
		return refuse(asksOther)
	case !p.All:
		return refuse("a conta %s já existe neste computador e não é administradora: pode ser de uma pessoa", account)
	}
	return nil
}

func (l linuxSupport) create(ctx context.Context, account string) error {
	if !l.has(linuxSudo) {
		return refuse(noSudo)
	}
	if out, err := l.run.Run(ctx, getentPath, "passwd", account); err == nil && strings.HasPrefix(string(out), account+":") {
		return refuse("a conta %s existe, mas não é deste computador (é do domínio?): escolha outro nome para a de suporte", account)
	}
	args := []string{"-m", "-c", supportName}
	if l.has(linuxBash) { // sem dizer, o useradd do Debian escolhe o sh
		args = append(args, "-s", linuxBash)
	}
	if g, _ := l.entry("group", account); g != nil { // já há um grupo com o nome dela
		args = append(args, "-N")
	}
	if _, err := l.run.Run(ctx, useraddPath, append(args, account)...); err != nil {
		return fmt.Errorf("a conta %s não foi criada: %w", account, err)
	}
	err := l.promote(ctx, account)
	if err != nil { // a conta que não manda em nada seria recusada para sempre, como a de uma pessoa
		if _, undo := l.run.Run(ctx, userdelPath, "-r", account); undo != nil {
			err = errors.Join(err, undo)
		}
	}
	return err
}

// promote faz da conta uma administradora: pelo grupo da distribuição (sudo no Debian e no Ubuntu, wheel nas outras) ou, onde nenhum deles
// manda, por uma regra só dela.
func (l linuxSupport) promote(ctx context.Context, account string) error {
	for _, g := range []string{"sudo", "wheel"} {
		if line, _ := l.entry("group", g); line == nil {
			continue
		}
		if _, err := l.run.Run(ctx, usermodPath, "-aG", g, account); err != nil {
			return err
		}
	}
	p, err := tempadmin.SudoPower(ctx, l.run, account)
	if p.Own() || err != nil {
		return err
	}
	rule := "# patchd: a conta de suporte da TI (docs/admin-local.md).\n" + p.Rule(account, "")
	if out, err := l.write(ctx, supportRule, "0440", rule); err != nil {
		return errors.Join(errors.New("a regra do sudo não foi escrita: "+lastLine(out)), err)
	}
	if p, err = tempadmin.SudoPower(ctx, l.run, account); err == nil && !p.Own() {
		err = errors.New("o sudo deste computador não reconheceu a conta nova: confira se o /etc/sudoers tem a linha @includedir /etc/sudoers.d")
	}
	return err
}
