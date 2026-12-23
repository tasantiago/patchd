package netshare

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Read confere as unidades de rede de cada pessoa com sessão aberta (as que o Windows refaz a cada logon).
func Read(ctx context.Context) ([]protocol.DiagShare, error) {
	out := []protocol.DiagShare{}
	var failed error
	err := platform.EachUserSession(ctx, protocol.MaxDiagAccounts, func(person, sid string, tok windows.Token) {
		list, err := mapped(person, sid)
		if err != nil {
			failed = errors.Join(failed, err)
		}
		out = append(out, check(ctx, list, func(ctx context.Context, s Share) (string, string) { return openAs(ctx, tok, s.Path) })...)
	})
	return out, errors.Join(failed, err)
}

// mapped: HKU\<SID>\Network, uma chave por letra.
func mapped(person, sid string) (list []Share, err error) {
	k, err := registry.OpenKey(registry.USERS, sid+`\Network`, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil // nunca mapeou nada
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(-1)
	for _, n := range names {
		sub, err := registry.OpenKey(k, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		path, _, err := sub.GetStringValue("RemotePath")
		_ = sub.Close()
		if err != nil {
			continue
		}
		if s, ok := smbShare(person, strings.ToUpper(n)+":", path); ok {
			list = append(list, s)
		}
	}
	return list, err
}

// openAs abre a pasta como a pessoa e pede um nome só, que não sai daqui: é o que diz se ela consegue ler.
func openAs(ctx context.Context, tok windows.Token, path string) (problem, detail string) {
	_, err := platform.AsUser(ctx, tok, func() (struct{}, error) { return struct{}{}, readable(path) })
	return problemOf(err)
}

// problemOf traduz o que a abertura disse.
func problemOf(err error) (problem, detail string) {
	var code syscall.Errno
	switch {
	case err == nil:
		return "", ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return protocol.ShareSlow, ""
	case errors.As(err, &code):
		if p := winProblem(uint32(code)); p != protocol.ShareOther {
			return p, ""
		}
		return protocol.ShareOther, code.Error()
	}
	return protocol.ShareOther, err.Error()
}

func readable(path string) error {
	f, err := os.Open(strings.TrimRight(path, `\`) + `\`)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Readdirnames(1); errors.Is(err, io.EOF) {
		return nil // vazia
	}
	return err
}
