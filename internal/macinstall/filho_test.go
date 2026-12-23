package macinstall

import (
	"context"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

// O Installomator reabre o aplicativo no fim, e ele fica com a saída aberta: a instalação deu certo.
func TestAplicativoReabertoNaoViraFalha(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("precisa do /bin/sh")
	}
	old := lingerWait
	lingerWait = 200 * time.Millisecond
	defer func() { lingerWait = old }()
	out, code, err := execRun(context.Background(), "/bin/sh", []string{"-c", "echo instalado; sleep 5 &"}, io.Discard)
	if err != nil || code != 0 || strings.TrimSpace(string(out)) != "instalado" {
		t.Errorf("%q %d %v", out, code, err)
	}
}
