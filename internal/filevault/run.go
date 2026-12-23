package filevault

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// timeout: quanto um comando pode levar. Com o disco sendo cifrado, trocar a chave passa de 15 segundos.
const timeout = 10 * time.Minute

// run roda o comando, em inglês. Com out, a saída vai direto para um arquivo novo, só do root, e o comando não para com o agente:
// interrompido no meio, ele poderia fazer uma chave e não a escrever.
func run(ctx context.Context, stdin, out, name string, args ...string) (string, error) {
	if out != "" {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- só os comandos deste pacote, com argumentos conferidos; sem shell
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdin, cmd.WaitDelay = strings.NewReader(stdin), 5*time.Second
	var text bytes.Buffer
	cmd.Stdout, cmd.Stderr = &text, &text
	if out == "" {
		err := cmd.Run()
		return text.String(), err
	}
	f, err := create(out)
	if err != nil {
		return "", err
	}
	cmd.Stdout = f
	alone(cmd)
	err = cmd.Run()
	_, _ = f.Sync(), f.Close()
	return text.String(), err
}

// attached roda o comando ligado ao terminal de quem chamou, com a saída no arquivo.
func attached(ctx context.Context, out, name string, args ...string) error {
	f, err := create(out)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- idem
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, f, os.Stderr
	return errors.Join(cmd.Run(), f.Close())
}

// create abre um arquivo novo, só do root. Um que já tem algo dentro é uma chave que ainda não foi para a guarda: não se escreve
// por cima.
func create(name string) (*os.File, error) {
	if st, err := os.Lstat(name); err == nil && st.Mode().IsRegular() && st.Size() == 0 {
		_ = os.Remove(name)
	}
	return os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a pasta de dados do próprio agente
}
