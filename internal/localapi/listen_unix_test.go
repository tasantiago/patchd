//go:build linux || darwin

package localapi

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A pasta do socket só vale se for do root e ninguém mais escrever nela.
func TestPastaDoRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("precisa de root para criar pastas de outro dono")
	}
	dir := t.TempDir()
	info := func() os.FileInfo { i, _ := os.Lstat(dir); return i }
	_ = os.Chmod(dir, 0o755)
	if !rootOwned(info()) {
		t.Error("0755 do root recusada")
	}
	for _, m := range []os.FileMode{0o775, 0o757, 0o777} {
		_ = os.Chmod(dir, m)
		if rootOwned(info()) {
			t.Errorf("%o aceita", m)
		}
	}
	_ = os.Chmod(dir, 0o755)
	if err := os.Chown(dir, 65534, 65534); err != nil {
		t.Skip("sem chown:", err)
	}
	if rootOwned(info()) {
		t.Error("pasta de outro dono aceita")
	}
}

// A conta sem perfil (o nobody, com home /nonexistent) não vira usuário da sessão.
func TestContaSemPerfil(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o nobody do Linux")
	}
	if _, err := unixIdentity(65534); err == nil || !strings.Contains(err.Error(), "sem perfil") {
		t.Fatalf("nobody: %v", err)
	}
	f := directoryFields("name: ana.souza\nuid: 501\ndir: /Users/ana.souza\nlixo\n")
	if f["name"] != "ana.souza" || f["uid"] != "501" || f["dir"] != "/Users/ana.souza" || len(f) != 3 {
		t.Fatalf("dscacheutil: %v", f)
	}
}

// O Listen: recusa pasta que outro usuário escreve e caminho ocupado por arquivo; remove o
// socket velho; recusa um segundo agente; o cliente confere que o par é root; o par root
// não vira usuário da sessão; o fim do contexto fecha tudo.
func TestCanalLocalNoUnix(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("o Listen exige root")
	}
	antes := socketPath
	t.Cleanup(func() { socketPath = antes })
	dir := filepath.Join(t.TempDir(), "patchd")
	socketPath = filepath.Join(dir, "user.sock")
	ctx := context.Background()

	// Pasta que outros escrevem.
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dir, 0o777)
	if err := Listen(ctx, func(Conn) {}); err == nil || !strings.Contains(err.Error(), "pertencer a root") {
		t.Fatalf("pasta 0777: %v", err)
	}
	_ = os.Chmod(dir, 0o755)
	// Caminho ocupado por arquivo comum.
	if err := os.WriteFile(socketPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Listen(ctx, func(Conn) {}); err == nil || !strings.Contains(err.Error(), "já ocupado") {
		t.Fatalf("arquivo no caminho: %v", err)
	}
	_ = os.Remove(socketPath)
	// Socket velho (ninguém atende): sai, e o Listen abre.
	velho, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	velho.SetUnlinkOnClose(false)
	_ = velho.Close()

	lctx, cancel := context.WithCancel(ctx)
	conns := make(chan error, 1)
	fim := make(chan error, 1)
	go func() {
		fim <- Listen(lctx, func(c Conn) {
			_, err := c.Identify()
			conns <- err
			_ = c.Close()
		})
	}()
	var uc *net.UnixConn
	for i := 0; i < 200; i++ {
		if uc, err = dial(ctx); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = uc.Close()
	select {
	case err := <-conns:
		if err == nil || !strings.Contains(err.Error(), "sem sudo") {
			t.Fatalf("o root virou usuário da sessão: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("o handle não recebeu a conexão")
	}
	if info, err := os.Stat(socketPath); err != nil || info.Mode().Perm() != 0o666 || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket: %v %v", info, err)
	}
	// Um segundo agente não toma o lugar.
	if err := Listen(ctx, func(Conn) {}); err == nil || !strings.Contains(err.Error(), "outro agente") {
		t.Fatalf("segundo agente: %v", err)
	}
	cancel()
	select {
	case err := <-fim:
		if err != nil {
			t.Fatalf("fim: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("o Listen não parou com o contexto")
	}
}
