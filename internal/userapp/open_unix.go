//go:build linux || darwin

package userapp

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// O pedido de abrir a página entre execuções (o item do menu de aplicativos, o "-abrir"): um
// socket local na pasta de configuração do usuário (0700, a mesma da trava de instância). A
// mensagem só pede para mostrar a página; quem não é o usuário nem chega à pasta.

func openSocketPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "patchd", "user-app.sock"), nil
}

// OpenRequests escuta os pedidos de abrir (só a primeira instância, com a trava na mão).
func OpenRequests(ctx context.Context) (<-chan struct{}, error) {
	path, err := openSocketPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(path) // a sobra de uma instância que caiu (a trava garante que não há outra)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	ch := make(chan struct{}, 1)
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	go func() {
		defer close(ch)
		defer os.Remove(path)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			line, _ := bufio.NewReader(c).ReadString('\n')
			if strings.TrimSpace(line) == "abrir" {
				select {
				case ch <- struct{}{}:
				default: // um pedido já esperando basta
				}
				_, _ = c.Write([]byte("ok\n"))
			}
			_ = c.Close()
		}
	}()
	return ch, nil
}

// RequestOpen pede à Central aberta na sessão que mostre a página. Espera até wait.
func RequestOpen(wait time.Duration) bool {
	path, err := openSocketPath()
	if err != nil {
		return false
	}
	deadline := time.Now().Add(wait)
	for {
		if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			_, err = c.Write([]byte("abrir\n"))
			reply, _ := bufio.NewReader(c).ReadString('\n')
			_ = c.Close()
			return err == nil && strings.TrimSpace(reply) == "ok"
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}
